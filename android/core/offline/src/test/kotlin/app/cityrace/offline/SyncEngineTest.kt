package app.cityrace.offline

import java.io.IOException
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class SyncEngineTest {
    private val outbox = MemoryOutbox()
    private val breadcrumbs = MemoryBreadcrumbs()
    private val motion = MemoryMotion()
    private val race = "0193a5b0-0000-7000-8000-000000000001"
    private val device = "0193a5b0-0000-7000-8000-00000000d0d0"

    private fun engine(transport: SyncTransport, eventBatch: Int = 500, breadcrumbBatch: Int = 2000) =
        SyncEngine(outbox, breadcrumbs, transport, device, eventBatch = eventBatch, breadcrumbBatch = breadcrumbBatch, motion = motion)

    private suspend fun queue(count: Int): List<OutboxEvent> = (1..count).map { i -> event(race, i * 1000L).also { outbox.append(it) } }

    @Test
    fun `drains the outbox in batches, oldest first`() = runBlocking {
        val events = queue(5)
        val transport = ScriptedTransport(acceptEverything)
        val summary = engine(transport, eventBatch = 2).drain(race)

        assertEquals(5, summary.synced)
        assertTrue(summary.rejected.isEmpty())
        assertEquals("""{"status":"in_progress"}""", summary.race)
        assertEquals(listOf(2, 2, 1), transport.requests.map { eventIds(it).size })
        assertEquals(events.map { it.eventId }, transport.requests.flatMap(::eventIds))
        assertEquals(0, outbox.pendingCount(race))
    }

    @Test
    fun `the request is a SyncRequest`() = runBlocking {
        queue(1)
        val transport = ScriptedTransport(acceptEverything)
        engine(transport).drain(race)

        val request = transport.requests.single()
        assertEquals(device, request.getValue("device_id").jsonPrimitive.content)
        assertTrue(request.getValue("batch_id").jsonPrimitive.content.isNotEmpty())
        // The event is the stored payload, untouched.
        val sent = request.getValue("events").jsonArray.single().jsonObject
        assertEquals("hint_used", sent.getValue("type").jsonPrimitive.content)
        assertEquals(1000L, sent.getValue("monotonic_ms").jsonPrimitive.long)
        assertEquals("1000", sent.getValue("monotonic_ms").toString())
        assertFalse("breadcrumbs" in request)
    }

    @Test
    fun `nothing to send means no request`() = runBlocking {
        val transport = ScriptedTransport(acceptEverything)
        assertEquals(SyncSummary(), engine(transport).drain(race))
        assertTrue(transport.requests.isEmpty())
    }

    @Test
    fun `duplicates count as synced and rejections are final`() = runBlocking {
        val (a, b, c) = queue(3).map { it.eventId }
        val transport =
            ScriptedTransport {
                """
                    {"accepted_event_ids":["$a"],"duplicate_event_ids":["$b"],
                     "rejected":[{"event_id":"$c","code":"stop_locked","message":"Unlock the stop first."}],"race":{}}
                """.trimIndent()
            }
        val summary = engine(transport).drain(race)

        assertEquals(2, summary.synced)
        assertEquals(listOf(RejectedEvent(c, "stop_locked")), summary.rejected)
        assertEquals(summary.rejected, outbox.rejected(race))
        // Everything is settled, so a second drain sends nothing.
        engine(transport).drain(race)
        assertEquals(1, transport.requests.size)
    }

    @Test
    fun `a failed request loses nothing and the retry sends the same events`() = runBlocking {
        val events = queue(2)
        val transport = ScriptedTransport { throw IOException("no signal") }
        assertThrows(IOException::class.java) { runBlocking { engine(transport).drain(race) } }
        assertEquals(2, outbox.pendingCount(race))

        transport.handler = acceptEverything
        assertEquals(2, engine(transport).drain(race).synced)
        assertEquals(2, transport.requests.size)
        assertEquals(eventIds(transport.requests[0]), eventIds(transport.requests[1]))
        assertEquals(events.map { it.eventId }, eventIds(transport.requests[1]))
        // Each attempt is its own batch.
        assertNotEquals(transport.requests[0]["batch_id"], transport.requests[1]["batch_id"])
    }

    @Test
    fun `a server that settles nothing stops the loop`() = runBlocking {
        queue(2)
        val transport = ScriptedTransport { """{"accepted_event_ids":[],"duplicate_event_ids":[],"rejected":[],"race":{}}""" }
        assertThrows(SyncStalledException::class.java) { runBlocking { engine(transport).drain(race) } }
        assertEquals(1, transport.requests.size)
        assertEquals(2, outbox.pendingCount(race))
    }

    @Test
    fun `a response without a race snapshot is fine`() = runBlocking {
        queue(1)
        val transport =
            ScriptedTransport { request ->
                """{"accepted_event_ids":["${eventIds(request).single()}"],"duplicate_event_ids":[],"rejected":[],"race":null}"""
            }
        val summary = engine(transport).drain(race)
        assertEquals(1, summary.synced)
        assertNull(summary.race)
    }

    @Test
    fun `motion segments ride along and are sent once, even with nothing else to send`() = runBlocking {
        motion.append(race, MotionSegment(0, 30_000, "walking", "high"))
        motion.append(race, MotionSegment(30_000, 75_000, "running", "medium"))
        motion.append("another-race", MotionSegment(0, 1, "cycling", "low"))

        val transport = ScriptedTransport(acceptEverything)
        val summary = engine(transport).drain(race)

        assertEquals(2, summary.motion)
        assertEquals(1, transport.requests.size)
        val sent = transport.requests[0].getValue("motion").jsonArray
        assertEquals(
            listOf(
                """{"t_start":0,"t_end":30000,"activity":"walking","confidence":"high"}""",
                """{"t_start":30000,"t_end":75000,"activity":"running","confidence":"medium"}"""
            ),
            sent.map { it.toString() }
        )
        assertTrue(eventIds(transport.requests[0]).isEmpty())
        assertTrue(motion.pending(race, 10).isEmpty())
        assertEquals(1, motion.pending("another-race", 10).size)

        // Nothing new: nothing is sent.
        engine(transport).drain(race)
        assertEquals(1, transport.requests.size)
    }

    @Test
    fun `breadcrumbs ride along and are sent once`() = runBlocking {
        queue(1)
        repeat(5) { i -> breadcrumbs.append(race, Breadcrumb(i * 10_000L, 40.75 + i / 1000.0, -73.97, 8.0, if (i == 0) null else 1.5)) }
        breadcrumbs.append("another-race", Breadcrumb(1, 0.0, 0.0, 1.0))

        val transport = ScriptedTransport(acceptEverything)
        val summary = engine(transport, breadcrumbBatch = 3).drain(race)

        assertEquals(5, summary.breadcrumbs)
        val sent = transport.requests.map { it["breadcrumbs"]?.jsonArray.orEmpty() }
        assertEquals(listOf(3, 2), sent.map { it.size })
        assertEquals("""{"t":0,"lat":40.75,"lng":-73.97,"acc":8.0}""", sent[0][0].toString())
        assertEquals("1.5", sent[0][1].jsonObject.getValue("spd").toString())
        assertEquals(JsonNull, sent[0][0].jsonObject["spd"] ?: JsonNull)
        // The second request carries only breadcrumbs: the one event went with the first.
        assertTrue(eventIds(transport.requests[1]).isEmpty())
        assertEquals(0, breadcrumbs.pendingCount(race))
        assertEquals(1, breadcrumbs.pendingCount("another-race"))
    }

    @Test
    fun `backoff doubles up to the cap`() {
        val backoff = Backoff(baseSeconds = 2.0, capSeconds = 60.0)
        assertEquals(listOf(2.0, 4.0, 8.0, 16.0, 32.0, 60.0, 60.0), (1..7).map(backoff::delaySeconds))
        assertEquals(2.0, backoff.delaySeconds(0))
        assertEquals(60.0, backoff.delaySeconds(10_000))
        assertEquals(2.0, Backoff().delaySeconds(1))
    }
}
