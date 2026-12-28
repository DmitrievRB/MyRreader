<#
.SYNOPSIS
  Сбор метрик размеров артефактов, разбивки APK, frontend/dist и файлов-монолитов для docs/METRICS.md.
  Не пересобирает проект — анализирует уже существующие файлы.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File scripts\measure.ps1
#>

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Add-Type -AssemblyName System.IO.Compression.FileSystem

function Format-Size {
    param([string]$Label, [long]$Bytes)
    $mb = [math]::Round($Bytes / 1MB, 2)
    $kb = [math]::Round($Bytes / 1KB, 1)
    Write-Host ("{0,-48} {1,8:N2} MB  ({2,10:N1} KB | {3,11:N0} B)" -f $Label, $mb, $kb, $Bytes)
}

Write-Host "=== MyRreader Metrics ($(Get-Date -Format 'yyyy-MM-dd HH:mm')) ===" -ForegroundColor Cyan

Write-Host "`n--- Artifacts ---" -ForegroundColor Yellow
$artifacts = @(
    @{ Label = 'build/bin/MyRreader.exe'; Path = Join-Path $root 'build\bin\MyRreader.exe' },
    @{ Label = 'build/release/MyRreader-portable-windows-amd64.zip'; Path = Join-Path $root 'build\release\MyRreader-portable-windows-amd64.zip' },
    @{ Label = 'build/release/MyRreader-android-v1.0.0.apk'; Path = Join-Path $root 'build\release\MyRreader-android-v1.0.0.apk' }
)
foreach ($item in $artifacts) {
    if (Test-Path $item.Path) {
        Format-Size $item.Label (Get-Item $item.Path).Length
    } else {
        Write-Host ("{0,-48} MISSING" -f $item.Label) -ForegroundColor DarkGray
    }
}

$apkPath = Join-Path $root 'build\release\MyRreader-android-v1.0.0.apk'
if (Test-Path $apkPath) {
    Write-Host "`n--- APK Breakdown (uncompressed / compressed) ---" -ForegroundColor Yellow
    $zip = [System.IO.Compression.ZipFile]::OpenRead($apkPath)
    try {
        $groups = [ordered]@{
            'classes*.dex' = @{ Raw = 0L; Comp = 0L }
            'assets/reader/reader-engine.js' = @{ Raw = 0L; Comp = 0L }
            'assets/reader/* (other)' = @{ Raw = 0L; Comp = 0L }
            'lib/*' = @{ Raw = 0L; Comp = 0L }
            'res/*' = @{ Raw = 0L; Comp = 0L }
            'other' = @{ Raw = 0L; Comp = 0L }
        }
        foreach ($entry in $zip.Entries) {
            $name = $entry.FullName
            if ($name -match '^classes.*\.dex$') {
                $key = 'classes*.dex'
            } elseif ($name -eq 'assets/reader/reader-engine.js') {
                $key = 'assets/reader/reader-engine.js'
            } elseif ($name.StartsWith('assets/reader/')) {
                $key = 'assets/reader/* (other)'
            } elseif ($name.StartsWith('lib/')) {
                $key = 'lib/*'
            } elseif ($name.StartsWith('res/')) {
                $key = 'res/*'
            } else {
                $key = 'other'
            }
            $groups[$key].Raw += $entry.Length
            $groups[$key].Comp += $entry.CompressedLength
        }
        foreach ($k in $groups.Keys) {
            $rMB = [math]::Round($groups[$k].Raw / 1MB, 2)
            $cMB = [math]::Round($groups[$k].Comp / 1MB, 2)
            Write-Host ("{0,-34} raw: {1,6:N2} MB | compressed: {2,6:N2} MB" -f $k, $rMB, $cMB)
        }
    } finally {
        $zip.Dispose()
    }
}

$distDir = Join-Path $root 'frontend\dist'
if (Test-Path $distDir) {
    Write-Host "`n--- frontend/dist ---" -ForegroundColor Yellow
    $files = Get-ChildItem -Path $distDir -Recurse -File
    $total = ($files | Measure-Object -Property Length -Sum).Sum
    Format-Size 'frontend/dist (total)' $total

    $extGroups = [ordered]@{
        '.ttf / .woff2' = @('.ttf', '.woff2')
        '.webp / .png'  = @('.webp', '.png')
        '.js'           = @('.js')
        '.css'          = @('.css')
    }
    foreach ($label in $extGroups.Keys) {
        $exts = $extGroups[$label]
        $sum = ($files | Where-Object { $exts -contains $_.Extension.ToLowerInvariant() } | Measure-Object -Property Length -Sum).Sum
        if ($null -eq $sum) { $sum = 0L }
        Format-Size "  $label" $sum
    }
    $known = @('.ttf', '.woff2', '.webp', '.png', '.js', '.css')
    $otherSum = ($files | Where-Object { $known -notcontains $_.Extension.ToLowerInvariant() } | Measure-Object -Property Length -Sum).Sum
    if ($null -eq $otherSum) { $otherSum = 0L }
    Format-Size '  other' $otherSum
} else {
    Write-Host "`n--- frontend/dist --- MISSING" -ForegroundColor DarkGray
}

Write-Host "`n--- Monolith Files (KB) ---" -ForegroundColor Yellow
$monoliths = @(
    'android\app\src\main\java\com\myreader\app\sync\DriveSyncSheet.kt',
    'frontend\src\components\libraryView.js',
    'android\app\src\main\java\com\myreader\app\reader\ReaderPanels.kt',
    'frontend\src\components\syncModal.js'
)
foreach ($rel in $monoliths) {
    $p = Join-Path $root $rel
    if (Test-Path $p) {
        $kb = [math]::Round((Get-Item $p).Length / 1KB, 1)
        Write-Host ("{0,-68} {1,7:N1} KB" -f $rel, $kb)
    } else {
        Write-Host ("{0,-68} MISSING" -f $rel) -ForegroundColor DarkGray
    }
}
