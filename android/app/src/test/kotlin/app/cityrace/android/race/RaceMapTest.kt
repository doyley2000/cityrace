package app.cityrace.android.race

import app.cityrace.api.Pin
import app.cityrace.engine.Geo
import app.cityrace.engine.Point
import app.cityrace.engine.StopState
import java.time.Instant
import kotlin.math.abs
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.double
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class RaceMapTest {
    private val now = Instant.parse("2026-12-08T12:00:00Z")

    private fun pin(ageSeconds: Long) = Pin(40.7531, -73.9817, 10.0, capturedAt = now.minusSeconds(ageSeconds))

    private val clock = StopPin("clock", "The Clock", 40.75272, -73.97722, StopState.COMPLETED, current = false, radiusM = 60.0)
    private val lions = StopPin("lions", "The Lions", 40.7531, -73.9817, StopState.VISIBLE, current = true, radiusM = 75.0)
    private val sam = TeammatePin("sam", "Sam", "S", 40.754, -73.98, faded = false)
    private val me = Position(40.7529, -73.9785, 8.0, now)

    @Test
    fun `teammates on the map are those who share a position`() {
        val team = TeamView(
            teammates = listOf(
                Teammate("sam", "sam", "online", pin(20)),
                Teammate("ola", " Ola", "online", pin(300)),
                Teammate("kim", "Kim", "offline", pin(30)),
                Teammate("lee", "Lee", "paused", pin(30)),
                Teammate("ada", "Ada", "online"),
                Teammate("anon", "", "stale", pin(10))
            )
        )
        val pins = RaceMap.teammates(team, now)
        assertEquals(listOf("sam", "ola", "kim", "anon"), pins.map { it.id })
        assertEquals(listOf("S", "O", "K", "?"), pins.map { it.initial })
        assertEquals(listOf(false, true, true, true), pins.map { it.faded })
        assertEquals(40.7531, pins[0].lat)
        assertEquals(-73.9817, pins[0].lng)
    }

    @Test
    fun `the frame holds every stop, teammate and the racer`() {
        assertNull(RaceMap.frame(emptyList(), emptyList(), null))
        val spread = listOf(clock, lions.copy(lat = 40.7631), lions.copy(id = "far", lng = -73.9917))
        assertEquals(MapFrame(40.75272, -73.9917, 40.7631, -73.97722), RaceMap.frame(spread, emptyList(), null))

        // Things close together still get a few blocks around them, centred on them.
        val close = RaceMap.frame(
            listOf(clock),
            listOf(sam.copy(lat = 40.75282, lng = -73.97732)),
            me.copy(lat = 40.75272, lng = -73.97722)
        )!!
        assertEquals(0.004, close.north - close.south, 1e-9)
        assertEquals(0.004, close.east - close.west, 1e-9)
        assertEquals(40.75277, (close.north + close.south) / 2, 1e-9)
        assertEquals(-73.97727, (close.east + close.west) / 2, 1e-9)
    }

    @Test
    fun `the unlock circle is a closed ring at its radius`() {
        val ring = RaceMap.circle(40.7531, -73.9817, 75.0)
        assertEquals(49, ring.size)
        assertEquals(ring.first(), ring.last())
        for ((lat, lng) in ring) {
            val distance = Geo.haversine(Point(40.7531, -73.9817), Point(lat, lng))
            assertTrue(abs(distance - 75.0) < 0.5, "point at $distance m")
        }
    }

    @Test
    fun `the map content is GeoJSON the layers can read`() {
        val root = Json.parseToJsonElement(RaceMap.geoJson(listOf(clock, lions), listOf(sam.copy(faded = true)), me)).jsonObject
        assertEquals("FeatureCollection", root["type"]!!.jsonPrimitive.content)
        val features = root["features"]!!.jsonArray.map { it.jsonObject }
        fun kind(index: Int) = features[index]["properties"]!!.jsonObject["kind"]!!.jsonPrimitive.content
        fun property(index: Int, name: String) = features[index]["properties"]!!.jsonObject[name]!!.jsonPrimitive
        // One unlock area (for the stop in play only), two stops, one teammate, the racer.
        assertEquals(listOf("area", "stop", "stop", "teammate", "me"), features.indices.map(::kind))

        val area = features[0]["geometry"]!!.jsonObject
        assertEquals("Polygon", area["type"]!!.jsonPrimitive.content)
        assertEquals(49, area["coordinates"]!!.jsonArray[0].jsonArray.size)

        // GeoJSON wants longitude first.
        val lionsPoint = features[2]["geometry"]!!.jsonObject["coordinates"]!!.jsonArray.map { it.jsonPrimitive.double }
        assertEquals(listOf(-73.9817, 40.7531), lionsPoint)
        assertEquals("The Clock", property(1, "title").content)
        assertEquals("#2e7d32", property(1, "color").content)
        assertEquals("#1565c0", property(2, "color").content)
        assertEquals("S", property(3, "title").content)
        assertEquals(0.45, property(3, "opacity").double)
    }

    @Test
    fun `a stop without a circle to unlock in gets no area and colours follow the state`() {
        val polygonStop = lions.copy(radiusM = 0.0)
        val root = Json.parseToJsonElement(RaceMap.geoJson(listOf(polygonStop), emptyList(), null)).jsonObject
        assertEquals(1, root["features"]!!.jsonArray.size)
        assertEquals("#757575", RaceMap.color(clock.copy(state = StopState.SKIPPED)))
        assertEquals("#ef6c00", RaceMap.color(lions.copy(current = false)))
    }
}
