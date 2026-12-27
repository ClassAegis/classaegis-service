# SPDX-License-Identifier: AGPL-3.0-only
param([switch]$BackendOnly, [switch]$InitializeOnly)
$ErrorActionPreference = 'Stop'
$launcher = Join-Path $PSScriptRoot 'bin\ClassAegisLauncher.exe'
$config = Join-Path $PSScriptRoot 'conf\config.toml'
. (Join-Path $PSScriptRoot 'Maintenance-ClassAegis.ps1')
if (Test-ClassAegisMaintenance $PSScriptRoot) {
  Write-Output 'Installation maintenance is active; startup skipped.'
  exit 0
}
function Initialize-LocalConfiguration([string]$config) {
  if (-not (Test-Path -LiteralPath $config)) {
    $random = [Security.Cryptography.RandomNumberGenerator]::Create()
    $bytes = New-Object byte[] 32
    try { $random.GetBytes($bytes) } finally { $random.Dispose() }
    $token = [BitConverter]::ToString($bytes).Replace('-','').ToLowerInvariant()
    $sn = 'local-' + [Guid]::NewGuid().ToString('N')
    $content = "[device]`r`nschool_code = `"local`"`r`nsn = `"$sn`"`r`n`r`n[agent]`r`nlocal_only = true`r`nipc_token = `"$token`"`r`nheartbeat_seconds = 60`r`n`r`n[popup]`r`nenabled = false`r`n`r`n[av]`r`ndefault_on_detect = `"report`"`r`n"
    # CreateNew protects an existing deployment config from races and upgrades.
    $stream = [IO.File]::Open($config, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
    try { $data = [Text.Encoding]::UTF8.GetBytes($content); $stream.Write($data, 0, $data.Length) }
    finally { $stream.Dispose() }
  }
}
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = New-Object Security.Principal.WindowsPrincipal($identity)
$isAdmin = $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
  $arguments = '-NoProfile -ExecutionPolicy Bypass -File "{0}" -BackendOnly' -f $PSCommandPath
  if ($InitializeOnly) { $arguments += ' -InitializeOnly' }
  Start-Process -FilePath (Join-Path $PSHOME 'powershell.exe') -ArgumentList $arguments -Verb RunAs -WindowStyle Hidden -Wait
} else {
  if (Test-ClassAegisMaintenance $PSScriptRoot) { exit 0 }
  Initialize-LocalConfiguration $config
  if (-not $InitializeOnly) {
    Start-Process -FilePath $launcher -ArgumentList @('-config', ('"{0}"' -f $config)) -WorkingDirectory $PSScriptRoot -WindowStyle Hidden
  }
}
if (-not $BackendOnly -and -not $InitializeOnly) {
  Start-Process -FilePath (Join-Path $PSScriptRoot 'ClassAegisService.exe') -WorkingDirectory $PSScriptRoot
}
