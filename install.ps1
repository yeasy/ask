# Install ASK (Agent Skills Kit) on Windows.
#
#   irm https://raw.githubusercontent.com/yeasy/ask/main/install.ps1 | iex
#
# Options (environment variables):
#   ASK_VERSION      version to install, e.g. 1.12.2 (default: latest release)
#   ASK_INSTALL_DIR  target directory (default: %LOCALAPPDATA%\Programs\ask)
#
# The archive is verified against the release's checksums.txt. Files
# downloaded by PowerShell are not marked as coming from the internet, so
# SmartScreen does not block the unsigned binary. No administrator rights
# are needed: the directory is added to the user's PATH.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
# Windows PowerShell 5.1 may default to TLS 1.0/1.1, which GitHub rejects.
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

$Repo = 'yeasy/ask'

$arch = switch ($env:PROCESSOR_ARCHITECTURE) {
    'AMD64' { 'amd64' }
    'ARM64' { 'arm64' }
    default { throw "Unsupported architecture: $env:PROCESSOR_ARCHITECTURE" }
}

$version = $env:ASK_VERSION
if (-not $version) {
    # Resolve the /releases/latest redirect instead of calling the rate-limited API.
    $request = [System.Net.WebRequest]::Create("https://github.com/$Repo/releases/latest")
    $request.AllowAutoRedirect = $false
    $response = $request.GetResponse()
    $version = ($response.Headers['Location'] -split '/')[-1]
    $response.Close()
}
$version = $version.TrimStart('v')
if ($version -notmatch '^[0-9A-Za-z.+-]+$') { throw "Invalid version '$version'" }

$archive = "ask_${version}_windows_${arch}.zip"
$base = "https://github.com/$Repo/releases/download/v$version"
$tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("ask-install-" + [System.Guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null

try {
    Write-Host "Downloading ASK $version (windows/$arch)..."
    Invoke-WebRequest -UseBasicParsing -Uri "$base/$archive" -OutFile (Join-Path $tmp $archive)
    Invoke-WebRequest -UseBasicParsing -Uri "$base/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt')

    $line = Get-Content (Join-Path $tmp 'checksums.txt') | Where-Object { ($_ -split '\s+')[1] -eq $archive }
    if (-not $line) { throw "$archive is not listed in checksums.txt" }
    $expected = ($line -split '\s+')[0].ToLowerInvariant()
    $actual = (Get-FileHash -Algorithm SHA256 (Join-Path $tmp $archive)).Hash.ToLowerInvariant()
    if ($expected -ne $actual) { throw "Checksum mismatch for $archive (expected $expected, got $actual)" }

    $dir = $env:ASK_INSTALL_DIR
    if (-not $dir) { $dir = Join-Path $env:LOCALAPPDATA 'Programs\ask' }
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    Expand-Archive -Force -Path (Join-Path $tmp $archive) -DestinationPath $tmp
    Copy-Item -Force (Join-Path $tmp 'ask.exe') (Join-Path $dir 'ask.exe')

    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    if (-not (($userPath -split ';') -contains $dir)) {
        [Environment]::SetEnvironmentVariable('Path', ($userPath.TrimEnd(';') + ";$dir").TrimStart(';'), 'User')
        $env:Path = "$env:Path;$dir"
        Write-Host "Added $dir to your user PATH (open a new terminal to pick it up)."
    }

    Write-Host "Installed ask $version to $dir\ask.exe"
    Write-Host ''
    Write-Host 'Get started:  ask init'
}
finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
