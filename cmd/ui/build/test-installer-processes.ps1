# SPDX-License-Identifier: AGPL-3.0-only
param([Parameter(Mandatory = $true)][string]$FixtureExe, [Parameter(Mandatory = $true)][string]$TestRoot, [switch]$Via32Bit)
$ErrorActionPreference = 'Stop'
if (Test-Path -LiteralPath $TestRoot) { throw 'Provide a new isolated test directory' }
$installRoot = Join-Path $TestRoot '安装 目录'
$otherRoot = Join-Path $TestRoot 'other-install'
New-Item -ItemType Directory -Path (Join-Path $installRoot 'bin'), (Join-Path $otherRoot 'bin') -Force | Out-Null
$children = @()
try {
  foreach ($relative in @('bin\ClassAegisLauncher.exe', 'ClassAegisService.exe', 'bin\ClassAegisCore.exe', 'bin\ClassAegisAbility.exe', 'bin\mpv.exe')) {
    $target = Join-Path $installRoot $relative
    Copy-Item -LiteralPath $FixtureExe -Destination $target
    $children += Start-Process -FilePath $target -WindowStyle Hidden -PassThru
  }
  $otherTarget = Join-Path $otherRoot 'bin\ClassAegisCore.exe'
  Copy-Item -LiteralPath $FixtureExe -Destination $otherTarget
  $excluded = Start-Process -FilePath $otherTarget -WindowStyle Hidden -PassThru
  $children += $excluded
  Start-Sleep -Milliseconds 300
  $powershellExe = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
  if ($Via32Bit) { $powershellExe = Join-Path $env:SystemRoot 'SysWOW64\WindowsPowerShell\v1.0\powershell.exe' }
  & $powershellExe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'Stop-ClassAegis.ps1') -InstallRoot $installRoot -InstallerProcessId $PID
  if ($LASTEXITCODE -ne 0) { throw 'Process stop helper failed' }
  foreach ($child in $children | Where-Object Id -ne $excluded.Id) {
    if (-not $child.WaitForExit(2000)) { throw "Test process is still running: $($child.Id)" }
  }
  $excluded.Refresh()
  if ($excluded.HasExited) { throw 'Process from another directory was stopped' }
  & $powershellExe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'Stop-ClassAegis.ps1') -InstallRoot $installRoot -InstallerProcessId $PID
  if ($LASTEXITCODE -ne 0) { throw 'Repeated stop should succeed' }
  . (Join-Path $PSScriptRoot 'Maintenance-ClassAegis.ps1')
  if (-not (Test-ClassAegisMaintenance $installRoot)) { throw 'Maintenance lease is not active' }
  & $powershellExe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot 'Stop-ClassAegis.ps1') -InstallRoot $installRoot -Action Complete -InstallerProcessId $PID
  if ($LASTEXITCODE -ne 0 -or (Test-ClassAegisMaintenance $installRoot)) { throw 'Maintenance was not released' }
  Write-Output 'PASS: all five installed test components stopped; other install preserved; repeat succeeds.'
} finally {
  foreach ($child in $children) {
    try { if (-not $child.HasExited) { $child.Kill(); $child.WaitForExit(2000) | Out-Null } } finally { $child.Dispose() }
  }
}
