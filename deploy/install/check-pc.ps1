# Windows contract checks. Never install software or create an instance.
$ErrorActionPreference = 'Stop'
$entry = Join-Path $PSScriptRoot 'setup.ps1'
function Assert-Rejection([hashtable]$Options, [string]$Expected) {
    try { & $entry @Options -CheckOnly }
    catch {
        if ($_.Exception.Message -notmatch $Expected) { throw }
        return
    }
    throw "Expected $Expected"
}
$pin = '0' * 64
Assert-Rejection @{Mode='Local';Kit=$entry;Sha256=$pin} 'SHA-256 mismatch'
Assert-Rejection @{Mode='Local';Origin='https://localhost'} 'Only Existing'
Assert-Rejection @{Mode='Desktop';Cli=$true;Deck=$true} 'Standalone'
Assert-Rejection @{Mode='Existing';Notifications=$true} 'Only Local'
Assert-Rejection @{Mode='Existing';Fingerprint=$pin;Origin='http://10.1.1.1'} 'private HTTPS'
Assert-Rejection @{Mode='Existing';Fingerprint=$pin;Origin='https://127.0.0.1'} 'loopback'
Assert-Rejection @{Mode='Existing';Fingerprint=$pin;Origin='https://10.0.0.1/owner'} 'private HTTPS'
Assert-Rejection @{Mode='Existing';Fingerprint=$pin;Origin='https://192.0.2.1'} 'private LAN'
Write-Output 'Windows installer input checks passed.'
