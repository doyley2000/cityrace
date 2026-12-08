package app.cityrace.engine

import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.put
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.DynamicTest
import org.junit.jupiter.api.DynamicTest.dynamicTest
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.TestFactory

class RaceTest {
    /** The state in the shape of `expected` in the scenario file. */
    private fun snapshot(race: Race, results: List<JsonObject>): JsonObject {
        val s = race.state
        val stops =
            s.stops.map { st ->
                buildJsonObject {
                    put("stop_id", st.stopId)
                    put("state", st.state.name.lowercase())
                    st.unlockMethod?.let { put("unlock_method", it) }
                    st.unlockedMs?.let { put("unlocked_ms", it) }
                    st.completedMs?.let { put("completed_ms", it) }
                    put("attempts", st.attempts)
                    put("hints_used", st.hintsUsed)
                    put("penalty_seconds", st.penaltySeconds)
                    put("checkin_satisfied_user_ids", JsonArray(st.checkedIn.map(::JsonPrimitive)))
                }
            }
        val penalties =
            s.penalties.map { p ->
                buildJsonObject {
                    put("reason", p.reason)
                    put("seconds", p.seconds)
                    put("stop_id", p.stopId)
                    put("user", p.user)
                    put("source_event_id", p.sourceEventId)
                }
            }
        return buildJsonObject {
            put("results", JsonArray(results))
            put("stops", JsonArray(stops))
            put("penalties", JsonArray(penalties))
            put("penalty_seconds", s.penaltySeconds)
            put("bonus_seconds", s.bonusSeconds)
            put("skips_used", s.skips)
            put("finished", s.finished)
            if (s.finished) {
                put("finished_ms", s.finishedMs)
                put("raw_elapsed_seconds", s.rawSeconds)
                put("adjusted_elapsed_seconds", s.adjustedSeconds)
            }
        }
    }

    @TestFactory
    fun scoringScenarios(): List<DynamicTest> {
        val scenarios = Vectors.example("scoring-scenarios.json").objects("scenarios")
        assertTrue(scenarios.size >= 16, "only ${scenarios.size} scenarios")
        return scenarios.map { sc ->
            dynamicTest(sc.string("name")) {
                val def = MapDefinition.parse(sc.getValue("map").text())
                var race = Race.start(def, sc.list("users").map { (it as JsonPrimitive).content })
                val results = mutableListOf<JsonObject>()
                for (raw in sc.list("events")) {
                    val ev = EngineJson.decodeFromJsonElement<Event>(raw)
                    // Store and reload between events: the state must survive a round trip.
                    val before = race.state.toJson()
                    race = Race.resume(def, RaceState.fromJson(before))
                    val rejection = race.apply(ev)
                    if (ev.type == Event.REFRESH) continue
                    results +=
                        buildJsonObject {
                            put("event_id", ev.id)
                            put("result", if (rejection == null) "accepted" else "rejected")
                            rejection?.let { put("code", it.code) }
                        }
                    if (rejection != null) assertEquals(before, race.state.toJson(), "${ev.id}: a rejected event changed the state")
                }
                val got = snapshot(race, results)
                val want = sc.obj("expected")
                for ((key, value) in want) assertEquals(value.text(), got[key]?.text(), key)
                assertEquals(want.keys, got.keys)
            }
        }
    }

    private val twoStops =
        """
        {"route":{"mode":"linear"},"rules":{"scoring":{"time_limit_seconds":600,"wrong_answer_penalty_seconds":0}},
         "stops":[{"id":"a","location":{"lat":0,"lng":0},"challenge":{"type":"vision_photo","max_attempts":9,
           "fallback_challenge":{"type":"photo","max_attempts":1}}},{"id":"b","location":{"lat":0,"lng":0},"challenge":{"type":"question"}}]}
        """.trimIndent()

