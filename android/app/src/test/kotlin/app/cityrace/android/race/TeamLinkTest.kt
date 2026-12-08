package app.cityrace.android.race

import app.cityrace.api.AuthTokens
import app.cityrace.api.CityRaceApi
import app.cityrace.api.DeviceInfo
import app.cityrace.api.HttpResponse
import app.cityrace.api.HttpTransport
import app.cityrace.api.MemoryTokenStore
import app.cityrace.api.Pin
import app.cityrace.api.RealtimeConnector
import app.cityrace.api.RealtimeEvent
import app.cityrace.api.RealtimeSocket
import app.cityrace.api.User
import java.io.IOException
import java.time.Instant
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class TeamLinkTest {
    private val start = Instant.parse("2026-12-08T12:00:00Z")
    private val names = mapOf("user-me" to "Me", "user-sam" to "Sam")

    /** One connection as the test's server sees it. */
    private class FakeSocket : RealtimeSocket {
        override val incoming = Channel<String>(Channel.UNLIMITED)

        @Volatile
        override var closeCode: Int? = null
        val sent = CopyOnWriteArrayList<String>()

        override fun send(text: String): Boolean = sent.add(text)

        override fun close() {
            incoming.close()
        }

        fun types(): List<String> = sent.map { it.substringAfter("\"type\":\"").substringBefore('"') }

        fun push(type: String, payload: String, seq: Long? = null) {
            incoming.trySend(
                """{"v":1,"type":"$type","id":"x","ts":"2026-12-08T12:00:00Z",${seq?.let {
                    "\"seq\":$it,"
                }.orEmpty()}"payload":$payload}"""
            )
        }

        fun welcome() = push(
            "session.welcome",
            """{"race_id":"race-1","user_id":"user-me","server_time":"2026-12-08T12:00:00Z","heartbeat_interval_seconds":25,""" +
                """"pin_min_interval_seconds":5,"seq":0}"""
        )

        fun drop(code: Int? = null) {
            closeCode = code
            incoming.close()
        }
    }

    private val sockets = CopyOnWriteArrayList<FakeSocket>()
    private val urls = CopyOnWriteArrayList<String>()
    private val pauses = CopyOnWriteArrayList<Long>()
    private val changes = CopyOnWriteArrayList<String>()

    @Volatile
    private var offline = false

    @Volatile
    private var ticketStatus = 201

    private val transport =
        HttpTransport { request ->
            if (offline) throw IOException("no route to host")
            if (ticketStatus != 201) {
                val problem = """{"type":"about:blank","title":"Conflict","status":$ticketStatus,"code":"race_not_active"}"""
                return@HttpTransport HttpResponse(ticketStatus, body = problem.toByteArray())
            }
            val ticket = """{"ticket":"t${urls.size}","url":"ws://api.test/v1/realtime?ticket=t${urls.size}","expires_at":"$start"}"""
            HttpResponse(201, body = ticket.toByteArray())
        }

    private val api =
        CityRaceApi(
            transport,
            "http://api.test",
            MemoryTokenStore(
                AuthTokens("access", start.plusSeconds(900), "refresh", User("user-me", "Me", roles = listOf("player"), createdAt = start))
            ),
            now = { start }
        )

    private val connector =
        RealtimeConnector { url ->
            urls += url
            FakeSocket().also { sockets += it }
        }

    private var ids = 0
    private val choice = MemorySharingChoice()
    private val link =
        TeamLink(
            api = api,
            connector = connector,
            device = { DeviceInfo("0193a5b0-0000-7000-8000-00000000d0d0", "android", appVersion = "1.0") },
            now = { start },
            newId = { "id-${++ids}" },
            // Timers run a thousand times faster than they say, so the test neither waits nor spins.
            pause = { ms ->
                pauses += ms
                delay(ms / 1000 + 1)
            },
            jitterMs = { 0 },
            choice = choice
        )

    private suspend fun until(what: String, condition: () -> Boolean) = try {
        withTimeout(5_000) { while (!condition()) delay(2) }
    } catch (e: kotlinx.coroutines.TimeoutCancellationException) {
        throw AssertionError("timed out waiting until $what", e)
    }

    private fun CoroutineScope.connect(): Job = launch { link.run("race-1", "user-me", names) { changes += "sync" } }

    private suspend fun socket(number: Int): FakeSocket {
        until("connection $number is open") { sockets.size >= number }
        return sockets[number - 1]
    }

    private val samPin = """{"lat":40.7531,"lng":-73.9817,"accuracy_m":10,"captured_at":"2026-12-08T12:00:00Z"}"""

    @Test
    fun `teammates appear with their pins and how far away they are`() = runBlocking(Dispatchers.Default) {
        val job = connect()
        val server = socket(1)
        assertEquals("ws://api.test/v1/realtime?ticket=t0", urls.single())
        until("hello is sent") { server.sent.isNotEmpty() }
        assertTrue(server.sent[0].contains(""""type":"session.hello""""))
        assertTrue(server.sent[0].contains(""""race_id":"race-1""""))
        assertFalse(server.sent[0].contains("last_seq"))
        // Before the server has said anything, the team is known by name and nobody is online.
        assertEquals(listOf(Teammate("user-sam", "Sam", "offline")), link.state.value.teammates)
        assertFalse(link.state.value.connected)

        server.welcome()
        server.push(
            "pin.snapshot",
            """{"members":[{"user_id":"user-me","presence":"online","pin":null},{"user_id":"user-sam","presence":"online","pin":$samPin}]}"""
        )
        until("the snapshot is in") { link.state.value.teammates.firstOrNull()?.pin != null }
        assertTrue(link.state.value.connected)
        val sam = link.state.value.teammates.single()
        assertEquals("Sam", sam.name)
        assertNull(sam.distanceM)

        link.onPosition(Position(40.75272, -73.97722, 8.0, start))
        assertEquals(380, link.state.value.teammates.single().distanceM)

        server.push(
            "pin.updated",
            """{"user_id":"user-sam","pin":{"lat":40.75272,"lng":-73.97722,"accuracy_m":10,"captured_at":"2026-12-08T12:01:00Z"}}"""
        )
        until("Sam has moved") { link.state.value.teammates.single().distanceM == 0 }
        server.push("member.presence", """{"user_id":"user-sam","presence":"paused"}""")
        until("Sam stopped sharing") { link.state.value.teammates.single().presence == "paused" }
        assertNull(link.state.value.teammates.single().pin)

        job.cancelAndJoin()
        assertEquals(TeamView(), link.state.value)
    }

    @Test
    fun `this racer's position is shared when it is new, and the socket is kept alive`() = runBlocking(Dispatchers.Default) {
        link.onPosition(Position(40.75272, -73.97722, 8.0, start, speedMps = 1.4))
        val job = connect()
        val server = socket(1)
        server.welcome()
        until("the first pin is sent") { "pin.update" in server.types() }
        val pin = server.sent.first { it.contains("pin.update") }
        assertTrue(
            pin.contains(
                """"payload":{"lat":40.75272,"lng":-73.97722,"accuracy_m":8.0,"speed_mps":1.4,"captured_at":"2026-12-08T12:00:00Z"}"""
            )
        )
        until("a ping is sent") { "ping" in server.types() }
        // The same position is not sent twice, however long the racer stands still.
        assertEquals(1, server.types().count { it == "pin.update" })
        assertTrue(5_000L in pauses && 25_000L in pauses)

        link.onPosition(Position(40.7531, -73.9817, 8.0, start.plusSeconds(60)))
        until("the new position is sent") { server.types().count { it == "pin.update" } == 2 }
        job.cancelAndJoin()
    }

    @Test
    fun `the racer can stop sharing, and the choice outlives a reconnect and a restart`() = runBlocking(Dispatchers.Default) {
        link.onPosition(Position(40.75272, -73.97722, 8.0, start))
        val job = connect()
        val first = socket(1)
        first.welcome()
        until("the first pin is sent") { "pin.update" in first.types() }
        // On every connection the server is told where the switch stands.
        assertTrue(first.sent.any { "\"type\":\"pin.pause\"" in it && "\"payload\":{\"paused\":false}" in it })
        assertTrue(link.state.value.sharing)

        link.setSharing(false)
        assertFalse(link.state.value.sharing)
        until("the pause is sent") { first.sent.any { "\"payload\":{\"paused\":true}" in it } }
        val pinsBefore = first.types().count { it == "pin.update" }
        link.onPosition(Position(40.7531, -73.9817, 8.0, start.plusSeconds(60)))
        until("a few intervals have passed") { pauses.count { it == 5_000L } >= pinsBefore + 4 }
        assertEquals(pinsBefore, first.types().count { it == "pin.update" })

        // A new connection is told again, and still shares nothing.
        first.drop()
        val second = socket(2)
        second.welcome()
        until("the pause is repeated") { second.sent.any { "\"payload\":{\"paused\":true}" in it } }
        val quiet = pauses.count { it == 5_000L }
        until("a few more intervals have passed") { pauses.count { it == 5_000L } >= quiet + 4 }
        assertFalse("pin.update" in second.types())

        // Switched back on, the position goes out again although the racer has not moved since.
        link.setSharing(true)
        until("sharing resumes") { "pin.update" in second.types() }
        assertTrue(second.sent.last { "pin.pause" in it }.contains("\"paused\":false"))
        job.cancelAndJoin()

        // The app restarts in the same race: the switch is where the racer left it.
        link.setSharing(false) // no race is running: nothing happens, nothing is remembered
        assertFalse(choice.paused("race-1"))
        choice.set("race-1", true)
        val again = connect()
        until("the team is shown") { link.state.value.teammates.isNotEmpty() }
        assertFalse(link.state.value.sharing)
        again.cancelAndJoin()
    }

    @Test
    fun `a change on the server asks for a sync, and a movement notice is shown`() = runBlocking(Dispatchers.Default) {
        val job = connect()
        val server = socket(1)
        server.welcome()
        server.push("team.stop_unlocked", """{"stop_id":"nypl-lions","unlocked_at":"2026-12-08T12:00:00Z","method":"team_rule"}""", seq = 4)
        until("a sync is asked for") { changes.size == 1 }
        server.push(
            "movement.notice",
            """{"user_id":"user-sam","activity":"cycling","action":"time_penalty","penalty_seconds":300}""",
            seq = 5
        )
        until("the notice is shown") { link.state.value.notices.isNotEmpty() }
        assertEquals(listOf("Sam was seen cycling: +300 s."), link.state.value.notices)
        until("the penalty is synced") { changes.size == 2 }
        job.cancelAndJoin()
    }

    @Test
    fun `a dropped socket comes back with a fresh ticket and asks for what it missed`() = runBlocking(Dispatchers.Default) {
        val job = connect()
        val first = socket(1)
        first.welcome()
        first.push("team.stop_completed", """{"stop_id":"a","completed_at":"2026-12-08T12:00:00Z","outcome":"passed"}""", seq = 7)
        until("the event is in") { changes.size == 1 }
        first.drop()

        val second = socket(2)
        until("hello is sent again") { second.sent.isNotEmpty() }
        assertTrue(second.sent[0].contains(""""last_seq":7"""))
        assertEquals("ws://api.test/v1/realtime?ticket=t1", urls[1])
        assertTrue(1_000L in pauses)
        job.cancelAndJoin()
    }

    @Test
    fun `without a connection it keeps trying, more slowly each time`() = runBlocking(Dispatchers.Default) {
        offline = true
        val job = connect()
        until("four attempts have failed") { pauses.size >= 4 }
        assertEquals(listOf(1_000L, 2_000L, 4_000L, 8_000L), pauses.take(4))
        assertTrue(sockets.isEmpty())
        offline = false
        socket(1)
        job.cancelAndJoin()
        assertEquals(listOf(1_000L, 2_000L, 4_000L, 8_000L, 16_000L, 30_000L, 30_000L), (1..7).map(TeamLink::backoffMs))
    }

    @Test
    fun `it stops when the race is over or another device has taken over`() = runBlocking(Dispatchers.Default) {
        ticketStatus = 409
        withTimeout(5_000) { link.run("race-1", "user-me", names) {} }
        assertTrue(sockets.isEmpty())

        ticketStatus = 201
        val job = connect()
        val server = socket(1)
        server.welcome()
        server.drop(code = 4409)
        withTimeout(5_000) { job.join() }
        assertEquals(1, sockets.size)
    }

    @Test
    fun `the team section reads plainly`() {
        val now = start.plusSeconds(150)
        val pin = Pin(40.7, -73.9, 10.0, capturedAt = start)
        assertEquals("Sam: 120 m from you, 2 min ago", TeamText.line(Teammate("s", "Sam", "online", pin, 120), now))
        assertEquals("Sam: 1.2 km from you, 2 min ago, offline", TeamText.line(Teammate("s", "Sam", "offline", pin, 1234), now))
        assertEquals("Sam: offline", TeamText.line(Teammate("s", "Sam", "offline"), now))
        assertEquals("Sam: no position yet", TeamText.line(Teammate("s", "Sam", "online"), now))
        assertEquals("Sam: not sharing location", TeamText.line(Teammate("s", "Sam", "paused"), now))
        val warn = RealtimeEvent.MovementNotice("s", "running", "warn", null)
        assertEquals("You were seen running. Stay on foot.", TeamText.notice("You", warn))
        val out = RealtimeEvent.MovementNotice("s", "automotive", "disqualify_leaderboard", null)
        assertEquals("Sam was seen automotive. This race will not be on the leaderboard.", TeamText.notice("Sam", out))
    }
}
