# SPDX-License-Identifier: AGPL-3.0-only
param([string]$MpvRoot = $env:CLASSAEGIS_MPV_DIR)
$ErrorActionPreference = 'Stop'
$uiRoot = Split-Path -Parent $PSScriptRoot
$repoRoot = Resolve-Path (Join-Path $uiRoot '..\..')
$stageRoot = Join-Path $PSScriptRoot 'stage'
$binRoot = Join-Path $stageRoot 'bin'
$confRoot = Join-Path $stageRoot 'conf'
if (-not $env:GOCACHE) { $env:GOCACHE = Join-Path $repoRoot '.gocache' }
if (-not $env:GOMODCACHE) { $env:GOMODCACHE = (go env GOMODCACHE).Trim() }

if (-not $MpvRoot) { $MpvRoot = Join-Path $PSScriptRoot 'dependencies\mpv' }
$MpvRoot = (Resolve-Path -LiteralPath $MpvRoot).Path
foreach ($name in @('mpv.exe', 'd3dcompiler_43.dll', 'vulkan-1.dll', 'Vulkan-LICENSE.txt', 'Copyright.txt', 'LICENSE.GPL', 'LICENSE.LGPL')) {
  if (-not (Test-Path -LiteralPath (Join-Path $MpvRoot $name) -PathType Leaf)) { throw "Required mpv distribution file missing: $name. Set CLASSAEGIS_MPV_DIR to the complete, verified distribution." }
}
$stageRoot = [IO.Path]::GetFullPath($stageRoot)
if ($stageRoot -ne [IO.Path]::GetFullPath((Join-Path $uiRoot 'build\stage'))) { throw 'Unexpected staging directory' }
Remove-Item -LiteralPath $stageRoot -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force $binRoot, $confRoot | Out-Null

