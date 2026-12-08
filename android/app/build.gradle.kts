plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.ksp)
    alias(libs.plugins.hilt)
}

// Injected at build time, never committed (CLAUDE.md §9):
//   ./gradlew assembleRelease -Pcityrace.apiBaseUrl=https://... -Pcityrace.googleServerClientId=...
val apiBaseUrl = providers.gradleProperty("cityrace.apiBaseUrl").orNull

// The OAuth client id of the backend ("Web application" type), which Google sign-in issues ID tokens for.
val googleServerClientId = providers.gradleProperty("cityrace.googleServerClientId").orNull

// The basemap of the race map: any MapLibre style URL. The default (OpenFreeMap) needs no key,
// and is the one the web admin uses. -Pcityrace.mapStyleUrl=https://... changes it.
val mapStyleUrl = providers.gradleProperty("cityrace.mapStyleUrl").orNull

android {
    namespace = "app.cityrace.android"
    compileSdk {
        version =
            release(libs.versions.compileSdk.get().toInt()) {
                minorApiLevel = libs.versions.compileSdkMinor.get().toInt()
            }
    }

    defaultConfig {
        applicationId = "app.cityrace.android"
        minSdk = libs.versions.minSdk.get().toInt()
        targetSdk = libs.versions.targetSdk.get().toInt()
        versionCode = 1
        versionName = "0.1.0"

        buildConfigField("String", "API_BASE_URL", quoted(apiBaseUrl ?: "https://api.cityrace.app"))
        buildConfigField("String", "GOOGLE_SERVER_CLIENT_ID", quoted(googleServerClientId ?: ""))
        buildConfigField("String", "MAP_STYLE_URL", quoted(mapStyleUrl ?: "https://tiles.openfreemap.org/styles/liberty"))
    }

    buildTypes {
        debug {
            // The emulator reaches the developer machine's `make backend-run` at 10.0.2.2.
            buildConfigField("String", "API_BASE_URL", quoted(apiBaseUrl ?: "http://10.0.2.2:8080"))
        }
        release {
            isMinifyEnabled = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"))
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    testOptions {
        unitTests.all {
            it.useJUnitPlatform()
            // The race tests play the example bundle in contracts/examples.
            it.systemProperty("cityrace.contracts", rootDir.resolve("../contracts").path)
        }
    }
}

fun quoted(value: String): String = "\"" + value.replace("\\", "\\\\").replace("\"", "\\\"") + "\""

dependencies {
    implementation(project(":core:api"))
    implementation(project(":core:race-engine"))
    implementation(project(":core:offline"))
    implementation(project(":core:location"))

    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(platform(libs.compose.bom))
    implementation(libs.compose.ui)
    implementation(libs.compose.ui.tooling.preview)
    implementation(libs.compose.material3)
    debugImplementation(libs.compose.ui.tooling)

    implementation(libs.hilt.android)
    ksp(libs.hilt.compiler)

    // Google sign-in through Credential Manager.
    implementation(libs.androidx.credentials)
    implementation(libs.androidx.credentials.play.services)
    implementation(libs.googleid)

    // The race map. MapLibre needs no API key; the basemap is a style URL (see mapStyleUrl above).
    implementation(libs.maplibre.android)

    // The team invite as a QR code. Android has no encoder of its own.
    implementation(libs.zxing.core)

    testImplementation(platform(libs.junit.bom))
    testImplementation(libs.junit.jupiter)
    testRuntimeOnly(libs.junit.platform.launcher)
}
