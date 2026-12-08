package app.cityrace.location

import kotlinx.coroutines.flow.Flow

/**
 * Position updates behind an interface so the race screen and its tests never touch Play
 * services directly. The FusedLocationProvider implementation arrives in A5.
 */
interface LocationSource {
    /** Fixes for as long as the flow is collected. Collecting requires location permission. */
    fun fixes(): Flow<LocationFix>
}

/** One position reading. [monotonicMs] is elapsed-realtime based, never wall-clock (ADR-0003). */
data class LocationFix(
    val lat: Double,
    val lng: Double,
    val accuracyM: Float,
    val monotonicMs: Long,
)
