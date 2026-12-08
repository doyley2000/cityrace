package app.cityrace.android.race

import app.cityrace.offline.Breadcrumb
import app.cityrace.offline.BreadcrumbStore
import app.cityrace.offline.MotionSegment
import app.cityrace.offline.MotionStore
import app.cityrace.offline.Outbox
import app.cityrace.offline.OutboxEvent
import app.cityrace.offline.RaceStateStore
import app.cityrace.offline.RejectedEvent
import app.cityrace.offline.StoredBreadcrumb
import app.cityrace.offline.StoredMotion

/** The offline stores as plain collections, enough for the race session's tests. */
class MemoryOutbox : Outbox {
    val events = mutableListOf<OutboxEvent>()
    private val settled = mutableSetOf<String>()

    override suspend fun append(event: OutboxEvent) {
        if (events.none { it.eventId == event.eventId }) events += event
    }

    override suspend fun pending(raceId: String, limit: Int): List<OutboxEvent> =
        events.filter { it.raceId == raceId && it.eventId !in settled }.sortedBy { it.monotonicMs }.take(limit)

    override suspend fun markSynced(eventIds: List<String>) {
        settled += eventIds
    }

    override suspend fun markRejected(events: List<RejectedEvent>) {
        settled += events.map { it.eventId }
    }

    override suspend fun rejected(raceId: String): List<RejectedEvent> = emptyList()

    override suspend fun pendingCount(raceId: String): Int = pending(raceId, Int.MAX_VALUE).size

    suspend fun settleAll() = markSynced(events.map { it.eventId })
}

class MemoryBreadcrumbs : BreadcrumbStore {
    val crumbs = mutableListOf<Breadcrumb>()
    private var synced = 0L

    override suspend fun append(raceId: String, crumb: Breadcrumb) {
        crumbs += crumb
    }

    override suspend fun pending(raceId: String, limit: Int): List<StoredBreadcrumb> =
        crumbs.mapIndexed { i, crumb -> StoredBreadcrumb(i + 1L, crumb) }.filter { it.id > synced }.take(limit)

    override suspend fun markSynced(raceId: String, throughId: Long) {
        synced = maxOf(synced, throughId)
    }

    override suspend fun pendingCount(raceId: String): Int = pending(raceId, Int.MAX_VALUE).size
}

class MemoryRaceStates : RaceStateStore {
    val saved = mutableMapOf<String, String>()

    override suspend fun save(raceId: String, state: String) {
        saved[raceId] = state
    }

    override suspend fun load(raceId: String): String? = saved[raceId]

    override suspend fun delete(raceId: String) {
        saved.remove(raceId)
    }
}

class MemoryMotion : MotionStore {
    val segments = mutableListOf<MotionSegment>()
    private var synced = 0

    override suspend fun append(raceId: String, segment: MotionSegment) {
        segments += segment
    }

    override suspend fun pending(raceId: String, limit: Int): List<StoredMotion> =
        segments.drop(synced).take(limit).mapIndexed { index, segment -> StoredMotion(synced + index + 1L, segment) }

    override suspend fun markSynced(raceId: String, throughId: Long) {
        synced = maxOf(synced, throughId.toInt())
    }
}
