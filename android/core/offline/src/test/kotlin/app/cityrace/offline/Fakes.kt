package app.cityrace.offline

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/** The stores as plain collections, with the same rules as the Room ones (see `RoomStoresTest`). */
class MemoryOutbox : Outbox {
    private data class Row(val event: OutboxEvent, var status: String = "pending", var code: String? = null)

    private val rows = LinkedHashMap<String, Row>()

    override suspend fun append(event: OutboxEvent) {
        rows.putIfAbsent(event.eventId, Row(event))
    }

    private fun ordered(raceId: String, status: String): List<Row> = rows.values
        .filter { it.event.raceId == raceId && it.status == status }
        .sortedWith(compareBy({ it.event.monotonicMs }, { it.event.eventId }))

    override suspend fun pending(raceId: String, limit: Int): List<OutboxEvent> = ordered(raceId, "pending").take(limit).map { it.event }

    override suspend fun markSynced(eventIds: List<String>) = eventIds.forEach { id ->
        rows[id]?.takeIf { it.status == "pending" }?.status =
            "synced"
    }

    override suspend fun markRejected(events: List<RejectedEvent>) = events.forEach { rejected ->
        rows[rejected.eventId]?.takeIf { it.status == "pending" }?.let {
            it.status = "rejected"
            it.code = rejected.code
        }
    }

    override suspend fun rejected(raceId: String): List<RejectedEvent> =
        ordered(raceId, "rejected").map { RejectedEvent(it.event.eventId, it.code.orEmpty()) }

    override suspend fun pendingCount(raceId: String): Int = ordered(raceId, "pending").size
}

class MemoryBreadcrumbs : BreadcrumbStore {
    private data class Row(val id: Long, val raceId: String, val crumb: Breadcrumb, var synced: Boolean = false)

    private val rows = mutableListOf<Row>()

    override suspend fun append(raceId: String, crumb: Breadcrumb) {
        rows += Row(rows.size + 1L, raceId, crumb)
    }

    override suspend fun pending(raceId: String, limit: Int): List<StoredBreadcrumb> =
        rows.filter { it.raceId == raceId && !it.synced }.take(limit).map { StoredBreadcrumb(it.id, it.crumb) }

    override suspend fun markSynced(raceId: String, throughId: Long) = rows.filter { it.raceId == raceId && it.id <= throughId }.forEach {
        it.synced =
            true
    }

    override suspend fun pendingCount(raceId: String): Int = rows.count { it.raceId == raceId && !it.synced }
}

class MemoryMotion : MotionStore {
    private data class Row(val id: Long, val raceId: String, val segment: MotionSegment, var synced: Boolean = false)

    private val rows = mutableListOf<Row>()

    val segments: List<MotionSegment> get() = rows.map { it.segment }

    override suspend fun append(raceId: String, segment: MotionSegment) {
        rows += Row(rows.size + 1L, raceId, segment)
    }

    override suspend fun pending(raceId: String, limit: Int): List<StoredMotion> =
        rows.filter { it.raceId == raceId && !it.synced }.take(limit).map { StoredMotion(it.id, it.segment) }

    override suspend fun markSynced(raceId: String, throughId: Long) {
        rows.filter { it.raceId == raceId && it.id <= throughId }.forEach { it.synced = true }
    }
}

class MemoryBundleRecords : BundleRecords {
    private val bundles = mutableMapOf<Pair<String, Int>, Pair<BundleRecord, List<BundleAsset>>>()

    override suspend fun replace(record: BundleRecord, assets: List<BundleAsset>) {
        bundles[record.mapId to record.version] = record to assets.sortedBy { it.id }
    }

    override suspend fun find(mapId: String, version: Int): BundleRecord? = bundles[mapId to version]?.first

    override suspend fun assets(mapId: String, version: Int): List<BundleAsset> = bundles[mapId to version]?.second.orEmpty()

    override suspend fun delete(mapId: String, version: Int) {
        bundles.remove(mapId to version)
    }

    override suspend fun allSha256(): Set<String> = bundles.values.flatMap { it.second }.map { it.sha256 }.toSet()
}

/** Serves asset bytes by URL and records the downloads. */
class ScriptedFetcher(files: Map<String, ByteArray>) : AssetFetcher {
    val files = files.toMutableMap()
    val fetched = mutableListOf<String>()

    override suspend fun fetch(url: String): ByteArray {
        fetched += url
        return files[url] ?: throw java.io.IOException("404 $url")
    }
}

/** Answers sync requests with a scripted handler and records what was sent. */
class ScriptedTransport(var handler: (JsonObject) -> String) : SyncTransport {
    val requests = mutableListOf<JsonObject>()

    override suspend fun sync(raceId: String, body: String): String {
        val request = Json.parseToJsonElement(body).jsonObject
        requests += request
        return handler(request)
    }
}

/** The ids of the events in a sync request, in the order they were sent. */
fun eventIds(request: JsonObject): List<String> =
    request.getValue("events").jsonArray.map { it.jsonObject.getValue("event_id").jsonPrimitive.content }

/** A server that accepts every event it is sent. */
val acceptEverything: (JsonObject) -> String = { request ->
    val ids = eventIds(request).joinToString(",") { "\"$it\"" }
    """{"accepted_event_ids":[$ids],"duplicate_event_ids":[],"rejected":[],"race":{"status":"in_progress"}}"""
}

fun event(raceId: String, ms: Long, id: String = java.util.UUID.randomUUID().toString(), type: String = "hint_used"): OutboxEvent =
    OutboxEvent(id, raceId, ms, """{"event_id":"$id","type":"$type","monotonic_ms":$ms,"stop_id":"a","hint_index":0}""")
