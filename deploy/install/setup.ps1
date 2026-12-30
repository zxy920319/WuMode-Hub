# Tested with PowerShell 7 x64 on Windows.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateSet('Local','Existing','Desktop')][string]$Mode,
    [switch]$Cli, [switch]$Deck, [switch]$Notifications,
    [string]$Origin, [string]$Fingerprint, [string]$Kit, [string]$Sha256,
    [string]$Instance = (Join-Path $env:LOCALAPPDATA 'WuMode\LocalHub'),
    [securestring]$OwnerPassword, [switch]$CheckOnly
)
$ErrorActionPreference = 'Stop'
$preview = '{"cli":{"tag":"cli-2026.12.30-6","files":[{"name":"wumode.exe","url":"https://github.com/zxy920319/WuMode-Cli/releases/download/cli-2026.12.30-6/wumode.exe","sha256":"7f6416a68d90556337c4b2679bda7873df0c8936e799790be9726352437ad222","size":14888024,"scan":{"file":"wumode.exe","tag":"cli-2026.12.30-6","sha256":"7f6416a68d90556337c4b2679bda7873df0c8936e799790be9726352437ad222","engine":"Microsoft Defender Antivirus","version":"1.1.26110.12","utc":"2026-12-30T23:35:57Z","result":"no-detection","reportHash":"60294715d12ab94f95a000ef0eb436a19a70a75a9d6cef2dafd29ac26d283f1d"},"platform":"windows","arch":"x64"}]},"deck":{"tag":"v0.1.78","files":[{"name":"WuMode-0.1.78-x64.msi","url":"https://github.com/zxy920319/WuMode-Deck/releases/download/v0.1.78/WuMode-0.1.78-x64.msi","sha256":"55c2c555ec9da5c6d384a1e77daf571f715da21489f3f34dc3464e7bdc7c9f76","size":21368832,"scan":{"file":"WuMode-0.1.78-x64.msi","tag":"v0.1.78","sha256":"55c2c555ec9da5c6d384a1e77daf571f715da21489f3f34dc3464e7bdc7c9f76","engine":"Microsoft Defender Antivirus","version":"1.1.26110.12","utc":"2026-12-30T23:35:58Z","result":"no-detection","reportHash":"77b1b1be552d072b1828d8ca862a4353a51c456eb1bbfdc48930bcb5169b24b0"},"platform":"windows","arch":"x64"}]}}' | ConvertFrom-Json

function Assert-WuModeSignature([string]$Path, [string]$Release, [string]$Digest) {
    if ($Release -and (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash -ne $Digest) {
        throw "SHA-256 mismatch for $Release."
    }
    $signer = '7659F19EFED17A64E7D5FF38842D7B8823412D34'
    $signature = Get-AuthenticodeSignature -LiteralPath $Path
    if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Thumbprint -ne $signer) {
        throw "Untrusted preview signature. Expected publisher thumbprint $signer. Verify with the publisher. No trust store was changed."
    }
}

function Get-WuModeAsset([string]$Release, [string]$File, [string]$Digest) {
    $folder = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString())
    $null = New-Item -ItemType Directory -Path $folder
    $path = Join-Path $folder $File
    Invoke-WebRequest -UseBasicParsing -Uri "https://github.com/zxy920319/WuMode-$Release/$File" -OutFile $path -TimeoutSec 180
    Assert-WuModeSignature $path $Release $Digest
    return $path
}

function Install-WuModeCli {
    $installed = Get-Command wumode.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    $path = Join-Path $env:USERPROFILE '.local\bin\wumode.exe'
    if ($installed) { $path = $installed.Source }
    if (Test-Path -LiteralPath $path) {
        Assert-WuModeSignature $path
        Write-Output "Reusing signed CLI at $path"
    } elseif ($CheckOnly) { Write-Output 'CLI missing. Would verify and install the pinned preview.'; return }
    else {
        $asset = $preview.cli.files[0]
        $download = Get-WuModeAsset "Cli/releases/download/$($preview.cli.tag)" $asset.name $asset.sha256
        $null = New-Item -ItemType Directory -Path (Split-Path $path) -Force
        [IO.File]::Copy($download,$path,$false)
        Write-Output "CLI installed at $path. Use this full path if the directory is not on PATH."
    }
    $skills = & $path skill list
    if ($LASTEXITCODE -or !($skills -match '^wumode/SKILL.md ')) { throw 'Incompatible CLI. Keep the existing installation and verify the supported version.' }
    Write-Output 'Review skill list before skill sync. Keep protected files. Check projects --access before pairing. Verify device, scope and status with the owner.'
}

