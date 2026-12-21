plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

android {
    namespace = "app.nogame"
    // The AndroidX libraries ask for Android 17's APIs (37.2) to compile
    // against; the target (the app's behaviour at run time) stays 35.
    compileSdk {
        version = release(37) { minorApiLevel = 2 }
    }

    defaultConfig {
        minSdk = 29 // Android 10
        targetSdk = 35 // Android 15 (17's local network permission: later)
        // A test build from CI is numbered by its run (NOGAME_BUILD), so each
        // is newer than the last to Android and to an updater (Obtainium):
        // 0.1.0-test.57, code 57. A build made here is 0.1.0, code 1.
        val build = System.getenv("NOGAME_BUILD")?.toIntOrNull()
        versionCode = build ?: 1
        versionName = if (build != null) "0.1.0-test.$build" else "0.1.0"
    }

    // Two apps from this code (docs/android/DESIGN.md, Two apps): No-Game's
    // phone app and Voxel Study's. They differ only in how they look:
    // src/nogame and src/voxel hold each one's look, Home and timer screen,
    // name and icon; everything else is src/main. Both can be installed.
    flavorDimensions += "app"
    productFlavors {
        create("nogame") {
            dimension = "app"
            applicationId = "app.nogame"
        }
        create("voxel") {
            dimension = "app"
            applicationId = "app.voxelstudy"
        }
    }

    signingConfigs {
        // Test builds are all signed with this key (committed, its
        // passwords Android's usual debug ones), so each installs over the
        // last. A release gets a key of its own, kept out of the repository.
        getByName("debug") {
            storeFile = file("debug.keystore")
            storePassword = "android"
            keyAlias = "androiddebugkey"
            keyPassword = "android"
        }
    }

    buildTypes {
        debug {
            signingConfig = signingConfigs.getByName("debug")
        }
        // The test builds CI publishes: shrunk by R8 (a smaller APK, and
        // Compose quicker to start than in a debug build), signed with the
        // same test key as before, so each still installs over the last.
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            signingConfig = signingConfigs.getByName("debug")
        }
    }

    // One APK per processor: a phone's (arm64) without the emulator's
    // (x86_64) copy of the Go core, and the other way round.
    splits {
        abi {
            isEnable = true
            reset()
            include("arm64-v8a", "x86_64")
            isUniversalApk = false
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    buildFeatures {
        compose = true
    }
}

dependencies {
    // The Go core: gomobile bind ./mobile (see CI).
    implementation(files("libs/nogame-core.aar"))

    implementation(platform("androidx.compose:compose-bom:2026.11.01"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.activity:activity-compose:1.9.3")
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.work:work-runtime-ktx:2.12.0")
    // Scanning the desktop's pairing QR code (Apache 2.0).
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")

    testImplementation("junit:junit:4.13.2")
}
