package app.cityrace.android.race

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.intOrNull

/** One answer of a multiple-choice question. */
data class Choice(val id: String, val label: String)

data class HintContent(val text: String, val forNavigation: Boolean)

/**
 * One card of a stop's story: `text`, `image` or `audio` (map-schema `ContentCard`). An image or
 * audio card names an asset of the bundle; [description] is that asset's alt text or transcript.
 */
data class StoryCard(
    val type: String,
    val heading: String? = null,
    /** The body of a text card, or the caption of an image. */
    val body: String? = null,
    val assetId: String? = null,
    val mimeType: String? = null,
    val description: String? = null,
    /** An audio card that starts playing when it is shown. */
    val autoplay: Boolean = false
) {
    companion object {
        const val TEXT = "text"
        const val IMAGE = "image"
        const val AUDIO = "audio"
    }
}

/** The words of one stop. Which answers are right and what each action costs is the engine's business. */
data class StopContent(
    val id: String,
    val title: String,
    val address: String?,
    val approachClue: String?,
    /** `question`, `photo` or `clue_deduction`; a type this build does not know has been replaced by its fallback. */
    val challengeType: String,
    val prompt: String,
    /** `multiple_choice`, `free_text` or `numeric` for a question; empty otherwise. */
    val answerFormat: String,
    val choices: List<Choice>,
    val clues: List<String>,
    val hints: List<HintContent>,
    /** The story told when the racer arrives, before the challenge. */
    val arrival: List<StoryCard>,
    /** What the racer gets once the stop is done. */
    val completion: List<StoryCard>,
    /** Seconds to stay inside the geofence before the stop unlocks by itself. */
    val dwellSeconds: Int,
    /** How old a position may be and still count for the "I'm here" fallback. */
    val manualLookbackSeconds: Int
)

/**
 * What the race screen shows, read from a bundle's map document (`contracts/map-schema.json`).
 * The engine's `MapDefinition` reads the rules from the same document; this reads the words.
 */
