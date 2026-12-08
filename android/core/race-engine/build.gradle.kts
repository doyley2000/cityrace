// The race rules: answers, geofences, team check-in, scoring. Pure Kotlin/JVM with no Android
// or I/O, mirroring backend/internal/engine and iOS RaceEngine. It must pass the shared
// vectors in contracts/examples (CLAUDE.md §6).
plugins {
    alias(libs.plugins.kotlin.jvm)
    alias(libs.plugins.kotlin.serialization)
}

java {
    sourceCompatibility = JavaVersion.VERSION_17
    targetCompatibility = JavaVersion.VERSION_17
}

kotlin {
    compilerOptions {
        jvmTarget.set(org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17)
    }
}

dependencies {
    implementation(libs.kotlinx.serialization.json)

    testImplementation(platform(libs.junit.bom))
    testImplementation(libs.junit.jupiter)
    testRuntimeOnly(libs.junit.platform.launcher)
}

tasks.test {
    useJUnitPlatform()
    // The shared vectors are the fixtures.
    systemProperty("cityrace.contracts", rootDir.resolve("../contracts").path)
}
