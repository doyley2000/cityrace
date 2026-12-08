package app.cityrace.android.race

import app.cityrace.engine.StopState
import java.time.Duration
import java.time.Instant
import kotlin.math.PI
import kotlin.math.asin
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.sin
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * A stop as the race map draws it. Only stops the racer may already know about get one: a stop
 * that is still locked stays off the map, as it stays out of the clue.
 */
data class StopPin(
    val id: String,
    val title: String,
    val lat: Double,
    val lng: Double,
    val state: StopState,
    /** The stop in play. */
    val current: Boolean,
    /** Meters around the stop inside which it unlocks; 0 when the area is not a circle. */
    val radiusM: Double
)

/** A teammate as the race map draws them. */
data class TeammatePin(
    val id: String,
    val name: String,
    /** What stands in the marker: the first letter of the name. */
    val initial: String,
    val lat: Double,
    val lng: Double,
    /** The position is old or the teammate is offline: drawn faded. */
    val faded: Boolean
)

/** The corners of what the map should frame. */
data class MapFrame(val south: Double, val west: Double, val north: Double, val east: Double)

/** What is on the race map, decided here and tested without a device; the map view only draws it. */
object RaceMap {
    /** A pin older than this is drawn faded even when the teammate still counts as online. */
    private val FRESH: Duration = Duration.ofSeconds(120)
    private const val EARTH_RADIUS_M = 6_371_008.8
    private const val CIRCLE_STEPS = 48

    /** About 440 m of latitude; a little less of longitude in New York. */
    private const val MIN_SPAN_DEG = 0.004

    const val KIND_AREA = "area"
    const val KIND_STOP = "stop"
    const val KIND_TEAMMATE = "teammate"
    const val KIND_ME = "me"

    /** The teammates with a position to show. One who paused sharing is not drawn at all. */
    fun teammates(team: TeamView, now: Instant): List<TeammatePin> = team.teammates.mapNotNull { mate ->
        val pin = mate.pin ?: return@mapNotNull null
        if (mate.presence == "paused" || mate.presence == "inactive") return@mapNotNull null
        val old = Duration.between(pin.capturedAt, now) > FRESH
        TeammatePin(
            id = mate.userId,
            name = mate.name,
            initial = mate.name.trim().firstOrNull()?.uppercase() ?: "?",
            lat = pin.lat,
            lng = pin.lng,
            faded = old || mate.presence != "online"
        )
    }

    /** Everything on the map with at least a few blocks around it, or null when there is nothing to frame. */
    fun frame(pins: List<StopPin>, teammates: List<TeammatePin>, me: Position?): MapFrame? {
        val points = pins.map { it.lat to it.lng } + teammates.map { it.lat to it.lng } + listOfNotNull(me?.let { it.lat to it.lng })
        if (points.isEmpty()) return null
        val (south, north) = widen(points.minOf { it.first }, points.maxOf { it.first })
        val (west, east) = widen(points.minOf { it.second }, points.maxOf { it.second })
        return MapFrame(south, west, north, east)
    }

    /** One stop, or two things a few steps apart, would zoom the map into the pavement. */
    private fun widen(low: Double, high: Double): Pair<Double, Double> {
        if (high - low >= MIN_SPAN_DEG) return low to high
        val middle = (low + high) / 2
        return middle - MIN_SPAN_DEG / 2 to middle + MIN_SPAN_DEG / 2
    }

    /**
     * The map's content as one GeoJSON FeatureCollection. Each feature says what it is in `kind`,
     * and carries the few values the layers read (`title`, `color`, `opacity`).
     */
    fun geoJson(pins: List<StopPin>, teammates: List<TeammatePin>, me: Position?): String {
        val features = buildJsonArray {
            // Where the stop in play unlocks.
            for (pin in pins.filter { it.current && it.radiusM > 0 }) {
                add(feature(KIND_AREA, polygon(circle(pin.lat, pin.lng, pin.radiusM))) { put("color", color(pin)) })
            }
            for (pin in pins) {
                add(
                    feature(KIND_STOP, point(pin.lat, pin.lng)) {
                        put("id", pin.id)
                        put("title", pin.title)
                        put("color", color(pin))
                    }
                )
            }
            for (mate in teammates) {
                add(
                    feature(KIND_TEAMMATE, point(mate.lat, mate.lng)) {
                        put("id", mate.id)
                        put("title", mate.initial)
                        put("opacity", if (mate.faded) FADED else 1.0)
                    }
                )
            }
            if (me != null) add(feature(KIND_ME, point(me.lat, me.lng)) {})
        }
        return buildJsonObject {
            put("type", "FeatureCollection")
            put("features", features)
        }.toString()
    }

    /** Green when done, grey when skipped, blue for the stop in play, orange for another open stop. */
    fun color(pin: StopPin): String = when {
        pin.state == StopState.COMPLETED -> "#2e7d32"
        pin.state == StopState.SKIPPED -> "#757575"
        pin.state == StopState.LOCKED -> "#bdbdbd" // still to come: greyed
        pin.current -> "#1565c0"
        else -> "#ef6c00"
    }

    /** A closed ring of (lat, lng) points [radiusM] meters around a centre. */
    fun circle(lat: Double, lng: Double, radiusM: Double, steps: Int = CIRCLE_STEPS): List<Pair<Double, Double>> {
        val angular = radiusM / EARTH_RADIUS_M
        val lat1 = Math.toRadians(lat)
        val lng1 = Math.toRadians(lng)
        val ring = (0 until steps).map { step ->
            val bearing = 2 * PI * step / steps
            val lat2 = asin(sin(lat1) * cos(angular) + cos(lat1) * sin(angular) * cos(bearing))
            val lng2 = lng1 + atan2(sin(bearing) * sin(angular) * cos(lat1), cos(angular) - sin(lat1) * sin(lat2))
            Math.toDegrees(lat2) to Math.toDegrees(lng2)
        }
        return ring + ring.first()
    }

    private const val FADED = 0.45

    private fun feature(
        kind: String,
        geometry: JsonObject,
        properties: kotlinx.serialization.json.JsonObjectBuilder.() -> Unit
    ): JsonObject = buildJsonObject {
        put("type", "Feature")
        put("geometry", geometry)
        put(
            "properties",
            buildJsonObject {
                put("kind", kind)
                properties()
            }
        )
    }

    // GeoJSON positions are [longitude, latitude].
    private fun position(lat: Double, lng: Double): JsonArray = JsonArray(listOf(JsonPrimitive(lng), JsonPrimitive(lat)))

    private fun point(lat: Double, lng: Double): JsonObject = buildJsonObject {
        put("type", "Point")
        put("coordinates", position(lat, lng))
    }

    private fun polygon(ring: List<Pair<Double, Double>>): JsonObject = buildJsonObject {
        put("type", "Polygon")
        put("coordinates", JsonArray(listOf(JsonArray(ring.map { position(it.first, it.second) }))))
    }
}
