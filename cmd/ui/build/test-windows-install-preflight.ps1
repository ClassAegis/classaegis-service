# SPDX-License-Identifier: AGPL-3.0-only
param(
    [Parameter(Mandatory)][string]$Installer,
    [Parameter(Mandatory)][string]$Sha256,
    [string]$ExpectedVersion = '0.1.20'
)
$ErrorActionPreference = 'Stop'
$acceptance = Join-Path $PSScriptRoot 'test-windows-install-acceptance.ps1'
$inputArgs = @{ Installer = $Installer; Sha256 = $Sha256; ExpectedVersion = $ExpectedVersion }
function Assert-Failure([scriptblock]$Check, [string]$Message) {
    try { & $Check }
    catch {
        if ($_.Exception.Message -notlike "*$Message*") { throw }
        Write-Output "PASS (rejected): $Message"
        return
    }
    throw "Expected rejection: $Message"
}
$initial = (Get-Item -LiteralPath $Installer).LastWriteTimeUtc
$result = & $acceptance @inputArgs
if ($result -notcontains 'Preflight passed. No installer or installed process was started.') { throw 'Unexpected preflight result.' }
Write-Output 'PASS: read-only preflight'
Assert-Failure { & $acceptance -Installer $Installer -Sha256 ('0' * 64) -ExpectedVersion $ExpectedVersion } 'SHA-256 mismatch'
Assert-Failure { & $acceptance -Installer $Installer -Sha256 $Sha256 -ExpectedVersion '0.0.0' } 'Unexpected package version'
Assert-Failure { & $acceptance @inputArgs -PreviousInstaller $Installer } 'Upgrade needs the previous installer'
Assert-Failure { & $acceptance @inputArgs -RunOnGuest } 'Execution requires GuestName'
Assert-Failure {
    & $acceptance @inputArgs -RunOnGuest -HostName $env:COMPUTERNAME -GuestName $env:COMPUTERNAME -GuestUuid ([guid]::NewGuid()) -Snapshot 'guard-test' -InstallRoot 'D:\ClassAegisService'
} 'Computer name is outside the test plan'
$fixture = Join-Path ([IO.Path]::GetTempPath()) "not-an-installer-$([guid]::NewGuid()).exe"
try {
    [IO.File]::WriteAllBytes($fixture, [byte[]]::new(128))
    Assert-Failure { & $acceptance -Installer $fixture -Sha256 (Get-FileHash -LiteralPath $fixture).Hash } 'Missing DOS header'
} finally {
    Remove-Item -LiteralPath $fixture -ErrorAction SilentlyContinue
}
if ((Get-Item -LiteralPath $Installer).LastWriteTimeUtc -ne $initial) { throw 'Package file was modified.' }
