$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"

$extraPaths = @(
    "C:\Program Files\Go\bin",
    (Join-Path $env:USERPROFILE "go\bin"),
    "C:\Program Files\nodejs",
    "C:\Program Files (x86)\NSIS",
    "C:\Program Files\NSIS"
)
foreach ($p in $extraPaths) {
    if ((Test-Path $p) -and -not ($env:Path -split ";" | Where-Object { $_ -eq $p })) {
        $env:Path = "$p;$env:Path"
    }
}

$rootDir = Split-Path -Parent $PSScriptRoot
Set-Location $rootDir

Write-Host "[1/4] Building frontend..."
Push-Location (Join-Path $rootDir "frontend")
try {
    npm run build
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
    Pop-Location
}

Write-Host "[2/4] Building MyRreader.exe with Wails..."
# NOTE: Never pass -clean so user data in build/bin/data/ is preserved.
$ldFlags = @("-s", "-w")
$injectedKeys = @()
if ($env:MYRREADER_YANDEX_CLIENT_ID) {
    $ldFlags += "-X MyRreader/internal/yandex.DefaultClientID=$($env:MYRREADER_YANDEX_CLIENT_ID.Trim())"
    $injectedKeys += "MYRREADER_YANDEX_CLIENT_ID"
}
if ($env:MYRREADER_YANDEX_CLIENT_SECRET) {
    $ldFlags += "-X MyRreader/internal/yandex.DefaultClientSecret=$($env:MYRREADER_YANDEX_CLIENT_SECRET.Trim())"
    $injectedKeys += "MYRREADER_YANDEX_CLIENT_SECRET"
}
if ($env:MYRREADER_GDRIVE_PUBLIC_CLIENT_ID) {
    $ldFlags += "-X MyRreader/internal/gdrive.DefaultPublicClientID=$($env:MYRREADER_GDRIVE_PUBLIC_CLIENT_ID.Trim())"
    $injectedKeys += "MYRREADER_GDRIVE_PUBLIC_CLIENT_ID"
}
if ($env:MYRREADER_GDRIVE_PUBLIC_CLIENT_SECRET) {
    $ldFlags += "-X MyRreader/internal/gdrive.DefaultPublicClientSecret=$($env:MYRREADER_GDRIVE_PUBLIC_CLIENT_SECRET.Trim())"
    $injectedKeys += "MYRREADER_GDRIVE_PUBLIC_CLIENT_SECRET"
}
if ($injectedKeys.Count -gt 0) {
    Write-Host "Injecting OAuth build-time defaults for: $($injectedKeys -join ', ')"
}
wails build -s -trimpath -ldflags "$($ldFlags -join ' ')"
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$exePath = Join-Path $rootDir "build\bin\MyRreader.exe"
if (-not (Test-Path $exePath)) {
    throw "Expected binary not found at $exePath"
}

Write-Host "[3/4] Creating portable Windows release bundle..."
$releaseRoot = Join-Path $rootDir "build\release"
$portableName = "MyRreader-portable-windows-amd64"
$portableDir = Join-Path $releaseRoot $portableName
$portableZip = Join-Path $releaseRoot "$portableName.zip"

if (Test-Path $portableDir) {
    Remove-Item -Recurse -Force $portableDir
}
if (Test-Path $portableZip) {
    Remove-Item -Force $portableZip
}

New-Item -ItemType Directory -Force -Path $portableDir | Out-Null
Copy-Item $exePath (Join-Path $portableDir "MyRreader.exe")

foreach ($sub in @("books", "covers", "fonts", "po_backups")) {
    New-Item -ItemType Directory -Force -Path (Join-Path $portableDir "data\$sub") | Out-Null
}

$readmeText = @"
MyRreader (Windows Portable)
============================

Портативная версия читалки электронных книг (.fb2.zip, .fb2, .epub) с синхронизацией Moon+ Reader через Google Drive.

Как пользоваться:
1. Запустите MyRreader.exe из любой удобной папки.
2. Все данные библиотеки (library.db, books/, covers/, fonts/, po_backups/, токены Google Drive) хранятся в папке data\ рядом с MyRreader.exe.
3. Чтобы перенести библиотеку на другой ПК или флешку, скопируйте папку целиком (MyRreader.exe + data\).
"@
Set-Content -Path (Join-Path $portableDir "README.txt") -Value $readmeText -Encoding UTF8

Add-Type -AssemblyName System.IO.Compression.FileSystem
[System.IO.Compression.ZipFile]::CreateFromDirectory(
    $portableDir,
    $portableZip,
    [System.IO.Compression.CompressionLevel]::Optimal,
    $true
)
$exeMB = [math]::Round((Get-Item $exePath).Length / 1MB, 2)
$zipMB = [math]::Round((Get-Item $portableZip).Length / 1MB, 2)
Write-Host "Portable folder: $portableDir"
Write-Host "Portable archive: $portableZip"
Write-Host "Sizes: MyRreader.exe = $exeMB MB, portable zip = $zipMB MB"

Write-Host "[4/4] Checking optional NSIS installer (makensis)..."
$makensis = Get-Command makensis -ErrorAction SilentlyContinue
if ($null -ne $makensis) {
    Write-Host "Found makensis at $($makensis.Source). Building NSIS installer..."
    wails build -s -nsis -installscope user
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    $installer = Get-ChildItem -Path (Join-Path $rootDir "build\bin") -Filter "*-installer.exe" | Select-Object -First 1
    if ($null -ne $installer) {
        Copy-Item $installer.FullName (Join-Path $releaseRoot $installer.Name) -Force
        Write-Host "NSIS installer: $(Join-Path $releaseRoot $installer.Name)"
    }
} else {
    Write-Host "Optional makensis not found on PATH - skipping NSIS installer."
    Write-Host "To build the NSIS installer later, install NSIS and run: wails build -nsis -installscope user"
}