function Install-WuModeDeck {
    $runtime = 'Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}'
    $found = foreach ($key in 'HKLM:\SOFTWARE\WOW6432Node','HKCU:\Software','HKLM:\SOFTWARE') {
        Get-ItemPropertyValue "$key\$runtime" -Name pv -ErrorAction SilentlyContinue
    }
    if (!($found -match '^[1-9]')) { throw 'Install Microsoft Edge WebView2 Evergreen Runtime x64 and retry.' }
    $installer = New-Object -ComObject WindowsInstaller.Installer
    $products = @($installer.RelatedProducts('{C0A1322D-4F85-48F9-8939-37AB03B32920}'))
    if ($products.Count) {
        foreach ($product in $products) {
            $version = [version]$installer.ProductInfo($product,'VersionString')
            if ($version -lt [version]($preview.deck.tag.Substring(1))) { throw 'Older Deck found. Review the upgrade and back up your profile before proceeding.' }
            Write-Output "Reusing installed Deck $version. Verify application launch."
        }
        return
    }
    if ($CheckOnly) { Write-Output 'Deck missing. Would verify and open the pinned MSI wizard.'; return }
    $asset = $preview.deck.files[0]
    $msi = Get-WuModeAsset "Deck/releases/download/$($preview.deck.tag)" $asset.name $asset.sha256
    $process = Start-Process -FilePath "$env:SystemRoot\System32\msiexec.exe" -ArgumentList ('/i "' + $msi + '"') -Wait -PassThru
    if ($process.ExitCode -ne 0) { throw "Deck installer exited with $($process.ExitCode). Check installation or restart requirements." }
    Write-Output 'Open Deck from Start and verify the chosen workspace or standalone mode.'
}

function Test-WuModeOrigin {
    if ($Origin -notmatch '^https://[a-z0-9.-]+(:[0-9]+)?/?$' -or $Fingerprint -notmatch '^[0-9a-f]{64}$') {
        throw 'Supply a private HTTPS origin without a path and the server certificate SHA-256 from the owner.'
    }
    $uri = [uri]$Origin
    if ($uri.IsLoopback -or !$uri.Host -or $uri.Port -lt 1) { throw 'Use the private server address, never loopback.' }
    $private = @([Net.Dns]::GetHostAddresses($uri.Host) | Where-Object {
        $_.AddressFamily -eq 'InterNetwork' -and $_.ToString() -match '^(10\.|192\.168\.|172\.(1[6-9]|2[0-9]|3[01])\.|100\.(6[4-9]|[7-9][0-9]|1[01][0-9]|12[0-7])\.)'
    })
    if (!$private.Count) { throw 'Check private LAN or Tailscale IPv4 DNS and connectivity.' }
    # Connect to the checked IP, authenticate the original host, never follow redirects.
    foreach ($probe in @('GET /api/v1/health/ready','POST /remote/v1/status')) {
        $tcp = [Net.Sockets.TcpClient]::new()
        try {
            if (!$tcp.ConnectAsync($private[0], $uri.Port).Wait(8000)) { throw 'Hub connection timed out.' }
            $tcp.ReceiveTimeout = 8000
            $tcp.SendTimeout = 8000
            $tls = [Net.Security.SslStream]::new($tcp.GetStream(), $false)
            $tls.AuthenticateAsClient($uri.Host)
            $hash = [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($tls.RemoteCertificate.GetRawCertData())).Replace('-','')
            if ($hash -ne $Fingerprint) { throw 'Hub certificate mismatch. Verify the server handoff before connecting.' }
            $lines = @("$probe HTTP/1.1","Host: $($uri.Authority)","Origin: $($uri.GetLeftPart('Authority'))",
                'Connection: close','Content-Type: application/json','Content-Length: 0','WuMode-Version: 1','','')
            $request = [Text.Encoding]::ASCII.GetBytes(($lines -join [Environment]::NewLine))
            $tls.Write($request,0,$request.Length)
            $reader = [IO.StreamReader]::new($tls)
            $status = $reader.ReadLine()
            $protocol = $false
            for ($n = 0; $n -lt 64; $n++) {
                $line = $reader.ReadLine()
                if (!$line) { break }
                if ($line -match '^WuMode-Version:\s*1\s*$') { $protocol = $true }
            }
            if ($probe.StartsWith('GET') -and $status -notmatch '^HTTP/1\.[01] 200 ') { throw 'Hub readiness check failed.' }
            if ($probe.StartsWith('POST') -and ($status -notmatch '^HTTP/1\.[01] 401 ' -or !$protocol)) {
                throw 'Expected Hub protocol 1 and rejection of anonymous Agent access.'
            }
        } finally { $tcp.Dispose() }
    }
    Write-Output "Verified private Hub HTTPS and protocol 1. Open $($uri.GetLeftPart('Authority'))/owner/ and verify the workspace."
}

