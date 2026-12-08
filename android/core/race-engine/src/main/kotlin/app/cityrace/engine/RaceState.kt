package app.cityrace.engine

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/** Why an event was rejected: the `code` of a rejected `SyncResponse` result. */
enum class Rejection(val code: String) {
    UNKNOWN_STOP("unknown_stop"),
    OUT_OF_ORDER("out_of_order"),
    STOP_LOCKED("stop_locked"),
    OUTSIDE_GEOFENCE("outside_geofence"),
    MANUAL_NOT_ALLOWED("manual_not_allowed"),
    ATTEMPTS_EXHAUSTED("attempts_exhausted"),
    AFTER_FINISH("after_finish"),
    INVALID_PAYLOAD("invalid_payload")
}

@Serializable
enum class StopState {
    @SerialName("locked")
    LOCKED,

    @SerialName("visible")
    VISIBLE,

    @SerialName("unlocked")
    UNLOCKED,

    @SerialName("completed")
    COMPLETED,

    @SerialName("skipped")
    SKIPPED;

    val done: Boolean get() = this == COMPLETED || this == SKIPPED
}

/** The location an event was recorded at. */
@Serializable
data class Fix(val lat: Double = 0.0, val lng: Double = 0.0, @SerialName("accuracy_m") val accuracyM: Double = 0.0) {
    val point: Point get() = Point(lat, lng)
}

/** One racer action. A challenge attempt arrives already graded ([correct]); see [Grading]. */
@Serializable
data class Event(
    @SerialName("event_id") val id: String = "",
    val type: String,
    val user: String = "",
    @SerialName("monotonic_ms") val monotonicMs: Long = 0,
    @SerialName("stop_id") val stopId: String = "",
    val method: String = "",
    val fix: Fix? = null,
    @SerialName("evidence_media_id") val evidenceMediaId: String = "",
    val correct: Boolean = false,
    @SerialName("media_id") val mediaId: String = "",
    @SerialName("hint_index") val hintIndex: Int = 0,
    /** The racers who count for team rules; null means everyone. */
    @SerialName("active_user_ids") val active: List<String>? = null,
    /** Racers whose latest pin is within proximity of the stop. */
    @SerialName("nearby_user_ids") val nearby: List<String> = emptyList()
) {
    companion object {
        const val STOP_UNLOCKED = "stop_unlocked"
        const val CHALLENGE_ATTEMPT = "challenge_attempt"
        const val HINT_USED = "hint_used"
        const val STOP_SKIPPED = "stop_skipped"
        const val RACE_FINISHED = "race_finished"
        const val MOVEMENT_WARNING_ACK = "movement_warning_ack"

        /** Not a wire event: re-checks the team rules, for example when a teammate goes inactive. */
        const val REFRESH = "refresh"

        const val METHOD_GEOFENCE = "geofence"
        const val METHOD_MANUAL = "manual"
    }
}

/** The progress of one stop. The fields after [checkedIn] are engine bookkeeping. */
@Serializable
data class StopProgress(
    @SerialName("stop_id") val stopId: String,
    var state: StopState = StopState.LOCKED,
    @SerialName("unlock_method") var unlockMethod: String? = null,
    @SerialName("unlocked_ms") var unlockedMs: Long? = null,
    @SerialName("completed_ms") var completedMs: Long? = null,
    var attempts: Int = 0,
    @SerialName("hints_used") var hintsUsed: Int = 0,
    @SerialName("penalty_seconds") var penaltySeconds: Int = 0,
    @SerialName("checkin_satisfied_user_ids") val checkedIn: MutableList<String> = mutableListOf(),
    @SerialName("user_attempts") val userAttempts: MutableMap<String, Int> = mutableMapOf(),
    val hints: MutableList<Int> = mutableListOf(),
    var manual: Boolean = false,
    val passed: MutableList<String> = mutableListOf()
)

/** Time added to the race. */
@Serializable
data class Penalty(
    val reason: String,
    val seconds: Int,
    @SerialName("stop_id") val stopId: String = "",
    val user: String = "",
    @SerialName("source_event_id") val sourceEventId: String = "",
    @SerialName("at_ms") val atMs: Long = 0
)

/** The time a stop was completed at. */
data class Split(
    val stopId: String,
    /** Seconds from the race start. */
    val elapsedSeconds: Int,
    /** Seconds from the previous completion (from the start for the first). */
    val splitSeconds: Int
)

/**
 * Everything the engine accumulates. It round-trips through JSON ([toJson], [fromJson]) so a race
 * in play survives the app being killed.
 */
@Serializable
data class RaceState(
    val users: List<String> = emptyList(),
    val stops: List<StopProgress> = emptyList(),
    val penalties: MutableList<Penalty> = mutableListOf(),
    @SerialName("bonus_seconds") var bonusSeconds: Int = 0,
    @SerialName("skips_used") var skips: Int = 0,
    @SerialName("finished_ms") var finishedMs: Long? = null
) {
    val penaltySeconds: Int get() = penalties.sumOf { it.seconds }

    val finished: Boolean get() = finishedMs != null

    /** Meaningful once [finished]. */
    val rawSeconds: Int get() = Scoring.rawSeconds(finishedMs ?: 0)

    /** Meaningful once [finished]. */
    val adjustedSeconds: Int get() = Scoring.adjusted(rawSeconds, penaltySeconds, bonusSeconds)

    /** The completed stops in the order they were completed. */
    fun splits(): List<Split> {
        var previous = 0
        return stops
            .filter { it.state == StopState.COMPLETED && it.completedMs != null }
            .sortedBy { it.completedMs }
            .map {
                val at = Scoring.rawSeconds(it.completedMs ?: 0)
                Split(it.stopId, at, at - previous).also { previous = at }
            }
    }

    fun toJson(): String = EngineJson.encodeToString(serializer(), this)

    companion object {
        /** Throws `SerializationException` on bad JSON. */
        fun fromJson(json: String): RaceState = EngineJson.decodeFromString(serializer(), json)
    }
}
