import Foundation
import Testing

@testable import OfflineStore

@Suite struct OutboxTests {
    let database: OfflineDatabase
    let outbox: GRDBOutbox
    let race = UUID()

    init() throws {
        database = try OfflineDatabase.inMemory()
        outbox = GRDBOutbox(database: database)
    }

    @Test func pendingEventsComeBackOldestFirst() async throws {
        let late = event(race, ms: 9_000)
        let early = event(race, ms: 1_000)
        let other = event(UUID(), ms: 500)
        for e in [late, early, other] { try await outbox.append(e) }

        let pending = try await outbox.pending(raceID: race, limit: 10)
        #expect(pending == [early, late])
        #expect(try await outbox.pending(raceID: race, limit: 1) == [early])
        #expect(try await outbox.pendingCount(raceID: race) == 2)
    }

    @Test func eventsAtTheSameInstantAreOrderedByID() async throws {
        let ids = [UUID(), UUID(), UUID()].sorted { $0.uuidString.lowercased() < $1.uuidString.lowercased() }
        for id in ids.reversed() { try await outbox.append(event(race, ms: 5_000, id: id)) }
        #expect(try await outbox.pending(raceID: race, limit: 10).map(\.id) == ids)
    }

    @Test func appendingTheSameEventTwiceKeepsTheFirst() async throws {
        let id = UUID()
        try await outbox.append(event(race, ms: 1_000, id: id))
        try await outbox.append(event(race, ms: 2_000, id: id))
        let pending = try await outbox.pending(raceID: race, limit: 10)
        #expect(pending.map(\.monotonicMs) == [1_000])
    }

    @Test func syncedAndRejectedEventsAreNotPendingAnyMore() async throws {
        let a = event(race, ms: 1_000)
        let b = event(race, ms: 2_000)
        let c = event(race, ms: 3_000)
        for e in [a, b, c] { try await outbox.append(e) }

        try await outbox.markSynced([a.id])
        try await outbox.markRejected([RejectedEvent(id: b.id, code: "outside_geofence")])
        try await outbox.markSynced([])
        try await outbox.markRejected([])

        #expect(try await outbox.pending(raceID: race, limit: 10) == [c])
        #expect(try await outbox.rejected(raceID: race) == [RejectedEvent(id: b.id, code: "outside_geofence")])
        // A verdict is final: a later answer for the same event does not change it.
        try await outbox.markRejected([RejectedEvent(id: a.id, code: "out_of_order")])
        try await outbox.markSynced([b.id])
        #expect(try await outbox.rejected(raceID: race).map(\.id) == [b.id])
    }

    @Test func theOutboxSurvivesTheAppBeingKilled() async throws {
        let directory = try TempDirectory()
        let path = directory.url.appendingPathComponent("offline.sqlite").path
        let saved = event(race, ms: 1_000)
        do {
            let first = GRDBOutbox(database: try OfflineDatabase(path: path))
            try await first.append(saved)
        }
        let reopened = GRDBOutbox(database: try OfflineDatabase(path: path))
        #expect(try await reopened.pending(raceID: race, limit: 10) == [saved])
    }

    @Test func raceStateIsSavedReplacedAndDeleted() async throws {
        #expect(try await database.raceState(raceID: race) == nil)
        try await database.saveRaceState(Data("one".utf8), raceID: race)
        try await database.saveRaceState(Data("two".utf8), raceID: race)
        #expect(try await database.raceState(raceID: race) == Data("two".utf8))
        #expect(try await database.raceState(raceID: UUID()) == nil)
        try await database.deleteRaceState(raceID: race)
        #expect(try await database.raceState(raceID: race) == nil)
    }
}
