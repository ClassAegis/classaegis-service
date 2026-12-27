# SPDX-License-Identifier: AGPL-3.0-only
function Test-ClassAegisMaintenance([string]$Root) {
  $marker = Join-Path $Root '.classaegis-maintenance.json'
  if (-not (Test-Path -LiteralPath $marker)) { return $false }
  try {
    $lease = [IO.File]::ReadAllText($marker) | ConvertFrom-Json
    if ([long]$lease.expiresUnixMs -le [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()) { return $false }
    $owner = Get-Process -Id ([int]$lease.ownerPid) -ErrorAction SilentlyContinue
    if (-not $owner) { return $false }
    try {
      $started = ([DateTimeOffset]$owner.StartTime.ToUniversalTime()).ToUnixTimeMilliseconds()
      return [Math]::Abs($started - [long]$lease.ownerStartUnixMs) -le 1
    } finally { $owner.Dispose() }
  } catch { return $false }
}

function Set-ClassAegisMaintenance([string]$Root, [int]$OwnerId) {
  $marker = Join-Path $Root '.classaegis-maintenance.json'
  if (Test-ClassAegisMaintenance $Root) {
    $existing = [IO.File]::ReadAllText($marker) | ConvertFrom-Json
    if ([int]$existing.ownerPid -eq $OwnerId) { return }
    # Nested uninstallers inherit the parent installer's lease; they must not
    # release it while the parent is still replacing files.
    $ancestor = $OwnerId
    for ($level = 0; $level -lt 16 -and $ancestor -gt 0; $level++) {
      $entry = Get-CimInstance Win32_Process -Filter "ProcessId = $ancestor" -ErrorAction Stop
      if (-not $entry) { break }
      $ancestor = [int]$entry.ParentProcessId
      if ($ancestor -eq [int]$existing.ownerPid) { return }
    }
    throw 'Another installer is maintaining this directory.'
  }
  $owner = Get-Process -Id $OwnerId -ErrorAction Stop
  try {
    $lease = [ordered]@{
      ownerPid = $OwnerId
      ownerStartUnixMs = ([DateTimeOffset]$owner.StartTime.ToUniversalTime()).ToUnixTimeMilliseconds()
      expiresUnixMs = [DateTimeOffset]::UtcNow.AddHours(2).ToUnixTimeMilliseconds()
    }
    New-Item -ItemType Directory -Path $Root -Force | Out-Null
    [IO.File]::WriteAllText($marker, ($lease | ConvertTo-Json), (New-Object Text.UTF8Encoding($false)))
  } finally { $owner.Dispose() }
}

function Clear-ClassAegisMaintenance([string]$Root, [int]$OwnerId) {
  $marker = Join-Path $Root '.classaegis-maintenance.json'
  if (-not (Test-Path -LiteralPath $marker)) { return }
  $lease = [IO.File]::ReadAllText($marker) | ConvertFrom-Json
  # An old uninstaller must not clear the lease owned by its parent installer.
  if ([int]$lease.ownerPid -eq $OwnerId -or -not (Test-ClassAegisMaintenance $Root)) {
    Remove-Item -LiteralPath $marker -Force
  }
}
