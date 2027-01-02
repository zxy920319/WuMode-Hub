# Read only. Never invoke an installer, an unpacked executable or a setup script.
param([Parameter(Mandatory)][string]$Root, [Parameter(Mandatory)][string]$Msi)
$ErrorActionPreference = 'Stop'

function Read-Signer($Path) {
    $signature = Get-AuthenticodeSignature -LiteralPath $Path
    @{ status = $signature.Status.ToString(); signer = $signature.SignerCertificate.Thumbprint }
}

function Read-Entry($Archive, $Name) {
    $entry = $Archive.GetEntry($Name)
    if (!$entry -or $entry.Length -gt 1MB) { throw 'Missing or oversized metadata' }
    $reader = [IO.StreamReader]::new($entry.Open())
    try { $reader.ReadToEnd() } finally { $reader.Dispose() }
}

function Read-Archive($Path, $Setup) {
    $archive = [IO.Compression.ZipFile]::OpenRead($Path)
    try {
        $names = @($archive.Entries.FullName)
        if (($names | Sort-Object -Unique).Count -ne $names.Count) { throw 'Duplicate entries' }
        $manifestName = if ($Setup) { 'deploy/install/preview.json' } else { 'manifest.json' }
        $manifest = Read-Entry $archive $manifestName | ConvertFrom-Json
        $files = if ($Setup) { $manifest.sha256 } else { $manifest.Files }
        if (!$files) { throw 'Missing file digests' }
        foreach ($item in $files.PSObject.Properties) {
            $entry = $archive.GetEntry($item.Name)
            if (!$entry -or $entry.Length -gt 4GB) { throw 'Missing or oversized file' }
            $stream = $entry.Open()
            try {
                if ((Get-FileHash -InputStream $stream).Hash -ne $item.Value) { throw 'Content mismatch' }
            } finally { $stream.Dispose() }
        }
        if ($Setup) {
            $html = Read-Entry $archive 'WuMode-Setup.html'
            $embedded = [regex]::Match($html, '(?m)^const preview = (.+);[\r]?$')
            if (!$embedded.Success) { throw 'Missing HTML catalog' }
            return @{ catalog = $manifest; page = ($embedded.Groups[1].Value | ConvertFrom-Json) }
        }
        if (!$files.'images.tar' -or $names.Count -ne @($files.PSObject.Properties).Count + 1) {
            throw 'Incomplete kit'
        }
        $manifest | Select-Object Arch,Revision,Core,Messaging,Messenger,MessengerRevision,Broker
    } finally { $archive.Dispose() }
}

function Read-Revision($Path) {
    $build = go version -m $Path
    if ($LASTEXITCODE -eq 0 -and $build -match 'vcs.modified=false') {
        return [regex]::Match(($build -join ' '), 'vcs.revision=([a-f0-9]{40})\b').Groups[1].Value
    }
}

function Read-Installed {
    $pc = @{}
    try {
        $path = (Get-Command wumode.exe -CommandType Application | Select-Object -First 1).Source
        $pc.cli = Read-Revision $path
        $pc.cliSignature = Read-Signer $path
    } catch { $pc.cli = $null }
    $paths = @(Get-Process -Name WuMode -ErrorAction SilentlyContinue |
        Select-Object -ExpandProperty Path -Unique | Where-Object { $_ })
    $apps = @($paths | Where-Object { Test-Path -LiteralPath (Join-Path (Split-Path $_) 'components.json') })
    if ($apps.Count -eq 1) {
        $app = $apps[0]
        $dir = Split-Path $app
        $inventory = Get-Content -Raw -LiteralPath (Join-Path $dir 'components.json') | ConvertFrom-Json
        $item = @($inventory.components | Where-Object path -eq 'WuMode.exe')
        $pc.deckSignature = Read-Signer $app
        $pc.deckVersion = (Get-Item -LiteralPath $app).VersionInfo.ProductVersion
        if ($item.Count -eq 1 -and $item[0].sha256 -eq (Get-FileHash -LiteralPath $app).Hash -and
            $item[0].version -eq $pc.deckVersion -and $inventory.source_commit -eq $item[0].source_commit) {
            $pc.deck = $inventory.source_commit
        }
        $client = Join-Path $dir 'cli/wumode.exe'
        if ($client -in $paths -and $inventory.desktop_rpc_sha256 -eq (Get-FileHash -LiteralPath $client).Hash) {
            $pc.deckCli = Read-Revision $client
            $pc.deckCliSignature = Read-Signer $client
        }
    }
    return $pc
}

$result = @{ kits = @{} }
try { $result.pc = Read-Installed } catch { $result.pc = $null }
$exe = Join-Path $Root 'Cli/wumode.exe'
try { $result.cli = Read-Signer $exe } catch { $result.cli = $null }
try {
    if ($Msi -notmatch '^WuMode-\d+\.\d+\.\d+-x64\.msi$') { throw 'Invalid MSI name' }
    $package = Join-Path $Root "Deck/$Msi"
    $result.deck = Read-Signer $package
    $installer = New-Object -ComObject WindowsInstaller.Installer
    $db = $installer.OpenDatabase($package, 0)
    $view = $db.OpenView("SELECT Value FROM Property WHERE Property='ProductVersion'")
    $null = $view.Execute()
    $result.version = $view.Fetch().StringData(1)
} catch { $result.version = $null }
try { $result.setup = Read-Archive (Join-Path $Root 'Hub/WuMode-Setup.zip') $true }
catch { $result.setup = $null }
foreach ($file in Get-ChildItem -LiteralPath (Join-Path $Root 'Hub') -File -Filter 'wumode-*-linux-*.zip' -ErrorAction SilentlyContinue) {
    try { $result.kits[$file.Name] = Read-Archive $file.FullName $false }
    catch { $result.kits[$file.Name] = $null }
}
$result | ConvertTo-Json -Depth 16 -Compress
