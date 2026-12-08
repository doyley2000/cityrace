import Foundation

/// One player action waiting to be synced (api.yaml `RaceEvent`).
public struct OutboxEvent: Sendable, Equatable, Identifiable {
    /// The idempotency key: syncing the same event twice is harmless.
    public let id: UUID
    public let raceID: UUID
    /// Milliseconds on the device's monotonic clock since the race started (ADR-0003).
    public let monotonicMs: Int64
    /// The event as the API expects it: one JSON object.
    public let payload: Data

    public init(id: UUID, raceID: UUID, monotonicMs: Int64, payload: Data) {
        self.id = id
        self.raceID = raceID
        self.monotonicMs = monotonicMs
        self.payload = payload
    }
}

/// An event the server refused. It is final: the event is never sent again.
public struct RejectedEvent: Sendable, Equatable {
    public let id: UUID
    /// `SyncResponse.rejected[].code`, for example `outside_geofence`.
    public let code: String

    public init(id: UUID, code: String) {
        self.id = id
        self.code = code
    }
}

/// Every player action is written here first and synced later; the UI never waits for the
/// network once a race has started (CLAUDE.md §4).
public protocol Outbox: Sendable {
    /// Stores the event durably before returning. Appending the same event id again is a no-op.
    func append(_ event: OutboxEvent) async throws

    /// The oldest unsynced events of a race, in `(monotonic_ms, event_id)` order.
    func pending(raceID: UUID, limit: Int) async throws -> [OutboxEvent]

    /// Marks events as accepted by the server (or already known to it); they are not sent again.
    func markSynced(_ ids: [UUID]) async throws

    /// Marks events as refused by the server; they are not sent again.
    func markRejected(_ events: [RejectedEvent]) async throws

    /// The refused events of a race, oldest first, so the app can tell the racer why.
    func rejected(raceID: UUID) async throws -> [RejectedEvent]
}
