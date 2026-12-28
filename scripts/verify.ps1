<#
.SYNOPSIS
  Единая проверка проекта «Источник» (MyRreader): Go vet + Go tests + JS tests + сборка фронтенда + Android unit tests.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File scripts\verify.ps1
  powershell -ExecutionPolicy Bypass -File scripts\verify.ps1 -SkipAndroid

.NOTES
  Если Gradle падает в песочнице агента с "Access is denied" (exit code 5) — запускать вне песочницы.
#>
param(
    [switch]$SkipAndroid,
    [switch]$SkipFrontendBuild
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$env:PATH = "C:\Program Files\Go\bin;$(Join-Path $env:USERPROFILE 'go\bin');C:\Program Files\nodejs;$env:PATH"

$results = [System.Collections.Generic.List[object]]::new()

function Invoke-Step {
    param([string]$Name, [string]$Dir, [scriptblock]$Action)
    Write-Host "`n==> $Name" -ForegroundColor Cyan
    $sw = [System.Diagnostics.Stopwatch]::StartNew()
    Push-Location $Dir
    try {
        $global:LASTEXITCODE = 0
        & $Action
        $ok = ($LASTEXITCODE -eq 0)
    } catch {
        Write-Host $_ -ForegroundColor Red
        $ok = $false
    } finally {
        Pop-Location
    }
    $sw.Stop()
    $results.Add([pscustomobject]@{ Step = $Name; Result = $(if ($ok) { 'PASS' } else { 'FAIL' }); Seconds = [math]::Round($sw.Elapsed.TotalSeconds, 1) })
}

Invoke-Step 'go vet'   $root { go vet . ./internal/... }
if (Get-Command staticcheck -ErrorAction SilentlyContinue) {
    Invoke-Step 'staticcheck' $root { staticcheck -checks 'inherit,-ST1005' . ./internal/... }
}
Invoke-Step 'go test'  $root { go test -count=1 . ./internal/... }
Invoke-Step 'node --test (frontend)' (Join-Path $root 'frontend') { node --test }
if (-not $SkipFrontendBuild) {
    Invoke-Step 'npm run build (frontend)' (Join-Path $root 'frontend') { npm run build }
}
if (-not $SkipAndroid) {
    if (-not $env:JAVA_HOME) {
        $env:JAVA_HOME = Join-Path $env:USERPROFILE 'AndroidTools\jdk-17'
    }
    $env:PATH = "$env:JAVA_HOME\bin;$env:PATH"
    Invoke-Step 'gradlew :app:testDebugUnitTest' (Join-Path $root 'android') { .\gradlew.bat :app:testDebugUnitTest --no-daemon --max-workers=1 --console=plain }
}

Write-Host "`n==== Итог ====" -ForegroundColor Cyan
$results | Format-Table -AutoSize | Out-String | Write-Host
if ($results.Result -contains 'FAIL') {
    Write-Host 'VERIFY: FAIL' -ForegroundColor Red
    exit 1
}
Write-Host 'VERIFY: PASS' -ForegroundColor Green
exit 0
