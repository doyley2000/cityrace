package app.cityrace.location

import kotlinx.coroutines.flow.Flow

/**
 * Position updates behind an interface so the race screen and its tests never touch Play
 * services directly.
 */
interface LocationSource {
    /** Fixes for as long as the flow is collected. Collecting requires location permission. */
    fun fixes(): Flow<LocationFix>

    /** One fresh fix, or null when the device cannot produce one (no permission, location off, no signal). */
    suspend fun current(): LocationFix?
}

/**
 * One position reading. [monotonicMs] is elapsed-realtime based, never wall-clock (ADR-0003);
 * [timeMs] is the wall-clock time of the fix, for the API's `captured_at` only.
 */
data class LocationFix(
    val lat: Double,
    val lng: Double,
    val accuracyM: Float,
    val monotonicMs: Long,
    val timeMs: Long = 0,
    val speedMps: Float? = null
)