Push-Location $repoRoot
try {
  $targets = @(
    @{ Name = 'ClassAegisSetup.exe'; Package = './cmd/installerhelper'; Gui = $true },
    @{ Name = 'ClassAegisCore.exe'; Package = './cmd/core'; Gui = $false },
    @{ Name = 'ClassAegisAbility.exe'; Package = './cmd/ability'; Gui = $false },
    @{ Name = 'ClassAegisLauncher.exe'; Package = './cmd/launcher'; Gui = $true },
    @{ Name = 'ClassAegisCtl.exe'; Package = './cmd/ocmctl'; Gui = $false },
    @{ Name = 'ClassAegisDebug.exe'; Package = './cmd/agent'; Gui = $false },
    @{ Name = 'ClassAegisScreen.exe'; Package = './cmd/screenserver'; Gui = $false }
  )
  foreach ($target in $targets) {
    $flags = '-s -w'
    if ($target.Gui) { $flags += ' -H windowsgui' }
    & go build -trimpath -ldflags $flags -o (Join-Path $binRoot $target.Name) $target.Package
    if ($LASTEXITCODE -ne 0) { throw "Build failed: $($target.Name)" }
  }
  & dotnet.exe publish (Join-Path $repoRoot 'cmd\widget\ClassAegisWidget.csproj') -c Release -r win-x64 --self-contained true -o (Join-Path $binRoot 'widget') -p:DebugType=None -p:NuGetAudit=false
  if ($LASTEXITCODE -ne 0) { throw 'Build failed: ClassAegisWidget.exe' }
  Copy-Item (Join-Path $repoRoot 'conf\config.example.toml') (Join-Path $confRoot 'config.example.toml')
  Copy-Item (Join-Path $repoRoot 'conf\av-signatures.example.json'), (Join-Path $repoRoot 'conf\popup-rules.example.json') $confRoot
  Copy-Item (Join-Path $MpvRoot 'mpv.exe'), (Join-Path $MpvRoot 'd3dcompiler_43.dll'), (Join-Path $MpvRoot 'vulkan-1.dll') $binRoot
  if (Test-Path -LiteralPath (Join-Path $MpvRoot 'mpv')) { Copy-Item -LiteralPath (Join-Path $MpvRoot 'mpv') -Destination $binRoot -Recurse }
  $licenseRoot = Join-Path $stageRoot 'licenses'
  $docsRoot = Join-Path $stageRoot 'docs'
  New-Item -ItemType Directory -Force $licenseRoot, $docsRoot | Out-Null
  Copy-Item (Join-Path $repoRoot 'LICENSE') (Join-Path $licenseRoot 'ClassAegis-LICENSE.txt')
  foreach ($name in @('SECURITY.md','CONTRIBUTING.md','CODE_OF_CONDUCT.md')) { Copy-Item (Join-Path $repoRoot $name) $docsRoot }
  foreach ($name in @('AGPL-3.0-ONLY.txt','COPYRIGHT')) { Copy-Item (Join-Path $repoRoot $name) $licenseRoot }
  foreach ($name in @('Copyright.txt','LICENSE.GPL','LICENSE.LGPL')) { Copy-Item (Join-Path $MpvRoot $name) (Join-Path $licenseRoot "mpv-$name") }
  Copy-Item (Join-Path $MpvRoot 'Vulkan-LICENSE.txt') $licenseRoot
  Copy-Item (Join-Path $PSScriptRoot 'THIRD-PARTY-NOTICES.txt') $licenseRoot
  Copy-Item (Join-Path $repoRoot 'docs\installer.md'), (Join-Path $repoRoot 'docs\ui-integration.md'), (Join-Path $repoRoot 'docs\design-stream.md'), (Join-Path $repoRoot 'docs\design-remote-desktop-local.md') $docsRoot
  Copy-Item (Join-Path $repoRoot 'docs\design-messages.md'), (Join-Path $repoRoot 'docs\remote-control-comparison.md') $docsRoot
  Copy-Item (Join-Path $PSScriptRoot 'Start-ClassAegis.ps1') $stageRoot
  Copy-Item (Join-Path $PSScriptRoot 'Maintenance-ClassAegis.ps1') $stageRoot

  $requiredFiles = @(
    'ClassAegisSetup.exe',
    'ClassAegisCore.exe',
    'ClassAegisAbility.exe',
    'ClassAegisLauncher.exe',
    'ClassAegisCtl.exe',
    'ClassAegisDebug.exe',
    'ClassAegisScreen.exe',
    'widget\ClassAegisWidget.exe',
    'widget\hostfxr.dll',
    'widget\PresentationFramework.dll',
    'widget\licenses\dotnet-LICENSE.txt',
    'mpv.exe',
    'd3dcompiler_43.dll',
    'vulkan-1.dll'
  )
  foreach ($name in $requiredFiles) {
    $stagedFile = Join-Path $binRoot $name
    if (-not (Test-Path $stagedFile -PathType Leaf) -or (Get-Item $stagedFile).Length -eq 0) {
      throw "Required Service component missing from installer stage: $name"
    }
  }
  if (-not (Test-Path (Join-Path $confRoot 'config.example.toml') -PathType Leaf)) {
    throw 'Required Service configuration template missing from installer stage'
  }
  $clamRoot = $env:CLASSAEGIS_CLAMAV_DIR
  if (-not $clamRoot) { $clamRoot = Join-Path $PSScriptRoot 'dependencies/clamav' }
  $database = $env:CLASSAEGIS_CLAMAV_DB
  if (-not $database) { $database = Join-Path $clamRoot 'database' }
  $clamBin = Join-Path $binRoot 'clamav'
  $dbTarget = Join-Path $clamBin 'database'
  New-Item -ItemType Directory -Force $dbTarget | Out-Null
  foreach ($name in @('clamd.exe','freshclam.exe','libclamav.dll','libfreshclam.dll','COPYING.txt')) {
    if (-not (Test-Path (Join-Path $clamRoot $name) -PathType Leaf)) { throw "Missing ClamAV dependency: $name" }
  }
  Copy-Item (Join-Path $clamRoot '*.dll'), (Join-Path $clamRoot 'clamd.exe'), (Join-Path $clamRoot 'freshclam.exe') $clamBin
  Copy-Item (Join-Path $clamRoot 'COPYING.txt') (Join-Path $licenseRoot 'ClamAV-COPYING.txt')
  foreach ($name in @('main.cvd','daily.cvd','bytecode.cvd')) {
    Copy-Item -LiteralPath (Join-Path $database $name) -Destination $dbTarget
  }
  Copy-Item (Join-Path $repoRoot 'docs/design-av.md') $docsRoot
  $manifest = @(Get-ChildItem -LiteralPath $stageRoot -Recurse -File | Sort-Object FullName | ForEach-Object {
    $stream = [IO.File]::OpenRead($_.FullName)
    $sha = [Security.Cryptography.SHA256]::Create()
    try { $hash = [BitConverter]::ToString($sha.ComputeHash($stream)).Replace('-','').ToLowerInvariant() }
    finally { $sha.Dispose(); $stream.Dispose() }
    [ordered]@{ path = $_.FullName.Substring($stageRoot.Length + 1).Replace('\','/'); size = $_.Length; sha256 = $hash }
  })
  ConvertTo-Json -InputObject $manifest -Depth 4 | Set-Content -LiteralPath (Join-Path $stageRoot 'components.json') -Encoding UTF8
} finally {
  Pop-Location
}

Write-Host 'ClassAegisService components staged for packaging'
