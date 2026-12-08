package app.cityrace.api

import java.io.File
import java.time.Instant
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class RealtimeCodecTest {
    private val at = Instant.parse("2026-12-08T12:00:00Z")
    private val id = "0193a5b0-0000-7000-8000-000000000001"

    private fun example(name: String): String =
        File(System.getProperty("cityrace.contracts") ?: "../../../contracts", "examples/realtime/$name").readText()

    private fun server(type: String, payload: String, seq: Long? = null): String =
        """{"v":1,"type":"$type","id":"$id","ts":"$at",${seq?.let { "\"seq\":$it," }.orEmpty()}"payload":$payload}"""

    @Test
    fun `the contract's snapshot example gives each teammate's presence and pin`() {
        val frame = RealtimeCodec.decode(example("04-pin-snapshot.json"))!!
        assertEquals(41L, frame.seq)
        val members = (frame.event as RealtimeEvent.Snapshot).members
        assertEquals(listOf("Chris", "Sam"), members.map { it.displayName })
        assertEquals(listOf("online", "offline"), members.map { it.presence })
        assertEquals(40.75298, members[0].pin?.lat)
        assertNull(members[1].pin)
    }

    @Test
    fun `team events only say that the race changed, because sync is the source of truth`() {
        val frame = RealtimeCodec.decode(example("03-team-checkin-progress.json"))!!
        assertEquals(RealtimeFrame(42, RealtimeEvent.RaceChanged("team.checkin_progress")), frame)
        val state = server("race.state", """{"race_id":"r","status":"finished","completed_stop_ids":[],"penalty_seconds":0}""", 7)
        assertEquals(RealtimeFrame(7, RealtimeEvent.RaceChanged("race.state")), RealtimeCodec.decode(state))
    }

    @Test
    fun `the server's own frames are read the way it writes them`() {
        val welcome =
            server(
                "session.welcome",
                """{"race_id":"r","team_id":null,"user_id":"u","server_time":"$at","heartbeat_interval_seconds":25,""" +
                    """"pin_min_interval_seconds":5,"seq":3,"replay":"none"}"""
            )
        assertEquals(RealtimeEvent.Welcome(25, 5), RealtimeCodec.decode(welcome)?.event)
        val moved = server("pin.updated", """{"user_id":"u2","pin":{"lat":40.7,"lng":-73.9,"accuracy_m":12,"captured_at":"$at"}}""")
        assertEquals(RealtimeEvent.PinUpdated("u2", Pin(40.7, -73.9, 12.0, capturedAt = at)), RealtimeCodec.decode(moved)?.event)
        val gone = server("member.presence", """{"user_id":"u2","presence":"offline","last_seen_at":"$at"}""")
        assertEquals(RealtimeEvent.Presence("u2", "offline"), RealtimeCodec.decode(gone)?.event)
        val notice = server("movement.notice", """{"user_id":"u2","activity":"cycling","action":"time_penalty","penalty_seconds":300}""")
        assertEquals(RealtimeEvent.MovementNotice("u2", "cycling", "time_penalty", 300), RealtimeCodec.decode(notice)?.event)
        val error = server("error", """{"code":"rate_limited","message":"too fast","retryable":true}""")
        assertEquals(RealtimeEvent.Failure("rate_limited", "too fast"), RealtimeCodec.decode(error)?.event)
    }

    @Test
    fun `frames this build does not know are ignored`() {
        assertNull(RealtimeCodec.decode(server("team.cheer", """{"emoji":"tada"}""")))
        assertNull(RealtimeCodec.decode(server("pong", """{"server_time":"$at"}""")))
        assertNull(RealtimeCodec.decode("not json"))
        assertNull(RealtimeCodec.decode("""{"v":1,"type":"pin.updated","payload":{"user_id":"u2"}}"""))
    }

    @Test
    fun `what the app sends has the shape of the contract's examples`() {
        val device = DeviceInfo("0193a5b0-0000-7000-8000-00000000d0d0", "android", appVersion = "1.0")
        assertEquals(
            """{"v":1,"type":"session.hello","id":"$id","ts":"2026-12-08T12:00:00Z","payload":{"race_id":"race-1","last_seq":41,""" +
                """"client":{"platform":"android","app_version":"1.0","device_id":"0193a5b0-0000-7000-8000-00000000d0d0"}}}""",
            RealtimeCodec.hello(id, at, "race-1", 41, device)
        )
        val keys = { text: String -> Json.parseToJsonElement(text).jsonObject.keys }
        assertEquals(keys(example("01-session-hello.json")) - "ref", keys(RealtimeCodec.hello(id, at, "race-1", null, device)))

        val pin = Pin(40.75301, -73.98155, 22.5, speedMps = 1.3, capturedAt = at)
        assertEquals(
            """{"v":1,"type":"pin.update","id":"$id","ts":"2026-12-08T12:00:00Z","payload":{"lat":40.75301,"lng":-73.98155,""" +
                """"accuracy_m":22.5,"speed_mps":1.3,"captured_at":"2026-12-08T12:00:00Z"}}""",
            RealtimeCodec.pinUpdate(id, at, pin)
        )
        assertEquals("""{"v":1,"type":"ping","id":"$id","ts":"2026-12-08T12:00:00Z","payload":{}}""", RealtimeCodec.ping(id, at))
        assertEquals(
            """{"v":1,"type":"pin.pause","id":"$id","ts":"2026-12-08T12:00:00Z","payload":{"paused":true}}""",
            RealtimeCodec.pinPause(id, at, true)
        )
    }
}
