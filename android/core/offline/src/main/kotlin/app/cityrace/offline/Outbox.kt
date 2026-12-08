package app.cityrace.offline

/**
 * Where every player action goes first (CLAUDE.md §4, offline-first). The Room-backed
 * implementation and the WorkManager sync arrive in A3; this is the seam the app codes against.
 */
interface Outbox {
    /** Stores an event durably. Returns once it would survive the process dying. */
    suspend fun enqueue(event: OutboxEvent)

    /** How many events have not been acknowledged by the server yet. */
    suspend fun pendingCount(): Int
}

/** One recorded action. [payload] is the event's JSON exactly as it will be sent. */
data class OutboxEvent(
    val eventId: String,
    val raceId: String,
    val monotonicMs: Long,
    val payload: String,
)
