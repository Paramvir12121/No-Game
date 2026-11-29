plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
    id("org.jetbrains.kotlin.plugin.compose")
}

android {
    namespace = "app.nogame"
    compileSdk = 35

    defaultConfig {
        applicationId = "app.nogame"
        minSdk = 29 // Android 10
        targetSdk = 35 // Android 15 (17's local network permission: later)
        versionCode = 1
        versionName = "0.1.0"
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
    }
}

dependencies {
    // The Go core: gomobile bind ./mobile (see CI).
    implementation(files("libs/nogame-core.aar"))

    implementation(platform("androidx.compose:compose-bom:2024.12.01"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.activity:activity-compose:1.9.3")
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.work:work-runtime-ktx:2.10.0")
    // Scanning the desktop's pairing QR code (Apache 2.0).
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")
}
