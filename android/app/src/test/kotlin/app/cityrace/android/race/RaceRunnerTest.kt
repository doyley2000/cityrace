package app.cityrace.android.race

import app.cityrace.android.flow.MemoryBundleRecords
import app.cityrace.android.flow.Screen
import app.cityrace.api.AuthTokens
import app.cityrace.api.CityRaceApi
import app.cityrace.api.HttpResponse
import app.cityrace.api.HttpTransport
import app.cityrace.api.MemoryTokenStore
import app.cityrace.api.User
import app.cityrace.engine.StopState
import app.cityrace.offline.BundleStore
import app.cityrace.offline.SyncEngine
import java.io.File
import java.io.IOException
import java.time.Instant
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir

class RaceRunnerTest {
    @TempDir
    lateinit var dir: File

    private val start = Instant.parse("2026-12-08T12:00:00Z")
    private val document = File(
        System.getProperty("cityrace.contracts") ?: "../../contracts",
        "examples/nyc-midtown-to-the-park.bundle.json"
    ).readText()
    private val race = Screen.Racing("race-1", "midtown", 3, "Midtown to the Park", start, listOf("user-me"))
    private val requests = mutableListOf<String>()
    private val retries = mutableListOf<String>()
    private var offline = false
    private var status = "in_progress"
    private var monotonic = 1_000L
    private val outbox = MemoryOutbox()
    private val positions = MutableSharedFlow<Position>(extraBufferCapacity = 16)

    /** A server that accepts every event and has nothing to add about the race. */
    private val transport =
        HttpTransport { request ->
            if (offline) throw IOException("no route to host")
            val path = request.url.removePrefix("http://api.test")
            requests += "${request.method} $path"
            val snapshot = """{"id":"race-1","status":"$status","started_at":"$start","stops":[]}"""
            when {
                path.endsWith("/sync") -> {
                    val ids = Json.parseToJsonElement(request.body!!.decodeToString()).jsonObject.getValue("events").jsonArray
                        .joinToString(",") { "\"" + it.jsonObject.getValue("event_id").jsonPrimitive.content + "\"" }
                    json("""{"accepted_event_ids":[$ids],"duplicate_event_ids":[],"rejected":[],"race":$snapshot}""")
                }
                path == "/v1/races/race-1" -> json(snapshot)
                path.endsWith("/media") ->
                    json(
                        """{"upload_id":"u1","method":"PUT","url":"http://storage.test/photo","headers":{"Content-Type":"image/jpeg"},"expires_at":"$start"}""",
                        201
                    )
                request.url == "http://storage.test/photo" -> HttpResponse(200)
                else -> HttpResponse(
                    404,
                    body = """{"type":"about:blank","title":"Not found","status":404,"code":"not_found"}""".toByteArray()
                )
            }
        }

    private fun json(body: String, status: Int = 200) =
        HttpResponse(status, mapOf("content-type" to "application/json"), body.toByteArray())

    private val api =
        CityRaceApi(
            transport,
            "http://api.test",
            MemoryTokenStore(
                AuthTokens("access", start.plusSeconds(900), "refresh", User("user-me", "Me", roles = listOf("player"), createdAt = start))
            ),
            now = { start }
        )

    private fun runner(installed: Boolean = true): RaceRunner = runBlocking {
        val bundles = BundleStore(MemoryBundleRecords(), File(dir, "assets"))
        if (installed) {
            val envelope = """{"map_id":"midtown","version":3,"bundle_sha256":"${"ab".repeat(
                32
            )}","assets_expire_at":"$start","document":$document,"assets":[]}"""
            bundles.install(envelope, { ByteArray(0) })
        }
        val crumbs = MemoryBreadcrumbs()
        RaceRunner(
            api = api,
            bundles = bundles,
            stores = RaceStores(outbox, MemoryRaceStates(), crumbs),
            sync = SyncEngine(outbox, crumbs, { raceId, body -> api.sync(raceId, body) }, "device-1"),
            photos = PhotoUploads(File(dir, "media"), api, transport),
            retryLater = { retries += it },
            monotonicMs = { monotonic },
            wallMs = { start.toEpochMilli() }
        )
    }

    private suspend fun until(what: String, condition: () -> Boolean) = try {
        withTimeout(5_000) { while (!condition()) delay(5) }
    } catch (e: kotlinx.coroutines.TimeoutCancellationException) {
        throw AssertionError("timed out waiting until $what", e)
    }

    /** Runs the race in the background, walks to the first stop and waits for its challenge. */
    private suspend fun RaceRunner.atFirstStop(scope: CoroutineScope): Job {
        val job = scope.launch { run(race, "user-me", positions) }
        until("the race is on screen") { view.value != null && positions.subscriptionCount.value > 0 }
        val clock = Position(40.75272, -73.97722, 8.0, start)
        positions.emit(clock)
        until("the first position is in") { view.value?.current?.distanceM != null }
        monotonic += 4_000
        positions.emit(clock)
        until("the first stop unlocks") { view.value?.current?.unlocked == true }
        return job
    }

    @Test
    fun `an action is kept on the device first and sent right after`() = runBlocking(Dispatchers.Default) {
        val runner = runner()
        val job = runner.atFirstStop(this)
        runner.answer(text = "4")
        val view = runner.view.value!!
        assertEquals(StopState.COMPLETED, view.stops[0].state)
        assertEquals(0, view.unsynced)
        assertEquals(0, outbox.pendingCount("race-1"))
        assertTrue("POST /v1/races/race-1/sync" in requests)
        assertTrue(retries.isEmpty())
        assertEquals(4_000, runner.elapsedMs())
        job.cancelAndJoin()
        assertNull(runner.view.value)
    }

    @Test
    fun `without a connection the race goes on and a retry is asked for`() = runBlocking(Dispatchers.Default) {
        val runner = runner()
        offline = true
        val job = runner.atFirstStop(this)
        runner.answer(text = "4")
        val view = runner.view.value!!
        assertEquals(StopState.COMPLETED, view.stops[0].state)
        assertEquals(2, view.unsynced)
        assertTrue("race-1" in retries)

        offline = false
        runner.syncNow()
        until("the outbox is empty") { runner.view.value?.unsynced == 0 }
        job.cancelAndJoin()
    }

    @Test
    fun `a race the server ended closes on screen`() = runBlocking(Dispatchers.Default) {
        val runner = runner()
        val job = runner.atFirstStop(this)
        status = "abandoned"
        runner.syncNow()
        assertTrue(runner.view.value!!.closed)
        assertNull(runner.view.value!!.current)
        job.cancelAndJoin()
    }

    @Test
    fun `a race whose bundle is not on the device does not open`() = runBlocking {
        assertFalse(runner(installed = false).run(race, "user-me", positions))
    }

    @Test
    fun `a photo waits on the device until the server has it`() = runBlocking {
        val photos = PhotoUploads(File(dir, "media"), api, transport)
        photos.fileFor("race-1", "atlas-rockefeller", "0193a5b0-0000-7000-8000-00000000aaaa").writeBytes(ByteArray(2_000) { 7 })
        offline = true
        assertEquals(1, photos.upload("race-1"))

        offline = false
        assertEquals(0, photos.upload("race-1"))
        // Ask where to put it, put it there, and ask again so the server notices it has landed.
        assertEquals(listOf("POST /v1/races/race-1/media", "PUT http://storage.test/photo", "POST /v1/races/race-1/media"), requests)
        assertTrue(photos.waiting("race-1").isEmpty())
    }
}
