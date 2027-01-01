# SPDX-License-Identifier: AGPL-3.0-only
#requires -Version 5.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Installer,
    [Parameter(Mandatory)][ValidatePattern('^[0-9a-fA-F]{64}$')][string]$Sha256,
    [string]$ExpectedVersion = '0.1.20',
    [string]$PreviousInstaller,
    [string]$PreviousSha256,
    [string]$PreviousVersion = '0.1.19',
    [switch]$RunOnGuest,
    [string]$GuestName,
    [guid]$GuestUuid,
    [string]$HostName,
    [string]$Snapshot,
    [string]$InstallRoot
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$processNames = @('ClassAegisService', 'ClassAegisLauncher', 'ClassAegisCore', 'ClassAegisAbility', 'ClassAegisWidget')
$runKeys = @('HKLM:\Software\Microsoft\Windows\CurrentVersion\Run',
    'HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Run',
    'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run')
$uninstallKeys = @('HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall',
    'HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall',
    'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall') | ForEach-Object { Join-Path $_ 'ClassAegisService' }
$startAll = Join-Path ([Environment]::GetFolderPath('CommonPrograms')) 'ClassAegis - Start All.lnk'
$handles = [System.Collections.Generic.List[System.IDisposable]]::new()

function Get-VerifiedPackage([string]$Path, [string]$Hash, [string]$Version) {
    if ($Hash -notmatch '^[0-9a-fA-F]{64}$') { throw 'Provide a trusted SHA-256 for each package.' }
    if ($Version -notmatch '^\d+\.\d+\.\d+$') { throw 'Expected a three-part version.' }
    $file = Get-Item -LiteralPath $Path
    if ($file -isnot [System.IO.FileInfo] -or $file.Extension -ne '.exe' -or $file.Length -lt 64) {
        throw "Not a Windows installer file: $Path"
    }
    $stream = [System.IO.File]::Open($file.FullName, 'Open', 'Read', 'Read')
    $handles.Add($stream)
    $actual = (Get-FileHash -InputStream $stream -Algorithm SHA256).Hash
    if ($actual -ne $Hash) { throw "SHA-256 mismatch: $Path" }
    $stream.Position = 0
    $reader = [System.IO.BinaryReader]::new($stream, [Text.Encoding]::ASCII, $true)
    try {
        if ($reader.ReadUInt16() -ne 0x5a4d) { throw "Missing DOS header: $Path" }
        $stream.Position = 60
        $offset = $reader.ReadInt32()
        if ($offset -lt 64 -or $offset -gt $stream.Length - 4) { throw "Invalid PE offset: $Path" }
        $stream.Position = $offset
        if ($reader.ReadUInt32() -ne 0x4550) { throw "Missing PE header: $Path" }
    } finally { $reader.Dispose() }
    if ($file.VersionInfo.ProductVersion -ne $Version) { throw "Unexpected package version: $Path" }
    Write-Host "Verified PE, version and SHA-256: $($file.FullName) ($($file.Length) bytes, $actual, expected version $Version)"
    return $file.FullName
}

function Get-ClassAegisRunEntries {
    foreach ($key in $runKeys) {
        if (Test-Path -LiteralPath $key) {
            (Get-Item -LiteralPath $key).GetValueNames() | Where-Object { $_ -in $processNames } |
                ForEach-Object { [pscustomobject]@{ Name = $_; Command = (Get-Item -LiteralPath $key).GetValue($_) } }
        }
    }
}

function Get-ClassAegisRegistrations {
    foreach ($key in $uninstallKeys) {
        if (Test-Path -LiteralPath $key) { Get-Item -LiteralPath $key }
    }
}

