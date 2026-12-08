package app.cityrace.offline

/**
 * One recorded player action (api.yaml `RaceEvent`). [payload] is the event's JSON object exactly
 * as it will be sent; [eventId] is the idempotency key, so syncing it twice is harmless.
 */
data class OutboxEvent(val eventId: String, val raceId: String, val monotonicMs: Long, val payload: String)

/** An event the server refused. It is final: the event is never sent again. */
data class RejectedEvent(val eventId: String, val code: String)

/**
 * Where every player action goes first (CLAUDE.md §4, offline-first): written here, synced
 * later, so the UI never waits for the network once a race has started.
 */
interface Outbox {
    /** Stores an event durably before returning. Appending the same event id again is a no-op. */
    suspend fun append(event: OutboxEvent)

    /** The oldest unsynced events of a race, in `(monotonic_ms, event_id)` order. */
    suspend fun pending(raceId: String, limit: Int): List<OutboxEvent>

    /** Marks events as accepted by the server (or already known to it); they are not sent again. */
    suspend fun markSynced(eventIds: List<String>)

    /** Marks events as refused by the server; they are not sent again. */
    suspend fun markRejected(events: List<RejectedEvent>)

    /** The refused events of a race, oldest first, so the app can tell the racer why. */
    suspend fun rejected(raceId: String): List<RejectedEvent>

    /** How many events of a race have not been settled by the server yet. */
    suspend fun pendingCount(raceId: String): Int
}

/** One compact GPS sample (api.yaml `Breadcrumb`). [t] is monotonic milliseconds since the race started. */
data class Breadcrumb(val t: Long, val lat: Double, val lng: Double, val acc: Double, val spd: Double? = null)

/** A stored breadcrumb with the id to pass to [BreadcrumbStore.markSynced]. */
data class StoredBreadcrumb(val id: Long, val crumb: Breadcrumb)

/** Movement telemetry waiting to be synced. */
interface BreadcrumbStore {
    suspend fun append(raceId: String, crumb: Breadcrumb)

    /** The oldest unsynced breadcrumbs of a race. */
    suspend fun pending(raceId: String, limit: Int): List<StoredBreadcrumb>

    /** Marks every breadcrumb of a race up to and including [throughId] as synced. */
    suspend fun markSynced(raceId: String, throughId: Long)

    suspend fun pendingCount(raceId: String): Int
}

/**
 * One stretch of one kind of movement, as the phone's own activity recognition saw it (api.yaml
 * `MotionSegment`). Times are monotonic milliseconds since the race started. [activity] is one of
 * the contract's `Activity` values and [confidence] is `low`, `medium` or `high`.
 */
data class MotionSegment(val tStart: Long, val tEnd: Long, val activity: String, val confidence: String)

/** A stored segment with the id to pass to [MotionStore.markSynced]. */
data class StoredMotion(val id: Long, val segment: MotionSegment)

/** Motion segments waiting to be synced. The server judges the map's movement rules from them. */
interface MotionStore {
    suspend fun append(raceId: String, segment: MotionSegment)

    /** The oldest unsynced segments of a race. */
    suspend fun pending(raceId: String, limit: Int): List<StoredMotion>

    /** Marks every segment of a race up to and including [throughId] as synced. */
    suspend fun markSynced(raceId: String, throughId: Long)
}

/** For callers that record no motion: keeps nothing, has nothing to send. */
object NoMotion : MotionStore {
    override suspend fun append(raceId: String, segment: MotionSegment) = Unit

    override suspend fun pending(raceId: String, limit: Int): List<StoredMotion> = emptyList()

    override suspend fun markSynced(raceId: String, throughId: Long) = Unit
}

/** The engine's state per race (an encoded `RaceState`), so a race survives the app being killed. */
interface RaceStateStore {
    suspend fun save(raceId: String, state: String)

    suspend fun load(raceId: String): String?

    suspend fun delete(raceId: String)
}
