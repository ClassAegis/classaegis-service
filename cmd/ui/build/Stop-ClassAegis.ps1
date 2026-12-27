# SPDX-License-Identifier: AGPL-3.0-only
param(
  [Parameter(Mandatory = $true)][string]$InstallRoot,
  [ValidateSet('Prepare', 'Complete')][string]$Action = 'Prepare',
  [int]$InstallerProcessId = $PID
)
$ErrorActionPreference = 'Stop'

# NSIS is 32-bit: System32 is redirected to SysWOW64, whose Get-Process.Path
# cannot inspect x64 components. Re-enter through Sysnative before enumeration.
if ([Environment]::Is64BitOperatingSystem -and -not [Environment]::Is64BitProcess) {
  & "$env:SystemRoot\Sysnative\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -ExecutionPolicy Bypass -File $PSCommandPath -InstallRoot $InstallRoot -Action $Action -InstallerProcessId $InstallerProcessId
  exit $LASTEXITCODE
}
. (Join-Path $PSScriptRoot 'Maintenance-ClassAegis.ps1')
$logFile = Join-Path $env:TEMP ("ClassAegis-maintenance-$InstallerProcessId.log")
function Write-MaintenanceLog([string]$Message) {
  ('{0:o} {1}' -f [DateTime]::UtcNow, $Message) | Add-Content -LiteralPath $logFile -Encoding UTF8
  Write-Output $Message
}

try {
  $rootPath = [IO.Path]::GetFullPath($InstallRoot).TrimEnd('\')
  if (-not [IO.Path]::IsPathRooted($InstallRoot) -or $rootPath -eq [IO.Path]::GetPathRoot($rootPath).TrimEnd('\')) {
    throw 'A specific absolute installation directory is required.'
  }
  if ($Action -eq 'Complete') {
    Clear-ClassAegisMaintenance $rootPath $InstallerProcessId
    Write-MaintenanceLog "Maintenance released: $rootPath"
    exit 0
  }
  Set-ClassAegisMaintenance $rootPath $InstallerProcessId
  Write-MaintenanceLog "Maintenance entered: $rootPath; x64=$([Environment]::Is64BitProcess)"
  # Give a maintenance-aware guardian time to exit and reap its children.
  Start-Sleep -Milliseconds 600
  # Use exact executable paths, never a process name or an entire process tree.
  # Stop the guardian first so it cannot restart Core/Ability during installation.
  $relativePaths = @(
    'bin\ClassAegisLauncher.exe', 'ClassAegisService.exe',
    'bin\ClassAegisCore.exe', 'bin\ClassAegisAbility.exe',
    'bin\ClassAegisDebug.exe', 'bin\ClassAegisCtl.exe',
    'bin\ClassAegisScreen.exe', 'bin\mpv.exe'
  )
  $targetPaths = @($relativePaths | ForEach-Object { [IO.Path]::GetFullPath((Join-Path $rootPath $_)) })
  $processNames = @($relativePaths | ForEach-Object { [IO.Path]::GetFileNameWithoutExtension($_) })

  function Get-InstalledProcesses {
    foreach ($process in @(Get-Process -Name $processNames -ErrorAction SilentlyContinue)) {
      try {
        $executablePath = $process.Path
        if (-not $executablePath) { throw "Cannot read executable path for $($process.ProcessName) PID $($process.Id)" }
        if ($targetPaths -contains $executablePath) { $process } else { $process.Dispose() }
      } catch {
        if ($process.HasExited) { $process.Dispose(); continue }
        $process.Dispose()
        throw
      }
    }
  }

  for ($attempt = 0; $attempt -lt 5; $attempt++) {
    $snapshot = @(Get-InstalledProcesses)
    foreach ($targetPath in $targetPaths) {
      foreach ($candidate in $snapshot) {
        $process = $candidate
        if (-not [string]::Equals($process.Path, $targetPath, [StringComparison]::OrdinalIgnoreCase)) { continue }
        try {
          if ($process.HasExited) { continue }
          Write-MaintenanceLog ('Stopping {0} (PID {1})' -f $targetPath, $process.Id)
          $process.Kill()
          if (-not $process.WaitForExit(10000)) { throw "Process did not exit: $targetPath" }
        } catch { if (-not $process.HasExited) { throw } }
      }
    }
    foreach ($process in $snapshot) { $process.Dispose() }
    Start-Sleep -Milliseconds 250
    $remaining = @(Get-InstalledProcesses)
    $remainingCount = $remaining.Count
    foreach ($process in $remaining) { $process.Dispose() }
    if ($remainingCount -eq 0) {
      # Wait for executable/image locks to disappear before copying new files.
      foreach ($file in @($targetPaths) + @((Join-Path $rootPath 'bin\d3dcompiler_43.dll'), (Join-Path $rootPath 'bin\vulkan-1.dll'))) {
        if (-not (Test-Path -LiteralPath $file -PathType Leaf)) { continue }
        $released = $false
        for ($retry = 0; $retry -lt 20; $retry++) {
          try {
            $probe = [IO.File]::Open($file, [IO.FileMode]::Open, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)
            $probe.Dispose(); $released = $true; break
          } catch { Start-Sleep -Milliseconds 250 }
        }
        if (-not $released) { throw "File remains locked or is not writable: $file" }
      }
      Write-MaintenanceLog 'Installation directory processes stopped; executable files released.'
      exit 0
    }
  }
  throw 'Some installation directory processes are still running.'
} catch {
  Write-MaintenanceLog ("ERROR: " + $_.Exception.Message)
  Write-Error $_ -ErrorAction Continue
  exit 1
}
