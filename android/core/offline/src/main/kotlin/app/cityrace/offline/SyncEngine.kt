package app.cityrace.offline

import kotlin.math.min
import kotlin.math.pow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/** Sends one sync batch. The app implements this with its API client; tests script it. */
fun interface SyncTransport {
    /**
     * `POST /v1/races/{raceId}/sync` with [body] (a `SyncRequest`). Returns the body of a 200
     * response (a `SyncResponse`) and throws for anything else; `IOException` means "try again later".
     */
    suspend fun sync(raceId: String, body: String): String
}

/** What one [SyncEngine.drain] achieved. */
data class SyncSummary(
    /** Events the server accepted, including ones it already had. */
    val synced: Int = 0,
    val rejected: List<RejectedEvent> = emptyList(),
    val breadcrumbs: Int = 0,
    val motion: Int = 0,
    /** The server's latest `Race` snapshot (JSON), to reconcile the optimistic state from. Null if nothing was sent. */
    val race: String? = null
)

/** The server answered 200 but did not settle any event of the batch; the engine stops instead of looping. */
class SyncStalledException : Exception("the server settled none of the events it was sent")

/** How long to wait before retrying a failed sync: exponential and capped. */
data class Backoff(val baseSeconds: Double = 2.0, val capSeconds: Double = 300.0) {
    /** The delay before attempt number [attempt] (1 is the first retry). */
    fun delaySeconds(attempt: Int): Double =
        if (attempt <= 1) min(baseSeconds, capSeconds) else min(capSeconds, baseSeconds * 2.0.pow(min(attempt - 1, 30)))
}

/**
 * Drains the outbox to the server: batches of at most 500 events, 2,000 breadcrumbs and 2,000 motion segments, oldest
 * first. Sync is idempotent by `event_id`, so a batch that was sent but whose answer was lost is
 * simply sent again (CLAUDE.md §4). Two callers never send the same batch at once.
 */
class SyncEngine(
    private val outbox: Outbox,
    private val breadcrumbs: BreadcrumbStore,
    private val transport: SyncTransport,
    private val deviceId: String,
    private val newBatchId: () -> String = { java.util.UUID.randomUUID().toString() },
    private val eventBatch: Int = 500,
    private val breadcrumbBatch: Int = 2000,
    private val motion: MotionStore = NoMotion,
    private val motionBatch: Int = 2000
) {
    private val lock = Mutex()

    /**
     * Sends everything that is waiting for a race. Throws what the transport throws; nothing is
     * lost, the next call picks up where this one stopped.
     */
    suspend fun drain(raceId: String): SyncSummary = lock.withLock {
        var summary = SyncSummary()
        while (true) {
            val events = outbox.pending(raceId, eventBatch)
            val crumbs = breadcrumbs.pending(raceId, breadcrumbBatch)
            val segments = motion.pending(raceId, motionBatch)
            if (events.isEmpty() && crumbs.isEmpty() && segments.isEmpty()) break

            val response = Json.parseToJsonElement(transport.sync(raceId, request(events, crumbs, segments))).jsonObject
            val synced = response.ids("accepted_event_ids") + response.ids("duplicate_event_ids")
            val rejected =
                (response["rejected"] as? JsonArray).orEmpty().map {
                    val entry = it.jsonObject
                    RejectedEvent(entry.getValue("event_id").jsonPrimitive.content, entry.getValue("code").jsonPrimitive.content)
                }
            outbox.markSynced(synced)
            outbox.markRejected(rejected)
            crumbs.lastOrNull()?.let { breadcrumbs.markSynced(raceId, it.id) }
            segments.lastOrNull()?.let { motion.markSynced(raceId, it.id) }

            summary =
                SyncSummary(
                    synced = summary.synced + synced.size,
                    rejected = summary.rejected + rejected,
                    breadcrumbs = summary.breadcrumbs + crumbs.size,
                    motion = summary.motion + segments.size,
                    race = (response["race"] as? JsonObject)?.toString() ?: summary.race
                )
            val settled = synced.toSet() + rejected.map { it.eventId }
            if (events.isNotEmpty() && events.none { it.eventId in settled }) throw SyncStalledException()
        }
        summary
    }

    private fun request(events: List<OutboxEvent>, crumbs: List<StoredBreadcrumb>, segments: List<StoredMotion>): String = buildJsonObject {
        put("device_id", deviceId)
        put("batch_id", newBatchId())
        // Each event is the stored payload, untouched.
        putJsonArray("events") { events.forEach { add(Json.parseToJsonElement(it.payload)) } }
        if (crumbs.isNotEmpty()) {
            putJsonArray("breadcrumbs") {
                crumbs.forEach { (_, crumb) ->
                    add(
                        buildJsonObject {
                            put("t", crumb.t)
                            put("lat", crumb.lat)
                            put("lng", crumb.lng)
                            put("acc", crumb.acc)
                            crumb.spd?.let { put("spd", it) }
                        }
                    )
                }
            }
        }
        if (segments.isNotEmpty()) {
            putJsonArray("motion") {
                segments.forEach { (_, segment) ->
                    add(
                        buildJsonObject {
                            put("t_start", segment.tStart)
                            put("t_end", segment.tEnd)
                            put("activity", segment.activity)
                            put("confidence", segment.confidence)
                        }
                    )
                }
            }
        }
    }.toString()

    private fun JsonObject.ids(key: String): List<String> = get(key)?.jsonArray.orEmpty().map { it.jsonPrimitive.content }
}
