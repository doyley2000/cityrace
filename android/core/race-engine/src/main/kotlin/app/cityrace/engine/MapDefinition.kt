package app.cityrace.engine

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/** Lenient JSON for the engine's own types: unknown fields are ignored and nulls mean "not set". */
internal val EngineJson: Json =
    Json {
        ignoreUnknownKeys = true
        coerceInputValues = true
        explicitNulls = false
    }

/** The "I'm Here" policy, on a stop's geofence or in the map rules. Unset fields take the defaults. */
@Serializable
data class ManualPolicy(
    val enabled: Boolean? = null,
    @SerialName("max_distance_m") val maxDistanceM: Double? = null,
    @SerialName("require_photo") val requirePhoto: Boolean? = null
) {
    internal val isSet: Boolean get() = enabled != null || maxDistanceM != null || requirePhoto != null
}

/** Bundle form of an answer: salted hashes, never plaintext. */
@Serializable
data class AnswerSpec(
    @SerialName("accepted_answer_hashes") val acceptedAnswerHashes: List<String> = emptyList(),
    val salt: String = "",
    @SerialName("strip_articles") val stripArticles: Boolean? = null,
    @SerialName("numeric_tolerance") val numericTolerance: Double = 0.0
)

/** The part of a challenge that the rules and grading read. */
@Serializable
data class Challenge(
    val type: String = "",
    @SerialName("max_attempts") val maxAttempts: Int = 0,
    @SerialName("answer_format") val answerFormat: String = "",
    val answer: AnswerSpec? = null,
    @SerialName("fallback_challenge") val fallback: Challenge? = null
) {
    /** The challenge to play: a type this build does not know plays its `fallback_challenge`. */
    val playable: Challenge get() = if (fallback != null && type !in KNOWN_TYPES) fallback else this

    companion object {
        const val QUESTION = "question"
        const val PHOTO = "photo"
        const val CLUE_DEDUCTION = "clue_deduction"
        internal val KNOWN_TYPES = setOf(QUESTION, PHOTO, CLUE_DEDUCTION)
    }
}

@Serializable
data class Hint(@SerialName("penalty_seconds") val penaltySeconds: Int? = null, @SerialName("applies_to") val appliesTo: String = "")

@Serializable
data class Geofence(
    val shape: String = "",
    @SerialName("radius_m") val radiusM: Double? = null,
    val polygon: List<Point> = emptyList(),
    @SerialName("manual_checkin") val manualCheckin: ManualPolicy? = null
)

@Serializable
data class StopDefinition(
    val id: String,
    val location: Point = Point(),
    val optional: Boolean = false,
    @SerialName("bonus_seconds") val bonusSeconds: Int = 0,
    @SerialName("reveal_after_stop_ids") val revealAfter: List<String> = emptyList(),
    val geofence: Geofence = Geofence(),
    val hints: List<Hint> = emptyList(),
    val challenge: Challenge = Challenge()
)

@Serializable
data class Route(
    val mode: String = "",
    @SerialName("required_stop_count") val requiredStopCount: Int = 0,
    @SerialName("first_stop_id") val firstStopId: String = "",
    @SerialName("last_stop_id") val lastStopId: String = ""
) {
    val linear: Boolean get() = mode != "nonlinear"
}

@Serializable
data class ScoringRules(
    @SerialName("time_limit_seconds") val timeLimitSeconds: Int = 0,
    @SerialName("hint_penalty_seconds") val hintPenaltySeconds: Int? = null,
    @SerialName("wrong_answer_penalty_seconds") val wrongAnswerPenaltySeconds: Int? = null,
    @SerialName("skip_penalty_seconds") val skipPenaltySeconds: Int? = null,
    @SerialName("manual_checkin_penalty_seconds") val manualCheckinPenaltySeconds: Int? = null,
    @SerialName("allow_skip") val allowSkip: Boolean? = null,
    @SerialName("max_skips") val maxSkips: Int? = null
)

@Serializable
data class VerificationRules(
    @SerialName("geofence_radius_m") val geofenceRadiusM: Double? = null,
    @SerialName("accuracy_slack_factor") val accuracySlackFactor: Double? = null,
    @SerialName("max_accuracy_slack_m") val maxAccuracySlackM: Double? = null,
    @SerialName("manual_checkin") val manualCheckin: ManualPolicy? = null
)

@Serializable
data class TeamRules(
    @SerialName("checkin_rule") val checkinRule: String = "",
    @SerialName("quorum_fraction") val quorumFraction: Double? = null,
    @SerialName("challenge_answered_by") val challengeAnsweredBy: String = ""
)

@Serializable
data class Rules(
    val scoring: ScoringRules = ScoringRules(),
    val verification: VerificationRules = VerificationRules(),
    val team: TeamRules = TeamRules()
)

/**
 * The part of a map document the engine reads. Authoring and bundle form are the same here,
 * apart from answers, which the engine never looks at (see [Grading]).
 */
@Serializable
data class MapDefinition(val route: Route = Route(), val rules: Rules = Rules(), val stops: List<StopDefinition> = emptyList()) {
    companion object {
        /**
         * Reads the engine's view of a map document or bundle. Challenges of a type this build
         * does not know are replaced by their fallback. Throws `SerializationException` on bad JSON.
         */
        fun parse(json: String): MapDefinition {
            val def = EngineJson.decodeFromString(serializer(), json)
            return def.copy(stops = def.stops.map { it.copy(challenge = it.challenge.playable) })
        }
    }
}
