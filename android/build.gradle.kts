// Versions live in gradle/libs.versions.toml. Modules:
//   :app               Compose UI, Hilt wiring
//   :core:api          DTOs for contracts/api.yaml (pure Kotlin/JVM)
//   :core:race-engine  scoring, geofence, team rules, answers (pure Kotlin/JVM, shared vectors)
//   :core:offline      Room bundle cache + outbox, WorkManager sync
//   :core:location     FusedLocation + ActivityRecognition behind interfaces
plugins {
    alias(libs.plugins.android.application) apply false
    alias(libs.plugins.android.library) apply false
    alias(libs.plugins.kotlin.jvm) apply false
    alias(libs.plugins.kotlin.compose) apply false
    alias(libs.plugins.kotlin.serialization) apply false
    alias(libs.plugins.ksp) apply false
    alias(libs.plugins.hilt) apply false
    alias(libs.plugins.ktlint) apply false
}

subprojects {
    apply(plugin = "org.jlleitschuh.gradle.ktlint")
}
