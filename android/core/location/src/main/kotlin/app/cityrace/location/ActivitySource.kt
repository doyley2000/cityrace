package app.cityrace.location

import kotlinx.coroutines.flow.Flow

/**
 * What the phone thinks its owner is doing (walking, running, in a vehicle ...), behind an
 * interface so the race and its tests never touch Play services directly.
 */
interface ActivitySource {
    /**
     * Recognition results for as long as the flow is collected. Until the racer has allowed
     * "physical activity" there are none; they start once it is allowed.
     */
    fun results(): Flow<ActivityResult>
}

/** One recognition result: every activity it considered, likeliest first. */
data class ActivityResult(val candidates: List<ActivityCandidate>)

/** [type] is a `DetectedActivity` type of Google Play services; [confidence] is a percentage. */
data class ActivityCandidate(val type: Int, val confidence: Int)
