param(
    [switch]$GenerateLocalKeystore,
    [switch]$SkipTests,
    [switch]$Offline
)

$ErrorActionPreference = "Stop"

$RepoRoot = Split-Path -Parent $PSScriptRoot
$AndroidDir = Join-Path $RepoRoot "android"
$ReleaseOutDir = Join-Path $RepoRoot "build\release"
$JdkHome = if ($env:JAVA_HOME) { $env:JAVA_HOME } else { Join-Path $env:USERPROFILE "AndroidTools\jdk-17" }
$NodeDir = "C:\Program Files\nodejs"

if (Test-Path $JdkHome) {
    $env:JAVA_HOME = $JdkHome
    $env:PATH = "$JdkHome\bin;$NodeDir;$env:PATH"
} else {
    $env:PATH = "$NodeDir;$env:PATH"
}

$KeystorePropsPath = Join-Path $AndroidDir "keystore.properties"
$LocalKeystoreDir = Join-Path $AndroidDir "keystore"
$LocalKeystorePath = Join-Path $LocalKeystoreDir "myreader-release.jks"

if ($GenerateLocalKeystore -and -not (Test-Path $KeystorePropsPath)) {
    if (-not (Test-Path $LocalKeystoreDir)) {
        New-Item -ItemType Directory -Path $LocalKeystoreDir -Force | Out-Null
    }
    $alias = "myreader"
    $storePass = if ($env:MYRREADER_KEYSTORE_PASSWORD) {
        $env:MYRREADER_KEYSTORE_PASSWORD
    } else {
        $chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789!@#%^&*_-"
        $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
        try {
            $bytes = New-Object byte[] 24
            $rng.GetBytes($bytes)
            -join ($bytes | ForEach-Object { $chars[$_ % $chars.Length] })
        } finally {
            $rng.Dispose()
        }
    }
    $keyPass = $storePass

    if (-not (Test-Path $LocalKeystorePath)) {
        Write-Host "Generating local PKCS12 release keystore at $LocalKeystorePath..."
        & keytool -genkeypair `
            -v `
            -keystore $LocalKeystorePath `
            -storetype PKCS12 `
            -alias $alias `
            -keyalg RSA `
            -keysize 2048 `
            -validity 10000 `
            -storepass $storePass `
            -keypass $keyPass `
            -dname "CN=MyRreader, OU=Mobile, O=MyRreader, L=Local, ST=Local, C=RU"
        if ($LASTEXITCODE -ne 0) {
            throw "keytool failed with exit code $LASTEXITCODE"
        }
    }

    $propsContent = @(
        "storeFile=keystore/myreader-release.jks"
        "storePassword=$storePass"
        "keyAlias=$alias"
        "keyPassword=$keyPass"
    ) -join "`n"
    Set-Content -Path $KeystorePropsPath -Value $propsContent -Encoding ASCII
    Write-Host "Created $KeystorePropsPath"
}

Push-Location $AndroidDir
try {
    $gradleArgs = @()
    if (-not $SkipTests) {
        $gradleArgs += "testDebugUnitTest"
    }
    $gradleArgs += "assembleRelease"
    $gradleArgs += "--no-daemon"
    $gradleArgs += "--max-workers=1"
    if ($Offline) {
        $gradleArgs += "--offline"
    }

    Write-Host "Running Gradle: .\gradlew.bat $($gradleArgs -join ' ')"
    & .\gradlew.bat @gradleArgs
    if ($LASTEXITCODE -ne 0) {
        throw "Gradle build failed with exit code $LASTEXITCODE"
    }
} finally {
    Pop-Location
}

$ApkSource = Join-Path $AndroidDir "app\build\outputs\apk\release\app-release.apk"
if (-not (Test-Path $ApkSource)) {
    throw "Release APK not found at $ApkSource"
}

if (-not (Test-Path $ReleaseOutDir)) {
    New-Item -ItemType Directory -Path $ReleaseOutDir -Force | Out-Null
}

$ApkDest = Join-Path $ReleaseOutDir "MyRreader-android-v1.0.0.apk"
Copy-Item -Path $ApkSource -Destination $ApkDest -Force
Write-Host "Copied release APK to $ApkDest"

$ApkSigner = Get-ChildItem (Join-Path $env:LOCALAPPDATA "Android\Sdk\build-tools") -Recurse -Filter "apksigner.bat" -ErrorAction SilentlyContinue | Select-Object -Last 1 -ExpandProperty FullName
if ($ApkSigner) {
    Write-Host "Verifying APK signature with apksigner..."
    & $ApkSigner verify --verbose $ApkDest
    if ($LASTEXITCODE -ne 0) {
        throw "apksigner verification failed with exit code $LASTEXITCODE"
    }
} else {
    Write-Host "apksigner not found; checking JAR entries with jarsigner..."
    & jarsigner -verify -verbose -certs $ApkDest | Select-Object -Last 10
    if ($LASTEXITCODE -ne 0) {
        throw "jarsigner verification failed with exit code $LASTEXITCODE"
    }
}

Write-Host "Android release packaging completed successfully."
