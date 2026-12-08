import Foundation
import GRDB

/// The outbox, in SQLite. A write returns only after the event is durable.
public struct GRDBOutbox: Outbox {
    private let database: OfflineDatabase

    public init(database: OfflineDatabase) {
        self.database = database
    }

    public func append(_ event: OutboxEvent) async throws {
        try await database.writer.write { db in
            try db.execute(
                sql: "INSERT OR IGNORE INTO outbox (event_id, race_id, monotonic_ms, payload) VALUES (?, ?, ?, ?)",
                arguments: [key(event.id), key(event.raceID), event.monotonicMs, event.payload])
        }
    }

    public func pending(raceID: UUID, limit: Int) async throws -> [OutboxEvent] {
        let race = key(raceID)
        return try await database.writer.read { db in
            try Row.fetchAll(
                db,
                sql: """
                    SELECT event_id, monotonic_ms, payload FROM outbox
                    WHERE race_id = ? AND status = 'pending' ORDER BY monotonic_ms, event_id LIMIT ?
                    """,
                arguments: [race, limit]
            ).compactMap { row in
                UUID(uuidString: row["event_id"]).map {
                    OutboxEvent(id: $0, raceID: raceID, monotonicMs: row["monotonic_ms"], payload: row["payload"])
                }
            }
        }
    }

    public func markSynced(_ ids: [UUID]) async throws {
        if ids.isEmpty { return }
        let keys = ids.map(key)
        try await database.writer.write { db in
            let marks = keys.map { _ in "?" }.joined(separator: ", ")
            try db.execute(
                sql: "UPDATE outbox SET status = 'synced' WHERE status = 'pending' AND event_id IN (\(marks))",
                arguments: StatementArguments(keys))
        }
    }

    public func markRejected(_ events: [RejectedEvent]) async throws {
        if events.isEmpty { return }
        try await database.writer.write { db in
            for event in events {
                try db.execute(
                    sql:
                        "UPDATE outbox SET status = 'rejected', rejection_code = ? WHERE status = 'pending' AND event_id = ?",
                    arguments: [event.code, key(event.id)])
            }
        }
    }

    public func rejected(raceID: UUID) async throws -> [RejectedEvent] {
        let race = key(raceID)
        return try await database.writer.read { db in
            try Row.fetchAll(
                db,
                sql: """
                    SELECT event_id, rejection_code FROM outbox
                    WHERE race_id = ? AND status = 'rejected' ORDER BY monotonic_ms, event_id
                    """,
                arguments: [race]
            ).compactMap { row in
                UUID(uuidString: row["event_id"]).map { RejectedEvent(id: $0, code: row["rejection_code"] ?? "") }
            }
        }
    }

    /// How many events of a race are still waiting to be synced.
    public func pendingCount(raceID: UUID) async throws -> Int {
        let race = key(raceID)
        return try await database.writer.read { db in
            try Int.fetchOne(
                db, sql: "SELECT COUNT(*) FROM outbox WHERE race_id = ? AND status = 'pending'", arguments: [race]) ?? 0
        }
    }
}
