#requires -Version 7.2
# Maintainer only. Sign a reviewed, newly-built CLI without replacing any installed file.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Source,
    [Parameter(Mandatory)][ValidatePattern('^[0-9a-f]{64}\z')][string]$Sha256,
    [Parameter(Mandatory)][string]$Destination,
    [Parameter(Mandatory)][string]$SignTool
)
$ErrorActionPreference = 'Stop'
$pin = '7659F19EFED17A64E7D5FF38842D7B8823412D34'
$cert = Get-Item -LiteralPath "Cert:\CurrentUser\My\$pin"
if (!$cert.HasPrivateKey -or !$cert.Verify() -or $cert.Subject -ne 'CN=WuMode' -or
    $cert.EnhancedKeyUsageList.ObjectId -notcontains '1.3.6.1.5.5.7.3.3') { throw 'WuMode signing identity unavailable' }
$tool = (Get-Item -LiteralPath $SignTool).FullName
$sdk = Get-AuthenticodeSignature -LiteralPath $tool
if ($sdk.Status -ne 'Valid' -or $sdk.SignerCertificate.Subject -notmatch '(^|, )O=Microsoft Corporation(,|$)' -or
    [IO.Path]::GetFileName($tool) -ne 'signtool.exe') { throw 'Expected Microsoft SDK SignTool' }
$inputFile = Get-Item -LiteralPath $Source
if ($inputFile.Name -ne 'wumode.exe' -or (Get-FileHash -LiteralPath $inputFile.FullName).Hash -ne $Sha256 -or
    (Get-AuthenticodeSignature -LiteralPath $inputFile.FullName).Status -ne 'NotSigned') { throw 'Expected reviewed unsigned wumode.exe' }
$folder = New-Item -ItemType Directory -Path $Destination
$file = Join-Path $folder.FullName 'wumode.exe'
[IO.File]::Copy($inputFile.FullName, $file, $false)
if ((Get-FileHash -LiteralPath $file).Hash -ne $Sha256) { throw 'CLI changed before signing' }
& $tool sign /sha1 $pin /fd SHA256 /tr 'http://timestamp.digicert.com' /td SHA256 $file
if ($LASTEXITCODE) { throw 'CLI signing failed. Discard this output.' }
$signature = Get-AuthenticodeSignature -LiteralPath $file
if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Thumbprint -ne $pin -or
    !$signature.TimeStamperCertificate) { throw 'CLI publisher or timestamp mismatch. Discard this output.' }
Get-FileHash -LiteralPath $file -Algorithm SHA256