function Assert-Guest {
    if (-not $GuestName -or -not $GuestUuid -or -not $HostName -or -not $Snapshot -or -not $InstallRoot) {
        throw 'Execution requires GuestName, GuestUuid, HostName, Snapshot and InstallRoot.'
    }
    if ($GuestName -eq $HostName -or $env:COMPUTERNAME -ne $GuestName) { throw 'Computer name is outside the test plan.' }
    $system = Get-CimInstance Win32_ComputerSystem
    $product = Get-CimInstance Win32_ComputerSystemProduct
    if ($system.Model -notmatch 'Virtual Machine|VMware Virtual Platform|VirtualBox|KVM|QEMU' -or
        ([guid]$product.UUID) -ne $GuestUuid -or $GuestUuid -eq [guid]::Empty) { throw 'Unrecognized guest identity.' }
    $principal = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
    if (-not [Environment]::Is64BitProcess -or -not [Environment]::UserInteractive -or
        (Get-Process -Id $PID).SessionId -eq 0 -or
        -not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        throw 'Run from an elevated 64-bit PowerShell in the guest desktop.'
    }
    if (-not [IO.Path]::IsPathRooted($InstallRoot) -or $InstallRoot -notmatch '^[A-Za-z]:\\[^"<>|?*:]+$') {
        throw 'Installation requires an absolute path on a local drive.'
    }
    $script:root = [IO.Path]::GetFullPath($InstallRoot).TrimEnd('\')
    $parent = [IO.Path]::GetDirectoryName($root)
    $drive = [IO.DriveInfo]::new([IO.Path]::GetPathRoot($root))
    if (-not $parent -or $drive.DriveType -ne 'Fixed' -or $drive.DriveFormat -ne 'NTFS' -or
        $root -match '^D:\\ClassAegisService(?:\\|$)' -or (Test-Path -LiteralPath $root)) {
        throw 'Choose a new test directory on guest NTFS outside D:\ClassAegisService.'
    }
    for ($dir = Get-Item -LiteralPath $parent; $dir; $dir = $dir.Parent) {
        if ($dir -isnot [IO.DirectoryInfo] -or $dir.Attributes -band [IO.FileAttributes]::ReparsePoint) {
            throw 'Installation path must not cross a link or junction.'
        }
    }
    if ((Get-Service -Name ClassAegisCore -ErrorAction SilentlyContinue) -or
        (Get-Process -Name $processNames -ErrorAction SilentlyContinue) -or
        (Get-ClassAegisRunEntries) -or (Get-ClassAegisRegistrations) -or
        (Test-Path -LiteralPath $startAll) -or (Test-Path -LiteralPath 'D:\ClassAegisService') -or
        (Get-NetTCPConnection -State Listen | Where-Object LocalPort -in 39817,39818)) {
        throw 'Existing installation, launch entries, processes or services detected. Restore the clean guest snapshot.'
    }
    Write-Output "Guest: $GuestName, UUID: $GuestUuid, rollback snapshot declared by operator: $Snapshot"
}

function Invoke-Installer([string]$File, [string]$Arguments) {
    $proc = Start-Process -FilePath $File -ArgumentList $Arguments -WindowStyle Hidden -PassThru
    try {
        if (-not $proc.WaitForExit(600000)) { throw "Setup timed out (PID $($proc.Id)). Inspect the guest and revert the snapshot." }
        if ($proc.ExitCode -ne 0) { throw "Setup failed (PID $($proc.Id), exit $($proc.ExitCode))." }
    } finally { $proc.Dispose() }
}

function Wait-ForProcess([string]$RelativePath, [int]$ExceptPid = 0) {
    $exe = Join-Path $root $RelativePath
    $probe = [Diagnostics.Stopwatch]::StartNew()
    do {
        $candidate = Get-Process -Name ([IO.Path]::GetFileNameWithoutExtension($exe)) -ErrorAction SilentlyContinue |
            Where-Object { $_.Id -ne $ExceptPid -and $_.Path -eq $exe } | Select-Object -First 1
        if ($candidate) { return $candidate }
        Start-Sleep -Milliseconds 500
    } while ($probe.Elapsed.TotalSeconds -lt 60)
    throw "Expected a running instance of $RelativePath."
}

function Assert-Installed([string]$Version) {
    $registration = @(Get-ClassAegisRegistrations)
    if ($registration.Count -ne 1 -or $registration[0].GetValue('DisplayVersion') -ne $Version -or
        ([string]$registration[0].GetValue('InstallLocation')).Trim('"') -ne $root) { throw "Incorrect registration for $Version." }
    $service = Get-CimInstance Win32_Service -Filter "Name='ClassAegisCore'"
    if (-not $service -or $service.State -ne 'Running' -or $service.StartMode -ne 'Auto' -or $service.StartName -ne 'NT SERVICE\ClassAegisCore') {
        throw 'Core service failed to start under its service account.'
    }
    $core = Wait-ForProcess 'bin\ClassAegisCore.exe'
    if ($core.Id -ne $service.ProcessId) { throw 'Core process does not match the installed service.' }
    $ui = Wait-ForProcess 'ClassAegisService.exe'
    $widget = Wait-ForProcess 'bin\widget\ClassAegisWidget.exe'
    $session = (Get-Process -Id $PID).SessionId
    if ($ui.SessionId -ne $session -or $widget.SessionId -ne $session) { throw 'UI or Widget started in the wrong session.' }
    $entries = @(Get-ClassAegisRunEntries)
    if ($entries.Count -ne 2 -or -not (Test-Path -LiteralPath $startAll)) { throw 'Login entries or Start All shortcut missing.' }
    foreach ($entry in $entries) {
        $expected = if ($entry.Name -eq 'ClassAegisService') { '"' + $ui.Path + '" --background' } else { '"' + $widget.Path + '"' }
        if ($entry.Command -ne $expected) { throw "Unexpected login command for $($entry.Name)." }
    }
    Write-Output "Installed $Version, Core PID $($core.Id), UI PID $($ui.Id), Widget PID $($widget.Id), session $session"
}

function Confirm-DesktopCheck([string]$Prompt) {
    if ((Read-Host "$Prompt。通过后输入 PASS") -cne 'PASS') { throw 'Desktop observation was not confirmed.' }
}

try {
    $new = Get-VerifiedPackage $Installer $Sha256 $ExpectedVersion
    $old = $null
    if ($PreviousInstaller -or $PreviousSha256) {
        if (-not $PreviousInstaller -or -not $PreviousSha256 -or [version]$PreviousVersion -ge [version]$ExpectedVersion) {
            throw 'Upgrade needs the previous installer, its SHA-256 and an earlier version.'
        }
        $old = Get-VerifiedPackage $PreviousInstaller $PreviousSha256 $PreviousVersion
    }
    if (-not $RunOnGuest) {
        Write-Output 'Preflight passed. No installer or installed process was started.'
        return
    }
    Assert-Guest
    $config = Join-Path $root 'conf\config.toml'
    if ($old) {
        Invoke-Installer $old "/S /D=$root"
        Assert-Installed $PreviousVersion
        # Use a harmless TOML comment as a persistent test marker. Never print the configuration.
        Add-Content -LiteralPath $config -Encoding ASCII -Value "# install-acceptance $([guid]::NewGuid())"
        $before = (Get-FileHash -LiteralPath $config).Hash
        Invoke-Installer $new "/S /UPDATE /D=$root"
        Assert-Installed $ExpectedVersion
        if ((Get-FileHash -LiteralPath $config).Hash -ne $before) { throw 'Upgrade changed the test configuration.' }
        Write-Output 'Upgrade preserved the configuration SHA-256.'
    } else {
        Invoke-Installer $new "/S /D=$root"
        Assert-Installed $ExpectedVersion
    }

    # Only crash the exact installed service and Ability, after checking their paths.
    $core = Wait-ForProcess 'bin\ClassAegisCore.exe'
    $core.Kill()
    $nextCore = Wait-ForProcess 'bin\ClassAegisCore.exe' $core.Id
    if ((Get-CimInstance Win32_Service -Filter "Name='ClassAegisCore'").ProcessId -ne $nextCore.Id) { throw 'Replacement is not the SCM service.' }
    Write-Output "SCM recovery: $($core.Id) -> $($nextCore.Id)"

    Confirm-DesktopCheck '请通过课佑管家托盘打开主窗口，关闭后等待超过五分钟，再从托盘重开，核对同一实例可用且无空白'
    # A valid isolated configuration is required for the launcher to start Ability.
    Confirm-DesktopCheck '请从开始菜单运行 ClassAegis - Start All，确认本机功能页可用'
    $launcher = Wait-ForProcess 'bin\ClassAegisLauncher.exe'
    $ability = Wait-ForProcess 'bin\ClassAegisAbility.exe'
    if ((Get-CimInstance Win32_Process -Filter "ProcessId=$($ability.Id)").ParentProcessId -ne $launcher.Id) { throw 'Ability is not a child of the installed launcher.' }
    $ability.Kill()
    $nextAbility = Wait-ForProcess 'bin\ClassAegisAbility.exe' $ability.Id
    if ((Get-CimInstance Win32_Process -Filter "ProcessId=$($nextAbility.Id)").ParentProcessId -ne $launcher.Id) { throw 'Ability replacement was not started by the launcher.' }
    Write-Output "Launcher recovery: $($ability.Id) -> $($nextAbility.Id)"

    $before = (Get-FileHash -LiteralPath $config).Hash
    Invoke-Installer (Join-Path $root 'uninstall.exe') '/S'
    # NSIS may continue uninstalling from a temporary child after its stub exits.
    $deadline = [DateTime]::UtcNow.AddSeconds(60)
    while ((Test-Path -LiteralPath (Join-Path $root 'uninstall.exe')) -and [DateTime]::UtcNow -lt $deadline) {
        Start-Sleep -Milliseconds 500
    }
    if ((Get-Service -Name ClassAegisCore -ErrorAction SilentlyContinue) -or
        (Get-Process -Name $processNames -ErrorAction SilentlyContinue) -or
        (Get-ClassAegisRunEntries) -or (Get-ClassAegisRegistrations) -or (Test-Path -LiteralPath $startAll) -or
        (Test-Path -LiteralPath (Join-Path $root 'ClassAegisService.exe')) -or
        (Test-Path -LiteralPath (Join-Path $root 'uninstall.exe'))) { throw 'Uninstall left registered or running components.' }
    if ((Get-FileHash -LiteralPath $config).Hash -ne $before) { throw 'Uninstall did not preserve the test configuration.' }
    Write-Output 'Uninstall removed the main executable, uninstaller, service and launch entries. Test configuration remains unchanged.'
    Get-ChildItem -LiteralPath $root -Force | Select-Object Name, Mode
} finally {
    foreach ($handle in $handles) { $handle.Dispose() }
}
