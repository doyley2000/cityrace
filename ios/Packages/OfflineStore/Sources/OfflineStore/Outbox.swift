import Foundation

/// One player action waiting to be synced (api.yaml `SyncEvent`).
public struct OutboxEvent: Sendable, Equatable, Identifiable {
    /// The idempotency key: syncing the same event twice is harmless.
    public let id: UUID
    public let raceID: UUID
    /// Milliseconds on the device's monotonic clock since the race started (ADR-0003).
    public let monotonicMs: Int64
    /// The event as the API expects it, JSON encoded.
    public let payload: Data

    public init(id: UUID, raceID: UUID, monotonicMs: Int64, payload: Data) {
        self.id = id
        self.raceID = raceID
        self.monotonicMs = monotonicMs
        self.payload = payload
    }
}

/// Every player action is written here first and synced later; the UI never waits for the
/// network once a race has started (CLAUDE.md §4). The GRDB implementation arrives in I3.
public protocol Outbox: Sendable {
    /// Stores the event durably before returning.
    func append(_ event: OutboxEvent) async throws

    /// The oldest unsynced events of a race, in the order they were recorded.
    func pending(raceID: UUID, limit: Int) async throws -> [OutboxEvent]

    /// Marks events as accepted or rejected by the server; they are not sent again.
    func markSynced(_ ids: [UUID]) async throws
}