function Expand-WuModeKit {
    if ($Sha256 -notmatch '^[a-f0-9]{64}$' -or !$Kit) { throw 'Obtain the official Windows-compatible ZIP and independent SHA-256.' }
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $stream = [IO.File]::OpenRead((Get-Item -LiteralPath $Kit).FullName)
    try {
        if ((Get-FileHash -InputStream $stream -Algorithm SHA256).Hash -ne $Sha256) { throw 'Kit SHA-256 mismatch.' }
        $stream.Position = 0
        $zip = [IO.Compression.ZipArchive]::new($stream)
        $dir = "$Instance.kit-$Sha256"
        if (!(Test-Path -LiteralPath $dir)) { $null = New-Item -ItemType Directory -Path $dir }
        $seen = @{}
        foreach ($entry in $zip.Entries) {
            $name = $entry.FullName
            if ($name -notmatch '^[a-z0-9][a-z0-9_.-]*$' -or $seen.ContainsKey($name)) { throw 'Unexpected ZIP layout.' }
            $seen[$name] = $true
            $path = Join-Path $dir $name
            if (!(Test-Path -LiteralPath $path)) { [IO.Compression.ZipFileExtensions]::ExtractToFile($entry,$path) }
            $content = $entry.Open()
            try { $expected = (Get-FileHash -InputStream $content -Algorithm SHA256).Hash }
            finally { $content.Dispose() }
            if ((Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash -ne $expected) {
                throw 'Extraction differs from the verified ZIP. Preserve the instance and re-extract the original package.'
            }
        }
        foreach ($required in 'wumode-setup.exe','manifest.json','memory.yaml','compose.yaml','images.tar') {
            if (!$seen.ContainsKey($required)) { throw "Missing $required in kit." }
        }
    } finally { if ($zip) { $zip.Dispose() }; $stream.Dispose() }
    return $dir
}

function Invoke-WuModeLocal {
    $Instance = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Instance).TrimEnd('\')
    $dir = Expand-WuModeKit
    $manifest = Get-Content -Raw -LiteralPath (Join-Path $dir 'manifest.json') | ConvertFrom-Json
    if ($Notifications -and !$manifest.Messaging) { throw 'This kit lacks Messenger and MQTT. Obtain the matching notification kit.' }
    $exe = Join-Path $dir 'wumode-setup.exe'
    & $exe --verify
    if ($LASTEXITCODE) { throw 'Kit verification failed.' }
    if ($env:DOCKER_HOST -or $env:DOCKER_DEFAULT_PLATFORM -or !(Get-Command docker.exe -ErrorAction SilentlyContinue)) {
        throw 'Start Docker Desktop with Linux containers. Use the local context without DOCKER_HOST or DOCKER_DEFAULT_PLATFORM.'
    }
    $endpoint = docker.exe context inspect --format '{{.Endpoints.docker.Host}}'
    if ($LASTEXITCODE -or $endpoint -notlike 'npipe://*') { throw 'Select the local Docker Desktop context.' }
    $engine = docker.exe version --format '{{.Server.Os}}/{{.Server.Arch}}'
    if ($LASTEXITCODE -or $engine -ne "linux/$($manifest.Arch)") { throw 'Start Docker Desktop and choose the matching Linux kit.' }
    $compose = docker.exe compose version --short
    if ($LASTEXITCODE -or $compose -notmatch '^v?([0-9]+)\.' -or [int]$Matches[1] -lt 2) { throw 'Install Docker Compose v2 or newer.' }
    $record = Join-Path $Instance 'instance.json'
    $pending = Join-Path $Instance 'initializing.json'
    $running = $false
    if ((Test-Path -LiteralPath $record) -or (Test-Path -LiteralPath $pending)) {
        $source = if (Test-Path -LiteralPath $record) { $record } else { $pending }
        $state = Get-Content -LiteralPath $source -Raw | ConvertFrom-Json
        $ws = [guid]($state.Storage ?? $state.Workspace)
        if ([bool]$state.Messaging -ne [bool]$Notifications) { throw 'Keep the original notification selection when retrying.' }
        $roles = @('Core','Postgres')
        if ($Notifications) { $roles += 'Messenger','Broker' }
        $configs = $true
        $manifests = $null -ne $manifest.ImageManifests
        foreach ($role in $roles) {
            $id = $manifest.$role
            $configs = $configs -and $id -and $state.$role -eq $id
            $manifests = $manifests -and $state.$role -and $state.$role -eq $manifest.ImageManifests.$id
        }
        if (!$configs -and !$manifests) {
            throw 'Different kit. Retry with the original ZIP and instance directory. No upgrade performed.'
        }
        $ids = docker.exe ps -q --filter "label=com.docker.compose.project=wumode-$ws-local"
        if ($LASTEXITCODE) { throw 'Cannot inspect local services.' }
        $running = [bool]$ids
    } else {
        $volumes = docker.exe volume ls -q --filter 'label=wumode.install'
        if ($LASTEXITCODE -or $volumes) { throw 'Check existing Hub volumes and select the original -Instance directory before creating a new Hub.' }
        if ((Test-Path -LiteralPath $Instance) -and (Get-ChildItem -LiteralPath $Instance -Force)) { throw 'Select an empty instance directory.' }
    }
    if ($CheckOnly) { Write-Output "Kit and Docker verified. Running=$running. No services started."; return }
    if (!$running) {
        if (!(Test-Path -LiteralPath $Instance)) { $null = New-Item -ItemType Directory -Path $Instance }
        $offline = if ($Notifications) { '--offline-messaging' } else { '--offline' }
        if (!(Test-Path -LiteralPath (Join-Path $Instance 'local-cert.pem'))) {
            if (!$OwnerPassword) { $OwnerPassword = Read-Host 'Initial Owner password (15+ characters)' -AsSecureString }
            $credential = [PSCredential]::new('owner',$OwnerPassword)
            $OutputEncoding = [Text.UTF8Encoding]::new($false)
            try { $credential.GetNetworkCredential().Password | & $exe $offline $Instance }
            finally { Remove-Variable credential }
        } else { & $exe $offline $Instance }
        if ($LASTEXITCODE) { throw 'Offline setup failed. Preserve the instance and follow the diagnostic above.' }
        & $exe --up $Instance
        if ($LASTEXITCODE) { throw 'Startup failed. Check the port and Docker services.' }
    }
    $result = & $exe --check-local $Instance
    if ($LASTEXITCODE) { throw 'Local checks failed. Preserve the instance and inspect its services.' }
    $info = $result | ConvertFrom-Json
    if (!$info.ready -or !$info.docker_loopback_only -or $info.revision -ne $manifest.Revision) { throw 'Unexpected Hub identity.' }
    if ([bool]$info.messaging -ne [bool]$Notifications) { throw 'Unexpected messaging state.' }
    $installedState = Get-Content -LiteralPath $record -Raw | ConvertFrom-Json
    $ws = [guid]($installedState.Storage ?? $installedState.Workspace)
    $core = docker.exe ps -q --filter "label=com.docker.compose.project=wumode-$ws-local" --filter 'label=com.docker.compose.service=core'
    if ($LASTEXITCODE -or @($core).Count -ne 1) { throw 'Expected one Core service.' }
    $memory = docker.exe exec $core /core memory-status | ConvertFrom-Json
    if ($LASTEXITCODE -or !$memory.Local.Writable -or $memory.Local.Pending -or !$memory.Local.Head -or
        $memory.Local.Head -ne $memory.Local.GitHead -or $memory.Local.Head -ne $memory.Index.Active) {
        throw 'Check /core memory-status and the original Memory and database volumes.'
    }
    Write-Output "Memory writable and indexed. Verify $($info.certificate_sha256) before opening $($info.origin)/owner/."
    if (!$info.system_trust) { Write-Warning 'System trust pending. Resolve certificate trust personally before signing in or pairing.' }
    Write-Output 'After login, verify project creation and a lesson with its source in a second authorized session.'
}

if ($env:OS -ne 'Windows_NT' -or ![Environment]::Is64BitProcess -or $env:PROCESSOR_ARCHITECTURE -ne 'AMD64') { throw 'Use Windows x64 PowerShell.' }
if ($Mode -ne 'Local' -and ($Kit -or $Sha256 -or $Notifications -or $OwnerPassword -or $PSBoundParameters.ContainsKey('Instance'))) {
    throw 'Only Local accepts service settings.'
}
if ($Mode -ne 'Existing' -and ($Origin -or $Fingerprint)) { throw 'Only Existing accepts a server address.' }
if ($Cli -and !$preview.cli) { throw 'No verified CLI preview in this bundle.' }
if ($Deck -and !$preview.deck) { throw 'No verified Deck preview in this bundle.' }
switch ($Mode) {
    Local { Invoke-WuModeLocal }
    Existing { Test-WuModeOrigin }
    Desktop { if ($Cli -or !$Deck) { throw 'Standalone Desktop requires -Deck only.' } }
}
if ($Cli) { Install-WuModeCli }
if ($Deck) { Install-WuModeDeck }
