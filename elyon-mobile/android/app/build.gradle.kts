plugins {
    id("com.android.application")
    id("kotlin-android")
    // The Flutter Gradle Plugin must be applied after the Android and Kotlin Gradle plugins.
    id("dev.flutter.flutter-gradle-plugin")
}

android {
    namespace = "com.elyon"
    compileSdk = flutter.compileSdkVersion
    ndkVersion = flutter.ndkVersion

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = JavaVersion.VERSION_17.toString()
    }

    defaultConfig {
        applicationId = "com.elyon"
        // Android 10 : lecture du presse-papiers reservee a l'application au premier plan (tuile, partage).
        minSdk = 29
        targetSdk = flutter.targetSdkVersion
        versionCode = flutter.versionCode
        versionName = flutter.versionName
    }

    // Bibliotheques natives compressees dans l'APK (cahier des charges 2 : APK
    // arm64 de 10 a 16 Mo). Android les decompresse une fois a l'installation.
    packaging {
        jniLibs {
            useLegacyPackaging = true
        }
    }

    buildTypes {
        release {
            // TODO: Add your own signing config for the release build.
            // Signing with the debug keys for now, so `flutter run --release` works.
            signingConfig = signingConfigs.getByName("debug")
        }
    }
}

flutter {
    source = "../.."
}

// Cahier des charges : aucune dependance a Google Play Services, Firebase ou
// a des outils d'analyse. CameraX (AndroidX) et ZXing (Java pur) servent
// uniquement au scan du QR code d'appairage.
dependencies {
    implementation("androidx.camera:camera-camera2:1.4.2")
    implementation("androidx.camera:camera-lifecycle:1.4.2")
    implementation("androidx.camera:camera-view:1.4.2")
    implementation("androidx.activity:activity:1.10.1")
    implementation("com.google.zxing:core:3.5.3")

    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20240303")
}

// Les tests lisent les vecteurs partages avec le Go (docs/testvectors).
tasks.withType<Test>().configureEach {
    systemProperty("elyon.vectors", rootProject.projectDir.resolve("../../docs/testvectors").absolutePath)
}
