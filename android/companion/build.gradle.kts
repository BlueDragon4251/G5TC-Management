plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}
android {
    namespace = "org.g5tc.homeprotect"
    compileSdk = 35
    defaultConfig {
        applicationId = "org.g5tc.homeprotect"
        minSdk = 26
        targetSdk = 35
        versionCode = 7
        versionName = "0.5.2"
    }
    sourceSets.getByName("main").java.srcDir("../common/src/main/java")
    sourceSets.getByName("main").res.srcDir("../common/src/main/res")
    sourceSets.getByName("test").java.srcDir("../common/src/test/java")
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }
}

// Offline QR scanning; no Google Play Services or cloud resolver.
dependencies {
    implementation("androidx.activity:activity:1.10.1")
    implementation("androidx.work:work-runtime:2.10.0")
    implementation("androidx.camera:camera-core:1.4.2")
    implementation("androidx.camera:camera-camera2:1.4.2")
    implementation("androidx.camera:camera-lifecycle:1.4.2")
    implementation("androidx.camera:camera-view:1.4.2")
    implementation("com.google.zxing:core:3.5.3")
    testImplementation("junit:junit:4.13.2")
}
