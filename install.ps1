$ErrorActionPreference = 'Stop'

if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) {
    throw 'Run install.ps1 on Windows, or use install.sh on Linux.'
}

$platform = $env:PROCESSOR_ARCHITEW6432
if (-not $platform) {
    $platform = $env:PROCESSOR_ARCHITECTURE
}
$arch = switch ($platform) {
    'AMD64' { 'amd64' }
    'ARM64' { 'arm64' }
    default { throw 'Unsupported architecture: expected x86-64 or ARM64.' }
}

function Publish-Executable($Source, $Destination) {
    if ([IO.File]::Exists($Destination)) {
        [IO.File]::Replace($Source, $Destination, "$Source.previous")
    } else {
        [IO.File]::Move($Source, $Destination)
    }
}

# Windows PowerShell 5.1 can default to TLS versions GitHub no longer accepts.
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
$release = Invoke-RestMethod -Uri 'https://api.github.com/repos/chicuong2412/lazymcli/releases/latest'
$tag = $release.tag_name
if ($tag -cnotmatch '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$') {
    throw 'Could not resolve the latest release version.'
}

$bin = Join-Path $env:LOCALAPPDATA 'lazymcli\bin'
$stage = Join-Path $bin ('.install-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $stage -Force | Out-Null
try {
    $archive = "lazymcli_${tag}_windows_${arch}.zip"
    $download = "https://github.com/chicuong2412/lazymcli/releases/download/$tag"
    $archivePath = Join-Path $stage $archive
    $sumsPath = Join-Path $stage 'SHA256SUMS'
    Invoke-WebRequest -UseBasicParsing -Uri "$download/$archive" -OutFile $archivePath
    Invoke-WebRequest -UseBasicParsing -Uri "$download/SHA256SUMS" -OutFile $sumsPath
    $checksum = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ((Get-Content -LiteralPath $sumsPath) -cnotcontains "$checksum  ./$archive") {
        throw 'Release archive checksum did not match.'
    }
    Expand-Archive -LiteralPath $archivePath -DestinationPath $stage
    $lazymcli = Join-Path $stage 'lazymcli.exe'
    if (-not [IO.File]::Exists($lazymcli)) {
        throw 'Release archive is missing lazymcli.exe.'
    }

    $client = Join-Path $bin 'mcli.exe'
    if (-not [IO.File]::Exists($client) -and -not (Get-Command mcli.exe -CommandType Application -ErrorAction SilentlyContinue)) {
        if ($arch -eq 'arm64' -and [Environment]::OSVersion.Version.Build -lt 22000) {
            throw 'MinIO Client requires x64 emulation on ARM64. Use Windows 11 or install a native mcli.exe on PATH.'
        }
        # MinIO provides an x64 Windows binary, which Windows 11 ARM64 can run.
        $mcRelease = 'RELEASE.2025-08-13T08-35-41Z'
        $mcPath = Join-Path $stage 'mcli.exe'
        Invoke-WebRequest -UseBasicParsing -Uri "https://github.com/minio/mc/releases/download/$mcRelease/mc.windows-amd64.$mcRelease.exe" -OutFile $mcPath
        $mcHash = (Get-FileHash -LiteralPath $mcPath -Algorithm SHA256).Hash
        if ($mcHash -ne 'c8db13ebeda31497f354c0e950809db0ae9b2a2a69b8afee68c128c37300c157') {
            throw 'MinIO Client checksum did not match.'
        }
        Publish-Executable $mcPath $client
        Write-Output "Installed mcli to $bin"
    }
    Publish-Executable $lazymcli (Join-Path $bin 'lazymcli.exe')
    Write-Output "Installed lazymcli $tag to $bin"

    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    if (($userPath -split ';') -notcontains $bin) {
        [Environment]::SetEnvironmentVariable('Path', ("$bin;$userPath").TrimEnd(';'), 'User')
        Write-Output 'Added to your user PATH. Open a new terminal to use the new PATH in other shells.'
    }
    if (($env:Path -split ';') -notcontains $bin) {
        $env:Path = "$bin;$env:Path"
    }
} finally {
    Remove-Item -LiteralPath $stage -Recurse -Force
}
