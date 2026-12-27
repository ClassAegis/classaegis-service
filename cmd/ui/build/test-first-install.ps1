# SPDX-License-Identifier: AGPL-3.0-only
param([string]$TestRoot)
$ErrorActionPreference = 'Stop'
if (-not $TestRoot) { throw 'Provide an empty test directory outside any real installation' }
New-Item -ItemType Directory -Path $TestRoot | Out-Null
$tokens = $null
$errors = $null
$ast = [Management.Automation.Language.Parser]::ParseFile((Join-Path $PSScriptRoot 'Start-ClassAegis.ps1'), [ref]$tokens, [ref]$errors)
if ($errors) { throw ($errors | Out-String) }
$initializer = $ast.Find({param($node) $node -is [Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'Initialize-LocalConfiguration'}, $true)
if (-not $initializer) { throw 'Initializer function missing' }
# Execute only the real initializer function. Never start/elevate any process.
. ([scriptblock]::Create($initializer.Extent.Text))
$config = Join-Path $TestRoot 'config.toml'
Initialize-LocalConfiguration $config
$first = [IO.File]::ReadAllText($config)
if ($first -notmatch 'local_only = true' -or $first -notmatch 'ipc_token = "([a-f0-9]{64})"') { throw 'Generated local configuration is invalid' }
$firstToken = $Matches[1]
Initialize-LocalConfiguration $config
if ([IO.File]::ReadAllText($config) -ne $first) { throw 'Existing configuration was overwritten' }
$secondConfig = Join-Path $TestRoot 'second.toml'
Initialize-LocalConfiguration $secondConfig
$second = [IO.File]::ReadAllText($secondConfig)
if ($second.Contains($firstToken)) { throw 'Different machines share an IPC credential' }
Write-Output 'PASS: first-install config generated; existing config preserved; credentials unique.'
