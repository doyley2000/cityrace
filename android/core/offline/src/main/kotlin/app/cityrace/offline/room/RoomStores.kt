package app.cityrace.offline.room

import app.cityrace.offline.Breadcrumb
import app.cityrace.offline.BreadcrumbStore
import app.cityrace.offline.BundleAsset
import app.cityrace.offline.BundleRecord
import app.cityrace.offline.BundleRecords
import app.cityrace.offline.MotionSegment
import app.cityrace.offline.MotionStore
import app.cityrace.offline.Outbox
import app.cityrace.offline.OutboxEvent
import app.cityrace.offline.RaceStateStore
import app.cityrace.offline.RejectedEvent
import app.cityrace.offline.StoredBreadcrumb
import app.cityrace.offline.StoredMotion

internal class RoomOutbox(private val dao: OutboxDao) : Outbox {
    override suspend fun append(event: OutboxEvent) =
        dao.insert(OutboxEntity(event.eventId.lowercase(), event.raceId.lowercase(), event.monotonicMs, event.payload))

    override suspend fun pending(raceId: String, limit: Int): List<OutboxEvent> =
        dao.pending(raceId.lowercase(), limit).map { OutboxEvent(it.eventId, it.raceId, it.monotonicMs, it.payload) }

    // Chunked to stay far below SQLite's limit on bound variables.
    override suspend fun markSynced(eventIds: List<String>) = eventIds.map { it.lowercase() }.chunked(500).forEach { dao.markSynced(it) }

    override suspend fun markRejected(events: List<RejectedEvent>) = events.forEach { dao.markRejected(it.eventId.lowercase(), it.code) }

    override suspend fun rejected(raceId: String): List<RejectedEvent> =
        dao.rejected(raceId.lowercase()).map { RejectedEvent(it.eventId, it.rejectionCode.orEmpty()) }

    override suspend fun pendingCount(raceId: String): Int = dao.pendingCount(raceId.lowercase())
}

internal class RoomBreadcrumbStore(private val dao: BreadcrumbDao) : BreadcrumbStore {
    override suspend fun append(raceId: String, crumb: Breadcrumb) = dao.insert(
        BreadcrumbEntity(raceId = raceId.lowercase(), t = crumb.t, lat = crumb.lat, lng = crumb.lng, acc = crumb.acc, spd = crumb.spd)
    )

    override suspend fun pending(raceId: String, limit: Int): List<StoredBreadcrumb> =
        dao.pending(raceId.lowercase(), limit).map { StoredBreadcrumb(it.id, Breadcrumb(it.t, it.lat, it.lng, it.acc, it.spd)) }

    override suspend fun markSynced(raceId: String, throughId: Long) = dao.markSynced(raceId.lowercase(), throughId)

    override suspend fun pendingCount(raceId: String): Int = dao.pendingCount(raceId.lowercase())
}

internal class RoomMotionStore(private val dao: MotionDao) : MotionStore {
    override suspend fun append(raceId: String, segment: MotionSegment) =
        dao.insert(MotionEntity(0, raceId.lowercase(), segment.tStart, segment.tEnd, segment.activity, segment.confidence))

    override suspend fun pending(raceId: String, limit: Int): List<StoredMotion> =
        dao.pending(raceId.lowercase(), limit).map { StoredMotion(it.id, MotionSegment(it.tStart, it.tEnd, it.activity, it.confidence)) }

    override suspend fun markSynced(raceId: String, throughId: Long) = dao.markSynced(raceId.lowercase(), throughId)
}

internal class RoomRaceStateStore(private val dao: RaceStateDao) : RaceStateStore {
    override suspend fun save(raceId: String, state: String) = dao.save(RaceStateEntity(raceId.lowercase(), state))

    override suspend fun load(raceId: String): String? = dao.load(raceId.lowercase())

    override suspend fun delete(raceId: String) = dao.delete(raceId.lowercase())
}

internal class RoomBundleRecords(private val dao: BundleDao) : BundleRecords {
    override suspend fun replace(record: BundleRecord, assets: List<BundleAsset>) = dao.replace(
        BundleEntity(record.mapId, record.version, record.bundleSha256, record.document, record.assetsExpireAt),
        assets.map { BundleAssetEntity(record.mapId, record.version, it.id, it.sha256, it.bytes, it.mimeType, it.requiredOffline) }
    )

    override suspend fun find(mapId: String, version: Int): BundleRecord? =
        dao.find(mapId, version)?.let { BundleRecord(it.mapId, it.version, it.bundleSha256, it.document, it.assetsExpireAt) }

    override suspend fun assets(mapId: String, version: Int): List<BundleAsset> =
        dao.assets(mapId, version).map { BundleAsset(it.assetId, it.sha256, it.bytes, it.mimeType, it.requiredOffline) }

    override suspend fun delete(mapId: String, version: Int) = dao.delete(mapId, version)

    override suspend fun allSha256(): Set<String> = dao.allSha256().toSet()
}
