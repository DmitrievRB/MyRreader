import org.gradle.api.tasks.Exec
import java.util.Properties

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.android)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
    alias(libs.plugins.ksp)
}

val generatedReaderAssetsRoot = layout.buildDirectory.dir("generated/readerAssets")

val syncReaderEngineAssets = tasks.register<Exec>("syncReaderEngineAssets") {
    group = "build"
    description = "Bundles the shared JS/Canvas reader engine from frontend/ into Android assets."

    val frontendDir = file("../../frontend")
    val outDir = generatedReaderAssetsRoot.map { it.dir("reader").asFile }

    workingDir = frontendDir
    inputs.dir(file("../../frontend/src/reader"))
    inputs.file(file("../../frontend/src/textAnchor.js"))
    inputs.file(file("../../frontend/src/assets/images/leather-texture.webp"))
    inputs.file(file("../../frontend/src/assets/images/parchment-paper.webp"))
    inputs.file(file("../../frontend/src/assets/images/series-flourish-left.png"))
    inputs.file(file("../../frontend/src/assets/images/series-flourish-right.png"))
    inputs.file(file("../../frontend/vite.android.config.js"))
    inputs.file(file("../../frontend/package.json"))
    outputs.dir(outDir)

    val isWindows = System.getProperty("os.name").lowercase().contains("win")
    val windowsNpm = file("C:/Program Files/nodejs/npm.cmd")
    val npmExecutable = when {
        isWindows && windowsNpm.exists() -> windowsNpm.absolutePath
        isWindows -> "npm.cmd"
        else -> "npm"
    }

    environment("ANDROID_READER_OUT_DIR", outDir.get().absolutePath)
    commandLine(npmExecutable, "run", "build:android-reader")
}

android {
    namespace = "com.myreader.app"
    compileSdk = 35

    val localProps = Properties()
    val localPropsFile = rootProject.file("local.properties")
    if (localPropsFile.exists()) {
        localPropsFile.inputStream().use { localProps.load(it) }
    }
    fun escapeBuildConfig(raw: String): String =
        raw.replace("\\", "\\\\").replace("\"", "\\\"")

    val yandexClientId = (localProps.getProperty("yandex.clientId")
        ?: System.getenv("MYRREADER_YANDEX_CLIENT_ID")
        ?: "").trim()
    val yandexClientSecret = (localProps.getProperty("yandex.clientSecret")
        ?: System.getenv("MYRREADER_YANDEX_CLIENT_SECRET")
        ?: "").trim()
    val gdrivePublicClientId = (localProps.getProperty("gdrive.publicClientId")
        ?: System.getenv("MYRREADER_GDRIVE_PUBLIC_CLIENT_ID")
        ?: "").trim()

    defaultConfig {
        applicationId = "com.myreader.app"
        minSdk = 26
        targetSdk = 35
        versionCode = 3
        versionName = "1.0.0"

        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        buildConfigField("String", "YANDEX_CLIENT_ID", "\"${escapeBuildConfig(yandexClientId)}\"")
        buildConfigField("String", "YANDEX_CLIENT_SECRET", "\"${escapeBuildConfig(yandexClientSecret)}\"")
        buildConfigField("String", "GDRIVE_PUBLIC_CLIENT_ID", "\"${escapeBuildConfig(gdrivePublicClientId)}\"")
    }

    val keystoreProps = Properties()
    val keystorePropsFile = rootProject.file("keystore.properties")
    if (keystorePropsFile.exists()) {
        keystorePropsFile.inputStream().use { keystoreProps.load(it) }
    }
    val releaseStorePath = (keystoreProps.getProperty("storeFile")
        ?: System.getenv("MYREADER_KEYSTORE_PATH")
        ?: "").trim()
    val releaseStorePassword = (keystoreProps.getProperty("storePassword")
        ?: System.getenv("MYREADER_KEYSTORE_PASSWORD")
        ?: "").trim()
    val releaseKeyAlias = (keystoreProps.getProperty("keyAlias")
        ?: System.getenv("MYREADER_KEY_ALIAS")
        ?: "").trim()
    val releaseKeyPassword = (keystoreProps.getProperty("keyPassword")
        ?: System.getenv("MYREADER_KEY_PASSWORD")
        ?: releaseStorePassword).trim()
    val releaseStoreFile = if (releaseStorePath.isNotEmpty()) rootProject.file(releaseStorePath) else null
    val hasReleaseSigning = releaseStoreFile != null &&
        releaseStoreFile.exists() &&
        releaseStorePassword.isNotEmpty() &&
        releaseKeyAlias.isNotEmpty()

    if (hasReleaseSigning) {
        signingConfigs {
            create("release") {
                storeFile = releaseStoreFile
                storePassword = releaseStorePassword
                keyAlias = releaseKeyAlias
                keyPassword = releaseKeyPassword
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro"
            )
            if (hasReleaseSigning) {
                signingConfig = signingConfigs.getByName("release")
            }
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    sourceSets {
        getByName("main") {
            assets.srcDir(generatedReaderAssetsRoot)
        }
        getByName("debug") {
            // Needed by Room MigrationTestHelper under Robolectric (excluded from release APK).
            assets.srcDir("$projectDir/schemas")
        }
    }

    testOptions {
        unitTests {
            isIncludeAndroidResources = true
        }
    }
}

ksp {
    arg("room.schemaLocation", "$projectDir/schemas")
}

tasks.named("preBuild") {
    dependsOn(syncReaderEngineAssets)
}

dependencies {
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.lifecycle.runtime.ktx)
    implementation(libs.androidx.activity.compose)
    implementation(platform(libs.androidx.compose.bom))
    implementation(libs.androidx.ui)
    implementation(libs.androidx.ui.graphics)
    implementation(libs.androidx.ui.tooling.preview)
    implementation(libs.androidx.material3)
    implementation(libs.androidx.webkit)
    implementation(libs.androidx.work.runtime.ktx)
    implementation(libs.androidx.camera.core)
    implementation(libs.androidx.camera.camera2)
    implementation(libs.androidx.camera.lifecycle)
    implementation(libs.androidx.camera.view)
    implementation(libs.zxing.core)
    implementation(libs.play.services.auth)

    implementation(libs.androidx.room.runtime)
    implementation(libs.androidx.room.ktx)
    ksp(libs.androidx.room.compiler)

    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.kotlinx.serialization.json)

    testImplementation(libs.junit)
    testImplementation(libs.robolectric)
    testImplementation(libs.androidx.test.core)
    testImplementation(libs.androidx.room.testing)
    testImplementation(libs.kotlinx.coroutines.test)
}
