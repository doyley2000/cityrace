// DTOs and HTTP client for contracts/api.yaml. Pure Kotlin/JVM so it is unit-tested without an emulator.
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
    api(libs.kotlinx.serialization.json)
    api(libs.kotlinx.coroutines.core)
    // HTTP: the usual Android choice; java.net.HttpURLConnection cannot send PATCH on the JVM.
    api(libs.okhttp)

    testImplementation(platform(libs.junit.bom))
    testImplementation(libs.junit.jupiter)
    testRuntimeOnly(libs.junit.platform.launcher)
}

tasks.test {
    useJUnitPlatform()
    // Contract examples are the fixtures (CLAUDE.md §3.2).
    systemProperty("cityrace.contracts", rootDir.resolve("../contracts").path)
}
