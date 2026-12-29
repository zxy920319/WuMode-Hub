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
# Load the actual installer functions without installing anything.
$ast = [scriptblock]::Create((Get-Content $entry -Raw)).Ast
$check = $ast.Find({ param($n)
    $n -is [Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -eq 'Assert-WuModeSignature'
}, $true)
if (!$check) { throw 'Missing signature gate' }
. ([scriptblock]::Create($check.Extent.Text))
& {
    $new = '7659F19EFED17A64E7D5FF38842D7B8823412D34'
    $old = '75809A309210F8FA716BA6BA331E6A0A873075DD'
    $original = 'aee8da8a93b93b6257ef07d7bbdfada8a23bab2bd44877f3bd8d66adaa6102f9'
    $previous = 'Cli/releases/download/cli-2026.12.28'
    $next = 'Cli/releases/download/cli-2027.01.01'
    function Get-FileHash { @{ Hash=$actual } }
    function Get-AuthenticodeSignature { @{ Status=$status; SignerCertificate=@{ Thumbprint=$publisher } } }
    function Deny([string]$tag, [string]$expected) {
        try { Assert-WuModeSignature 'test' $tag $expected }
        catch { if ($_.Exception.Message -match 'SHA-256 mismatch|Untrusted preview') { return }; throw }
        throw 'Unexpected signer accepted'
    }
    $publisher=$old; $actual=$original; $status='Valid'
    Assert-WuModeSignature 'test' $previous $original
    Assert-WuModeSignature 'test'
    Deny $next $original
    $actual='b'*64
    Deny $previous $actual
    Deny '' ''
    $publisher=$new
    Assert-WuModeSignature 'test' $next $actual
    Assert-WuModeSignature 'test'
    Deny $next $original
    $status='UnknownError'
    Deny $next $actual
}
Write-Output 'Windows installer input and signer checks passed.'
