plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

// 有固定的签名才能直接覆盖安装新版。没配时用临时的，换版本要先卸载。
val store: String? = System.getenv("KKBOTS_ANDROID_KEYSTORE")

android {
    namespace = "com.kirin233x.kkbots"
    compileSdk = 36
    defaultConfig {
        applicationId = "com.kirin233x.kkbots"
        minSdk = 26
        targetSdk = 36
        versionCode = (System.getenv("KKBOTS_BUILD") ?: "1").toInt()
        versionName = "0.1.$versionCode"
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        ndk { abiFilters += (System.getenv("KKBOTS_ABIS") ?: "arm64-v8a").split(",") }
    }
    signingConfigs {
        if (store != null) create("fixed") {
            storeFile = file(store)
            storePassword = System.getenv("KKBOTS_ANDROID_PASSWORD")
            keyAlias = "kkbots"
            keyPassword = System.getenv("KKBOTS_ANDROID_PASSWORD")
        }
    }
    buildTypes {
        release {
            isMinifyEnabled = false
            signingConfig = signingConfigs.getByName(if (store != null) "fixed" else "debug")
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    lint { abortOnError = true; disable += setOf("GradleDependency", "AndroidGradlePluginVersion", "NewerVersionAvailable", "BatteryLife") }
}

dependencies {
    implementation(files("libs/link.aar")) // scripts/build-android.sh 先打出来
    implementation("androidx.activity:activity:1.12.4")
    implementation("androidx.core:core:1.17.0")
    implementation("androidx.webkit:webkit:1.15.0")
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")
    androidTestImplementation("androidx.test:runner:1.7.0")
    androidTestImplementation("androidx.test.ext:junit:1.3.0")
    androidTestImplementation("androidx.test.uiautomator:uiautomator:2.3.0")
}

kotlin { compilerOptions { jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17) } }