    @Test
    fun edges() {
        assertThrows(SerializationException::class.java) { MapDefinition.parse("{") }
        assertThrows(SerializationException::class.java) { RaceState.fromJson("[") }
        val def = MapDefinition.parse(twoStops)
        assertThrows(IllegalArgumentException::class.java) { Race.resume(def, RaceState.fromJson("""{"stops":[]}""")) }

        val race = Race.start(def, listOf("u1"))
        assertEquals(600_000, race.timeLimitMs)
        assertFalse(race.state.finished)
        assertFalse(race.finishable)
        assertEquals(listOf(StopState.VISIBLE, StopState.LOCKED), race.state.stops.map { it.state })

        val here = Fix()
        val steps =
            listOf(
                Event(type = "teleport", stopId = "a") to Rejection.INVALID_PAYLOAD,
                Event(type = Event.STOP_UNLOCKED, stopId = "nowhere") to Rejection.UNKNOWN_STOP,
                Event(type = Event.STOP_UNLOCKED, stopId = "b", method = "geofence", fix = here) to Rejection.OUT_OF_ORDER,
                Event(type = Event.STOP_UNLOCKED, stopId = "a", method = "wormhole", fix = here) to Rejection.INVALID_PAYLOAD,
                Event(type = Event.STOP_UNLOCKED, stopId = "a", method = "geofence") to Rejection.INVALID_PAYLOAD,
                Event(type = Event.CHALLENGE_ATTEMPT, stopId = "a", user = "u1", mediaId = "m") to Rejection.STOP_LOCKED,
                Event(type = Event.STOP_UNLOCKED, stopId = "a", method = "geofence", fix = here, user = "u1") to null,
                // The unknown challenge type plays its fallback: a photo with one attempt.
                Event(type = Event.CHALLENGE_ATTEMPT, stopId = "a", user = "u1") to Rejection.INVALID_PAYLOAD,
                Event(type = Event.CHALLENGE_ATTEMPT, stopId = "a", user = "u1", mediaId = "m", correct = true) to null,
                Event(type = Event.CHALLENGE_ATTEMPT, stopId = "a", user = "u1", mediaId = "m") to Rejection.OUT_OF_ORDER,
                Event(type = Event.STOP_UNLOCKED, stopId = "a", method = "geofence", fix = here, user = "u1") to null,
                Event(type = Event.MOVEMENT_WARNING_ACK) to null,
                Event(type = Event.RACE_FINISHED) to Rejection.OUT_OF_ORDER,
                Event(type = Event.STOP_UNLOCKED, stopId = "b", method = "geofence", fix = here, user = "u1") to null,
                Event(type = Event.REFRESH) to null,
                // A zero penalty is not recorded.
                Event(type = Event.CHALLENGE_ATTEMPT, stopId = "b", user = "u1") to null,
                Event(type = Event.STOP_SKIPPED, stopId = "b", user = "u1") to null,
                Event(type = Event.RACE_FINISHED, monotonicMs = 600_001) to Rejection.AFTER_FINISH,
                Event(type = Event.RACE_FINISHED, monotonicMs = 599_999) to null,
                Event(type = Event.MOVEMENT_WARNING_ACK) to Rejection.AFTER_FINISH
            )
        steps.forEachIndexed { i, (ev, want) -> assertEquals(want, race.apply(ev), "step $i") }
        assertEquals(listOf("skip"), race.state.penalties.map { it.reason })
        assertEquals(1, race.state.stops[1].attempts)
        assertEquals(599, race.state.rawSeconds)
        assertEquals(1199, race.state.adjustedSeconds)
    }

    @Test
    fun `attempts run out`() {
        val def = MapDefinition.parse(twoStops.replace("vision_photo", "photo").replace("\"max_attempts\":9", "\"max_attempts\":2"))
        val race = Race.start(def, listOf("u1"))
        val attempt = Event(type = Event.CHALLENGE_ATTEMPT, stopId = "a", user = "u1", mediaId = "m", correct = false)
        assertNull(race.apply(Event(type = Event.STOP_UNLOCKED, stopId = "a", method = "geofence", fix = Fix(), user = "u1")))
        assertNull(race.apply(attempt))
        assertNull(race.apply(attempt))
        assertEquals(Rejection.ATTEMPTS_EXHAUSTED, race.apply(attempt))
        assertEquals(2, race.state.stops[0].attempts)
    }

    @Test
    fun `geofence check for the map screen`() {
        val def =
            MapDefinition.parse(
                """
                {"rules":{"verification":{"geofence_radius_m":50}},"stops":[
                  {"id":"pin","location":{"lat":40.75272,"lng":-73.97722}},
                  {"id":"box","location":{"lat":40.7739,"lng":-73.9708},"geofence":{"shape":"polygon","polygon":[
                    {"lat":40.7745,"lng":-73.9716},{"lat":40.7745,"lng":-73.97},{"lat":40.7733,"lng":-73.97},
                    {"lat":40.7733,"lng":-73.9716},{"lat":40.7745,"lng":-73.9716}]}}]}
                """.trimIndent()
            )
        val race = Race.start(def, listOf("u1"))
        assertTrue(race.insideGeofence("pin", Fix(40.75272, -73.97722, 5.0)))
        assertFalse(race.insideGeofence("pin", Fix(40.7545, -73.97722, 5.0)))
        assertTrue(race.insideGeofence("box", Fix(40.7739, -73.9708, 10.0)))
        assertFalse(race.insideGeofence("box", Fix(40.78, -73.9708, 10.0)))
        assertFalse(race.insideGeofence("nowhere", Fix()))
    }

    @Test
    fun splits() {
        val state =
            RaceState(
                stops =
                listOf(
                    StopProgress("a", StopState.COMPLETED, completedMs = 300_500),
                    StopProgress("b", StopState.SKIPPED),
                    StopProgress("c", StopState.COMPLETED, completedMs = 90_000),
                    StopProgress("d", StopState.UNLOCKED)
                )
            )
        assertEquals(listOf(Split("c", 90, 90), Split("a", 300, 210)), state.splits())
        assertEquals(emptyList<Split>(), RaceState().splits())
    }
}
