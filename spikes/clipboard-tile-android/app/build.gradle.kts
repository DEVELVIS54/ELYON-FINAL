plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "com.elyon.spike"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.elyon.spike"
        minSdk = 29 // Android 10 : debut de l'interdiction de lire le presse-papiers en arriere-plan
        targetSdk = 35
        versionCode = 1
        versionName = "0.0.1-sprint0"
    }

    buildTypes {
        release {
            isMinifyEnabled = false
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

kotlin {
    compilerOptions {
        jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17)
    }
}

// Aucune dependance : SDK Android et bibliotheque standard de Kotlin seulement.
