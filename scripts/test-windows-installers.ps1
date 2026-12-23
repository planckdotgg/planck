# Installs and removes the release packages on a disposable GitHub runner only.
$ErrorActionPreference = 'Stop'
$dir = Join-Path $env:ProgramFiles 'Planck'
$config = Join-Path $env:ProgramData 'Planck\host'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or (Test-Path $dir) -or
    (Test-Path $config) -or (Get-Service PlanckHost -ErrorAction SilentlyContinue)) {
    throw 'Installer tests require a clean hosted runner.'
}

function Run-Installer($file, $arguments) {
    $p = Start-Process $file -ArgumentList $arguments -PassThru
    if (-not $p.WaitForExit(120000)) { throw "$file timed out" }
    if ($p.ExitCode -ne 0) { throw "$file $arguments failed: $($p.ExitCode)" }
}
function Assert-HostService([bool]$expected) {
    $service = Get-CimInstance Win32_Service -Filter "Name='PlanckHost'"
    if (-not $expected) {
        if ($service) { throw 'Unexpected PlanckHost service' }
        return
    }
    if ($service.State -ne 'Running' -or $service.StartMode -ne 'Auto' -or
        $service.StartName -ne 'LocalSystem' -or -not $service.PathName.Contains($config)) {
        throw "Incorrect PlanckHost configuration: $service"
    }
    $acl = Get-Acl $config
    $ids = $acl.Access | ForEach-Object { $_.IdentityReference.Translate([Security.Principal.SecurityIdentifier]).Value }
    if (-not $acl.AreAccessRulesProtected -or ($ids | Sort-Object) -join ',' -ne 'S-1-5-18,S-1-5-32-544') {
        throw "Unexpected service ACL: $ids"
    }
}

$setup = (Get-Item dist\*-windows-x64-setup.exe).FullName
$msi = (Get-Item dist\*-windows-x64.msi).FullName
$silent = '/VERYSILENT /SUPPRESSMSGBOXES /NORESTART'
Run-Installer $setup "$silent /ALLUSERS"
Assert-HostService $true
$sentinel = Join-Path $config 'upgrade-test.txt'
Set-Content $sentinel 'keep'
Run-Installer $setup "$silent /ALLUSERS"
Assert-HostService $true
Run-Installer $setup "$silent /ALLUSERS /MERGETASKS=!service"
Assert-HostService $false
Run-Installer "$dir\unins000.exe" $silent
Run-Installer $setup "$silent /ALLUSERS /MERGETASKS=service"
Run-Installer "$dir\unins000.exe" $silent
Assert-HostService $false
Run-Installer msiexec.exe "/i `"$msi`" /qn /norestart ADDLOCAL=App"
Assert-HostService $false
Run-Installer msiexec.exe "/x `"$msi`" /qn /norestart"
Run-Installer msiexec.exe "/i `"$msi`" /qn /norestart"
Assert-HostService $true
Run-Installer msiexec.exe "/x `"$msi`" /qn /norestart"
Assert-HostService $false
if ((Get-Content $sentinel) -ne 'keep') { throw 'Lost host state' }