data class RaceContent(
    val title: String,
    val safetyNotes: String?,
    val stops: List<StopContent>,
    val breadcrumbIntervalSeconds: Int,
    val breadcrumbMinDistanceM: Double,
    /** The map wants the phone's motion activity recorded, for its movement rules. */
    val recordMotion: Boolean = true,
    /** A linear route with `reveal: all` (the default): the stops still to come are shown, greyed. */
    val showsUpcoming: Boolean = false
) {
    fun stop(id: String): StopContent? = stops.firstOrNull { it.id == id }

    companion object {
        private val knownChallenges = setOf("question", "photo", "clue_deduction")

        /** Throws `SerializationException` or `IllegalArgumentException` when [document] is not a map document. */
        fun parse(document: String): RaceContent {
            val root =
                Json.parseToJsonElement(document) as? JsonObject ?: throw IllegalArgumentException("the map document is not an object")
            val map = root.obj("map")
            val locale = map?.string("default_locale")
            val rules = root.obj("rules")
            val verification = rules?.obj("verification")
            val dwell = verification?.int("dwell_seconds") ?: 0
            val lookback = verification?.obj("manual_checkin")?.int("lookback_seconds") ?: 120
            val telemetry = rules?.obj("telemetry")
            val route = root.obj("route")
            val assets = root.list("assets").mapNotNull { asset -> asset.string("id")?.let { it to asset } }.toMap()
            return RaceContent(
                title = map?.get("title").text(locale) ?: "",
                safetyNotes = map?.get("safety_notes").text(locale),
                stops = (root["stops"] as? JsonArray).orEmpty().mapNotNull {
                    (it as? JsonObject)?.let { stop -> stop(stop, locale, dwell, lookback, assets) }
                },
                breadcrumbIntervalSeconds = telemetry?.int("breadcrumb_interval_seconds") ?: 10,
                breadcrumbMinDistanceM = telemetry?.double("breadcrumb_min_distance_m") ?: 15.0,
                recordMotion = (telemetry?.get("record_motion_activity") as? JsonPrimitive)?.booleanOrNull ?: true,
                showsUpcoming = route?.string("mode") != "nonlinear" && (route?.string("reveal") ?: "all") == "all"
            )
        }

        private fun stop(
            stop: JsonObject,
            locale: String?,
            defaultDwell: Int,
            defaultLookback: Int,
            assets: Map<String, JsonObject>
        ): StopContent? {
            val id = stop.string("id") ?: return null
            var challenge = stop.obj("challenge") ?: JsonObject(emptyMap())
            // A challenge from a newer schema plays its fallback (CLAUDE.md §3.3).
            if (challenge.string("type") !in knownChallenges) challenge = challenge.obj("fallback_challenge") ?: challenge
            return StopContent(
                id = id,
                title = stop["title"].text(locale) ?: id,
                address = stop.string("address"),
                approachClue = stop["approach_clue"].text(locale),
                challengeType = challenge.string("type") ?: "",
                prompt = challenge["prompt"].text(locale) ?: "",
                answerFormat = challenge.string("answer_format") ?: "",
                choices = challenge.list("choices").mapNotNull { choice ->
                    val choiceId = choice.string("id") ?: return@mapNotNull null
                    Choice(choiceId, choice["label"].text(locale) ?: choiceId)
                },
                clues = (challenge["clues"] as? JsonArray).orEmpty().mapNotNull { it.text(locale) },
                hints = stop.list("hints").map { HintContent(it["text"].text(locale) ?: "", it.string("applies_to") == "navigation") },
                arrival = stop.list("arrival_cards").mapNotNull { card(it, locale, assets) },
                completion = stop.list("completion_cards").mapNotNull { card(it, locale, assets) },
                dwellSeconds = stop.obj("geofence")?.int("dwell_seconds") ?: defaultDwell,
                manualLookbackSeconds = stop.obj("geofence")?.obj("manual_checkin")?.int("lookback_seconds") ?: defaultLookback
            )
        }

        /** A card of a type this build does not know, or one with nothing to show, is left out. */
        private fun card(card: JsonObject, locale: String?, assets: Map<String, JsonObject>): StoryCard? {
            val heading = card["heading"].text(locale)
            val assetId = card.string("asset_id")
            val asset = assetId?.let { assets[it] }
            return when (card.string("type")) {
                StoryCard.TEXT -> card["body"].text(locale)?.let { StoryCard(StoryCard.TEXT, heading, it) }
                StoryCard.IMAGE -> assetId?.let {
                    StoryCard(
                        StoryCard.IMAGE,
                        heading,
                        card["caption"].text(locale),
                        it,
                        asset?.string("mime_type"),
                        asset?.get("alt_text").text(locale)
                    )
                }
                StoryCard.AUDIO -> assetId?.let {
                    StoryCard(
                        StoryCard.AUDIO,
                        heading,
                        null,
                        it,
                        asset?.string("mime_type"),
                        asset?.get("transcript").text(locale),
                        (card["autoplay"] as? JsonPrimitive)?.booleanOrNull ?: false
                    )
                }
                else -> null
            }
        }

        /** `LocalizedText`: a plain string, or a map by locale. The map's default locale wins, then any. */
        private fun JsonElement?.text(locale: String?): String? = when (this) {
            is JsonPrimitive -> if (isString) content else null
            is JsonObject -> ((locale?.let { get(it) } ?: values.firstOrNull()) as? JsonPrimitive)?.takeIf { it.isString }?.content
            else -> null
        }

        private fun JsonObject.obj(key: String): JsonObject? = get(key) as? JsonObject

        private fun JsonObject.list(key: String): List<JsonObject> = (get(key) as? JsonArray).orEmpty().filterIsInstance<JsonObject>()

        private fun JsonObject.string(key: String): String? = (get(key) as? JsonPrimitive)?.takeIf { it.isString }?.content

        private fun JsonObject.int(key: String): Int? = (get(key) as? JsonPrimitive)?.intOrNull

        private fun JsonObject.double(key: String): Double? = (get(key) as? JsonPrimitive)?.doubleOrNull
    }
}
