; The Windows installer. scripts\bundle-windows.ps1 -Installer builds it and
; passes AppVersion, AppVersionNumeric (AppVersion without a -rc.1 style
; suffix, which VersionInfoVersion refuses), SourceDir (the app folder) and
; OutputDir.
;
#ifndef AppVersion
  #define AppVersion "0.0.0"
#endif
#ifndef AppVersionNumeric
  #define AppVersionNumeric AppVersion
#endif
#ifndef SourceDir
  #define SourceDir "..\..\dist\windows-x64\Planck"
#endif
#ifndef OutputDir
  #define OutputDir "..\..\dist"
#endif

[Setup]
; Windows finds the installed app by this id for upgrades. Never change it.
AppId={{BECD0868-50DC-4CC9-8F60-630048643082}
AppName=Planck
AppVersion={#AppVersion}
AppVerName=Planck {#AppVersion}
AppPublisher=Planck
AppPublisherURL=https://planck.gg
AppSupportURL=https://github.com/planckdotgg/planck/issues
AppUpdatesURL=https://github.com/planckdotgg/planck/releases
DefaultDirName={autopf}\Planck
DefaultGroupName=Planck
DisableProgramGroupPage=yes
PrivilegesRequired=admin
UsePreviousPrivileges=no
DisableDirPage=yes
UsePreviousAppDir=no
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.19041
LicenseFile={#SourceDir}\LICENSE.txt
OutputDir={#OutputDir}
OutputBaseFilename=planck-{#AppVersion}-windows-x64-setup
SetupIconFile=..\..\assets\planck-windows.ico
UninstallDisplayIcon={app}\planck-client.exe
UninstallDisplayName=Planck
VersionInfoVersion={#AppVersionNumeric}
VersionInfoProductName=Planck
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
CloseApplications=yes
ShowLanguageDialog=no

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "service"; Description: "Start Planck Host as a system service (recommended for UAC and elevated windows)"; Check: IsAdminInstallMode
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
Source: "{#SourceDir}\..\service-setup.exe"; DestDir: "{app}"; Flags: ignoreversion; Check: IsAdminInstallMode; Tasks: service
Source: "{#SourceDir}\planck-client.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\planck-host.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\LICENSE.txt"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\THIRD_PARTY_NOTICES.md"; DestDir: "{app}"; Flags: ignoreversion; AfterInstall: ConfigureService

[Icons]
Name: "{autoprograms}\Planck"; Filename: "{app}\planck-client.exe"
Name: "{autodesktop}\Planck"; Filename: "{app}\planck-client.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\planck-client.exe"; Description: "{cm:LaunchProgram,Planck}"; Flags: nowait postinstall skipifsilent

[Code]
var
  Prepared: Boolean;

function RunHelper(Path, Action: String): Boolean;
var
  Status: Integer;
begin
  Result := Exec(Path, Action, '', SW_HIDE, ewWaitUntilTerminated, Status) and (Status = 0);
  Log(Format('PlanckHost %s: %d', [Action, Status]));
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  Result := '';
  if not IsAdminInstallMode then exit;
  if RegValueExists(HKLM64, 'Software\Planck', 'MSI') then begin
    Result := 'Uninstall the Planck MSI before installing the all-users EXE.';
    exit;
  end;
  if CompareText(ExpandConstant('{app}'), ExpandConstant('{commonpf64}\Planck')) <> 0 then begin
    Result := 'All-users installs require the default Program Files folder.';
    exit;
  end;
  if Prepared then exit;
  if WizardIsTaskSelected('service') or FileExists(ExpandConstant('{app}\service-setup.exe')) then begin
    ExtractTemporaryFile('service-setup.exe');
    Prepared := RunHelper(ExpandConstant('{tmp}\service-setup.exe'), 'prepare');
    if not Prepared then begin
      RunHelper(ExpandConstant('{tmp}\service-setup.exe'), 'rollback');
      Result := 'Could not stop PlanckHost. Check the service and retry.';
    end;
  end;
end;

procedure ConfigureService;
begin
  if Prepared and WizardIsTaskSelected('service') then
    if not RunHelper(ExpandConstant('{tmp}\service-setup.exe'), 'install') then
      RaiseException('PlanckHost setup failed. Check ProgramData\Planck\host\logs and retry.');
end;

procedure CurStepChanged(Step: TSetupStep);
begin
  if (Step <> ssPostInstall) or not Prepared then exit;
  if WizardIsTaskSelected('service') then begin
    if not RunHelper(ExpandConstant('{tmp}\service-setup.exe'), 'commit') then
      RaiseException('Could not finalize PlanckHost setup.');
  end else begin
    if not RunHelper(ExpandConstant('{tmp}\service-setup.exe'), 'remove') then
      RaiseException('Could not remove PlanckHost.');
    DeleteFile(ExpandConstant('{app}\service-setup.exe'));
  end;
  Prepared := False;
end;

procedure DeinitializeSetup;
begin
  if Prepared then
    if not RunHelper(ExpandConstant('{tmp}\service-setup.exe'), 'rollback') then
      Log('Could not restore PlanckHost. Check the service before retrying.');
end;

procedure CurUninstallStepChanged(Step: TUninstallStep);
begin
  if (Step = usUninstall) and IsAdminInstallMode and FileExists(ExpandConstant('{app}\service-setup.exe')) then
    if not RunHelper(ExpandConstant('{app}\service-setup.exe'), 'remove') then
      RaiseException('Could not remove PlanckHost. Check the service and retry.');
end;
