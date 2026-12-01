# Build Planck from this checkout and install it, for local development.
#
#   powershell -ExecutionPolicy Bypass -File scripts\install-windows.ps1 [options]
#
# The exes are built into a temporary folder; planck-client.exe is copied into
# -InstallDir, and a running one from there is stopped first. How the host runs
# is -HostMode:
#
#   service  (default; needs an elevated shell) planck-host.exe goes to
#            -ServiceDir and runs as the -ServiceName Windows service. The service
#            starts the host as LocalSystem in the console session, so it can show
#            and answer UAC prompts and the lock screen. Its config is
#            -ServiceConfig, open to SYSTEM and Administrators only; host.json, the
#            identity and the pairings are copied there from %APPDATA%\planck once,
#            never overwriting, and the old folder is left for rollback. Any
#            "Planck Host" Scheduled Task is removed once the service's host serves
#            (it writes -ServiceConfig\host.ready); if it does not within 30 s,
#            the task is started again. Logs: -ServiceConfig\logs.
#   task     planck-host.exe runs from a Scheduled Task (-HostTaskName) as the
#            current user through run-host.cmd, with no elevation. UAC prompts
#            and the lock screen do not stream in this mode.
#   none     leave the host alone (-NoHostTask is the same).
#
#   -InstallDir           default $env:LOCALAPPDATA\Programs\Planck
#   -ServiceDir           default $env:ProgramFiles\Planck
#   -ServiceConfig        default $env:ProgramData\Planck\host
#   -ServiceName          default PlanckHost
#   -NoShortcut           no Start Menu shortcut
#   -HostTaskName         default "Planck Host"
#   -HostArgs             planck-host arguments, default none: the built-in ports 41000-41002
#   -EnableSAS            let services send Ctrl+Alt+Del (sets the SoftwareSASGeneration
#                         policy to 1); off by default, as it changes machine policy
#   -Uninstall            remove the service, the task, the exes and the shortcut; builds nothing
#   -PurgeConfig          with -Uninstall, also delete -ServiceConfig (never %APPDATA%\planck)
#   -LaunchClient         start planck-client.exe afterwards
#   -RegenerateResources  run `go run .\scripts\winres generate` even if the .syso files exist
#   -SignCert, -SignPassword  sign both exes with signtool (a .pfx file and its password)
param(
    [string]$InstallDir = (Join-Path $env:LOCALAPPDATA 'Programs\Planck'),
    [ValidateSet('service', 'task', 'none')]
    [string]$HostMode = 'service',
    [string]$ServiceDir = (Join-Path $env:ProgramFiles 'Planck'),
    [string]$ServiceConfig = (Join-Path $env:ProgramData 'Planck\host'),
    [string]$ServiceName = 'PlanckHost',
    [switch]$NoShortcut,
    [string]$HostTaskName = 'Planck Host',
    [string]$HostArgs = '',
    [switch]$NoHostTask,
    [switch]$EnableSAS,
    [switch]$Uninstall,
    [switch]$PurgeConfig,
    [switch]$LaunchClient,
    [switch]$RegenerateResources,
    [string]$SignCert = $env:PLANCK_SIGN_CERT,
    [string]$SignPassword = $env:PLANCK_SIGN_PASSWORD
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

function Invoke-Checked([string]$what, [scriptblock]$block) {
    Write-Host "==> $what"
    & $block
    if ($LASTEXITCODE -ne 0) { throw "$what failed (exit $LASTEXITCODE)" }
}

# ConvertTo-NativeArg quotes $arg so the CRT's command-line parser, which
# sc.exe and Go programs use, reads it back as one argument unchanged.
function ConvertTo-NativeArg([string]$arg) {
    if ($arg -and $arg -notmatch '[\s"]') { return $arg }
    $out = '"'
    $slashes = 0
    foreach ($c in $arg.ToCharArray()) {
        if ($c -eq '\') { $slashes++; continue }
        if ($c -eq '"') { $out += ('\' * (2 * $slashes + 1)) + '"' }
        else { $out += ('\' * $slashes) + $c }
        $slashes = 0
    }
    return $out + ('\' * (2 * $slashes)) + '"'
}

# Invoke-Native runs $exe with $argv on a command line built here, not by
# PowerShell, whose native argument passing drops or splits embedded quotes
# differently in Windows PowerShell 5.1 and PowerShell 7. It sets
# $LASTEXITCODE and writes the program's output.
function Invoke-Native([string]$exe, [string[]]$argv) {
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $exe
    $psi.Arguments = ($argv | ForEach-Object { ConvertTo-NativeArg $_ }) -join ' '
    $psi.UseShellExecute = $false
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $p = [System.Diagnostics.Process]::Start($psi)
    $stdout = $p.StandardOutput.ReadToEndAsync()
    $stderr = $p.StandardError.ReadToEnd()
    $p.WaitForExit()
    $text = ($stdout.Result + $stderr).Trim()
    if ($text) { Write-Host $text }
    $global:LASTEXITCODE = $p.ExitCode
}

function Get-ProcessesUnder([string]$name, [string[]]$dirs) {
    $prefixes = $dirs | Where-Object { $_ } | ForEach-Object { $_.TrimEnd('\') + '\' }
    Get-CimInstance Win32_Process -Filter "Name='$name'" | Where-Object {
        $exe = $_.ExecutablePath
        $exe -and ($prefixes | Where-Object { $exe.StartsWith($_, [StringComparison]::OrdinalIgnoreCase) })
    }
}

function Stop-ProcessesUnder([string]$name, [string[]]$dirs) {
    $procs = @(Get-ProcessesUnder $name $dirs)
    if ($procs.Count -eq 0) { return }
    Write-Host "==> stopping $name"
    foreach ($p in $procs) { Stop-Process -Id $p.ProcessId -Force -ErrorAction SilentlyContinue }
    $deadline = (Get-Date).AddSeconds(10)
    while ((Get-ProcessesUnder $name $dirs) -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 100 }
}

function Test-Elevated {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    ([Security.Principal.WindowsPrincipal]$id).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Assert-Elevated([string]$why) {
    if (-not (Test-Elevated)) { throw "$why needs an elevated PowerShell (Run as administrator)." }
}

function Stop-HostTask {
    $task = Get-ScheduledTask -TaskName $HostTaskName -ErrorAction SilentlyContinue
    $dirs = @()
    if ($task) {
        foreach ($a in $task.Actions) {
            if ("$($a.Arguments)" -match '(?i)([A-Za-z]:\\[^"]*?)\\run-host\.cmd') { $dirs += $Matches[1] }
        }
        Write-Host "==> stopping task $HostTaskName"
        schtasks /End /TN $HostTaskName 2>&1 | Out-Null
    }
    return , $dirs
}

function Remove-HostTask {
    if (Get-ScheduledTask -TaskName $HostTaskName -ErrorAction SilentlyContinue) {
        Write-Host "==> removing task $HostTaskName"
        Unregister-ScheduledTask -TaskName $HostTaskName -Confirm:$false
    }
}

function Stop-HostService {
    $svc = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
    if ($svc -and $svc.Status -ne 'Stopped') {
        Write-Host "==> stopping service $ServiceName"
        Stop-Service -Name $ServiceName -Force
        $svc.WaitForStatus('Stopped', [TimeSpan]::FromSeconds(30))
    }
    return $svc
}

# Wait-HostReady waits until the service runs and its worker has bound its
# listener: planck-host run writes host.ready with its PID once it serves.
# The PID must still be alive a moment later, so a worker that binds and
# then dies does not count. It returns the worker's PID, or 0 on timeout.
function Wait-HostReady([string]$marker, [int]$seconds) {
    $deadline = (Get-Date).AddSeconds($seconds)
    while ((Get-Date) -lt $deadline) {
        $svc = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
        $text = Get-Content -LiteralPath $marker -Raw -ErrorAction SilentlyContinue
        $workerPid = 0
        if ($svc -and $svc.Status -eq 'Running' -and $text -and [int]::TryParse($text.Trim(), [ref]$workerPid) -and
            (Get-Process -Id $workerPid -ErrorAction SilentlyContinue)) {
            Start-Sleep -Seconds 2
            if ((Get-Process -Id $workerPid -ErrorAction SilentlyContinue) -and (Test-Path -LiteralPath $marker) -and
                (Get-Service -Name $ServiceName).Status -eq 'Running') {
                return $workerPid
            }
        }
        Start-Sleep -Milliseconds 250
    }
    return 0
}

function Remove-HostService {
    if (Stop-HostService) {
        Write-Host "==> removing service $ServiceName"
        sc.exe delete $ServiceName | Out-Null
        if ($LASTEXITCODE -ne 0) { throw "sc.exe delete $ServiceName failed (exit $LASTEXITCODE)" }
    }
}

if ($NoHostTask) { $HostMode = 'none' }
$InstallDir = [System.IO.Path]::GetFullPath($InstallDir)
$ServiceDir = [System.IO.Path]::GetFullPath($ServiceDir)
$ServiceConfig = [System.IO.Path]::GetFullPath($ServiceConfig)
$hasService = [bool](Get-Service -Name $ServiceName -ErrorAction SilentlyContinue)

if ($Uninstall) {
    if ($hasService -or (Test-Path $ServiceDir)) { Assert-Elevated 'Removing the Planck Host service' }
    Remove-HostService
    $dirs = Stop-HostTask
    Remove-HostTask
    Stop-ProcessesUnder 'planck-host.exe' (@($InstallDir, $ServiceDir) + $dirs)
    Stop-ProcessesUnder 'planck-client.exe' @($InstallDir)
    foreach ($f in @('planck-client.exe', 'planck-host.exe', 'run-host.cmd', 'LICENSE.txt', 'THIRD_PARTY_NOTICES.md')) {
        Remove-Item (Join-Path $InstallDir $f) -Force -ErrorAction SilentlyContinue
    }
    if (Test-Path $ServiceDir) {
        Remove-Item (Join-Path $ServiceDir 'planck-host.exe') -Force -ErrorAction SilentlyContinue
        if (-not (Get-ChildItem $ServiceDir -Force)) { Remove-Item $ServiceDir -Force }
    }
    Remove-Item (Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs\Planck.lnk') -Force -ErrorAction SilentlyContinue
    if ($PurgeConfig -and (Test-Path $ServiceConfig)) {
        Write-Host "==> deleting $ServiceConfig"
        Remove-Item -Recurse -Force $ServiceConfig
    }
    Write-Host "==> uninstalled; $(Join-Path $env:APPDATA 'planck') is left as it was"
    return
}

if ($HostMode -eq 'service') { Assert-Elevated '-HostMode service' }
if ($HostMode -eq 'task' -and $hasService) {
    Assert-Elevated "Switching to -HostMode task removes the $ServiceName service and"
}
if ($EnableSAS) { Assert-Elevated '-EnableSAS' }
if ($InstallDir -match '[%"&|<>^!]') {
    throw "-InstallDir '$InstallDir' contains one of % `" & | < > ^ !. cmd.exe expands or interprets them in run-host.cmd, and they break the shortcut target. Choose a path without those characters."
}

$version = (Select-String -Path internal\version\version.go -Pattern '^var Version = "(.+)"$' | Select-Object -First 1).Matches[0].Groups[1].Value
if (-not $version) { throw 'no version in internal\version\version.go' }
$commit = (git rev-parse --short=12 HEAD 2>$null)
if (-not $commit) { $commit = 'unknown' }
$buildDate = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
$pkg = 'github.com/planckdotgg/planck/internal/version'
$ldflags = "-s -w -X $pkg.Commit=$commit -X $pkg.BuildDate=$buildDate"

$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'

$syso = @('cmd\planck-client\rsrc_windows_amd64.syso', 'cmd\planck-host\rsrc_windows_amd64.syso')
if ($RegenerateResources -or ($syso | Where-Object { -not (Test-Path $_) })) {
    Invoke-Checked 'icon and version resources' { go run .\scripts\winres generate }
}

$signtool = $null
if ($SignCert) {
    if (-not (Test-Path $SignCert)) { throw "the signing certificate $SignCert does not exist" }
    $signtool = (Get-Command signtool.exe -ErrorAction SilentlyContinue).Source
    if (-not $signtool) {
        $signtool = (Get-ChildItem "${env:ProgramFiles(x86)}\Windows Kits\10\bin\*\x64\signtool.exe" -ErrorAction SilentlyContinue | Sort-Object FullName | Select-Object -Last 1).FullName
    }
    if (-not $signtool) { throw 'a signing certificate was given, but signtool.exe was not found' }
}

$stage = Join-Path ([System.IO.Path]::GetTempPath()) ("planck-install-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force $stage | Out-Null
try {
    $client = Join-Path $stage 'planck-client.exe'
    $hostExe = Join-Path $stage 'planck-host.exe'
    Invoke-Checked "planck-client $version" { go build -trimpath -tags mygo_noinspector "-ldflags=$ldflags -H=windowsgui" -o $client .\cmd\planck-client }
    Invoke-Checked "planck-host $version" { go build -trimpath "-ldflags=$ldflags" -o $hostExe .\cmd\planck-host }
    Invoke-Checked 'check planck-client resources' { go run .\scripts\winres check -version $version $client }
    Invoke-Checked 'check planck-host resources' { go run .\scripts\winres check -version $version $hostExe }
    if ($signtool) {
        foreach ($f in @($client, $hostExe)) {
            Invoke-Checked "sign $(Split-Path -Leaf $f)" {
                & $signtool sign /f $SignCert /p $SignPassword /fd sha256 /tr http://timestamp.digicert.com /td sha256 $f
            }
        }
    }

    New-Item -ItemType Directory -Force $InstallDir | Out-Null
    Stop-ProcessesUnder 'planck-client.exe' @($InstallDir)

    if ($HostMode -ne 'none') {
        $searchDirs = @($InstallDir, $ServiceDir) + (Stop-HostTask)
        Stop-HostService | Out-Null
        Stop-ProcessesUnder 'planck-host.exe' $searchDirs
    }

    Write-Host "==> install $InstallDir"
    Copy-Item $client $InstallDir -Force
    if ($HostMode -ne 'service') { Copy-Item $hostExe $InstallDir -Force }
    Copy-Item LICENSE (Join-Path $InstallDir 'LICENSE.txt') -Force
    Copy-Item THIRD_PARTY_NOTICES.md $InstallDir -Force

    if ($HostMode -eq 'service') {
        # The legacy task and its files stay until the service's worker
        # serves, so a failed migration, service start or host start can
        # bring the task back.
        $readyMarker = Join-Path $ServiceConfig 'host.ready'
        $readySeconds = 30
        $hadTask = [bool](Get-ScheduledTask -TaskName $HostTaskName -ErrorAction SilentlyContinue)
        $hadService = [bool](Get-Service -Name $ServiceName -ErrorAction SilentlyContinue)
        try {
            Write-Host "==> install $ServiceDir"
            New-Item -ItemType Directory -Force $ServiceDir | Out-Null
            $svcExe = Join-Path $ServiceDir 'planck-host.exe'
            Copy-Item $hostExe $svcExe -Force
            Copy-Item LICENSE (Join-Path $ServiceDir 'LICENSE.txt') -Force
            Invoke-Checked "move the host's config to $ServiceConfig" {
                Invoke-Native $svcExe @('migrate-config', '-from', (Join-Path $env:APPDATA 'planck'), '-to', $ServiceConfig)
            }
            $bin = "$(ConvertTo-NativeArg $svcExe) service -config $(ConvertTo-NativeArg $ServiceConfig)"
            if ($HostArgs) { $bin += " -- $HostArgs" }
            if ($hadService) {
                Invoke-Checked "configure service $ServiceName" {
                    Invoke-Native 'sc.exe' @('config', $ServiceName, 'binPath=', $bin, 'start=', 'auto', 'obj=', 'LocalSystem')
                }
            } else {
                Write-Host "==> service $ServiceName"
                New-Service -Name $ServiceName -BinaryPathName $bin -DisplayName 'Planck Host' -StartupType Automatic `
                    -Description 'Streams this PC to Planck clients, including UAC prompts and the lock screen.' | Out-Null
            }
            $got = (Get-CimInstance Win32_Service -Filter "Name='$ServiceName'").PathName
            if ($got -ne $bin) { throw "service $ServiceName has the command line [$got], want [$bin]" }
            Invoke-Checked "restart $ServiceName on failure" {
                Invoke-Native 'sc.exe' @('failure', $ServiceName, 'reset=', '86400', 'actions=', 'restart/5000/restart/5000/restart/30000')
            }
            Remove-Item -LiteralPath $readyMarker -Force -ErrorAction SilentlyContinue
            if (Test-Path -LiteralPath $readyMarker) { throw "could not remove the stale $readyMarker" }
            Write-Host "==> start service $ServiceName"
            Start-Service -Name $ServiceName
            (Get-Service -Name $ServiceName).WaitForStatus('Running', [TimeSpan]::FromSeconds(30))
            Write-Host "==> wait up to $readySeconds s for the host to serve"
            $workerPid = Wait-HostReady $readyMarker $readySeconds
            if (-not $workerPid) {
                throw "service $ServiceName runs, but its host did not start serving within $readySeconds s; see $(Join-Path $ServiceConfig 'logs')"
            }
            Write-Host "==> host serving (pid $workerPid)"
        } catch {
            if ($hadTask) {
                Write-Host "==> the service's host did not start; going back to task $HostTaskName"
                try {
                    if ($hadService) { Stop-HostService | Out-Null } else { Remove-HostService }
                } catch { Write-Warning "could not stop service ${ServiceName}: $_" }
                Stop-ProcessesUnder 'planck-host.exe' @($ServiceDir)
                schtasks /Run /TN $HostTaskName 2>&1 | Out-Null
            }
            throw
        }
        Remove-HostTask
        Remove-Item (Join-Path $InstallDir 'planck-host.exe'), (Join-Path $InstallDir 'run-host.cmd') -Force -ErrorAction SilentlyContinue
    }

    if ($HostMode -eq 'task') {
        Remove-HostService
        $cmdPath = Join-Path $InstallDir 'run-host.cmd'
        $lines = @(
            '@echo off',
            "cd /d `"$InstallDir`"",
            "`"$InstallDir\planck-host.exe`" $HostArgs > `"$InstallDir\planck-host.out.log`" 2> `"$InstallDir\planck-host.err.log`""
        )
        [System.IO.File]::WriteAllText($cmdPath, (($lines -join "`r`n") + "`r`n"), [System.Text.Encoding]::ASCII)
        $action = New-ScheduledTaskAction -Execute 'conhost.exe' -Argument "--headless cmd.exe /d /c `"$cmdPath`"" -WorkingDirectory $InstallDir
        $user = "$env:USERDOMAIN\$env:USERNAME"
        $principal = New-ScheduledTaskPrincipal -UserId $user -LogonType Interactive -RunLevel Limited
        $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew
        Write-Host "==> task $HostTaskName"
        Register-ScheduledTask -TaskName $HostTaskName -Action $action -Principal $principal -Settings $settings -Force | Out-Null
    }

    if (-not $NoShortcut) {
        $lnk = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs\Planck.lnk'
        $shell = New-Object -ComObject WScript.Shell
        $sc = $shell.CreateShortcut($lnk)
        $sc.TargetPath = Join-Path $InstallDir 'planck-client.exe'
        $sc.WorkingDirectory = $InstallDir
        $sc.IconLocation = "$(Join-Path $InstallDir 'planck-client.exe'),0"
        $sc.Save()
        Write-Host "==> shortcut $lnk"
    }

    if ($EnableSAS) {
        Write-Host '==> SoftwareSASGeneration = 1 (services may send Ctrl+Alt+Del)'
        Set-ItemProperty -Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System' -Name SoftwareSASGeneration -Type DWord -Value 1
    }
    if ($HostMode -eq 'task') {
        Invoke-Checked "start task $HostTaskName" { schtasks /Run /TN $HostTaskName }
    }
    if ($LaunchClient) {
        Write-Host '==> launching planck-client'
        Start-Process (Join-Path $InstallDir 'planck-client.exe') -WorkingDirectory $InstallDir
    }
    Write-Host "==> installed $version to $InstallDir"
} finally {
    Remove-Item -Recurse -Force $stage -ErrorAction SilentlyContinue
}
