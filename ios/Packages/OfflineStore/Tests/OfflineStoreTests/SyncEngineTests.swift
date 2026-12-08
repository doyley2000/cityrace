import Foundation
import Testing

@testable import OfflineStore

@Suite struct SyncEngineTests {
    let database: OfflineDatabase
    let outbox: GRDBOutbox
    let race = UUID()
    let device = UUID()

    init() throws {
        database = try OfflineDatabase.inMemory()
        outbox = GRDBOutbox(database: database)
    }

    private func engine(_ transport: ScriptedTransport, eventBatch: Int = 500, breadcrumbBatch: Int = 2000)
        -> SyncEngine
    {
        SyncEngine(
            database: database, transport: transport, deviceID: device, eventBatch: eventBatch,
            breadcrumbBatch: breadcrumbBatch)
    }

    private func queue(_ count: Int) async throws -> [OutboxEvent] {
        var events: [OutboxEvent] = []
        for i in 0..<count {
            let e = event(race, ms: Int64(i + 1) * 1_000)
            try await outbox.append(e)
            events.append(e)
        }
        return events
    }

    @Test func drainsTheOutboxInBatchesOldestFirst() async throws {
        let events = try await queue(5)
        let transport = ScriptedTransport(acceptEverything)
        let summary = try await engine(transport, eventBatch: 2).drain(raceID: race)

        #expect(summary.synced == 5)
        #expect(summary.rejected.isEmpty)
        #expect(String(decoding: try #require(summary.race), as: UTF8.self) == #"{"status":"in_progress"}"#)
        let requests = await transport.requests
        #expect(requests.map { eventIDs($0).count } == [2, 2, 1])
        #expect(requests.flatMap(eventIDs) == events.map { $0.id.uuidString.lowercased() })
        #expect(try await outbox.pendingCount(raceID: race) == 0)
    }

    @Test func theRequestIsASyncRequest() async throws {
        _ = try await queue(1)
        let transport = ScriptedTransport(acceptEverything)
        _ = try await engine(transport).drain(raceID: race)

        let request = try #require(await transport.requests.first)
        #expect(request["device_id"].string == device.uuidString.lowercased())
        #expect(UUID(uuidString: request["batch_id"].string) != nil)
        // The event is the stored payload, untouched: integers are still integers.
        let sent = try #require(request["events"].items.first)
        #expect(sent["type"] == .string("hint_used"))
        #expect(sent["monotonic_ms"] == .int(1_000))
        #expect(sent["hint_index"] == .int(0))
        #expect(request["breadcrumbs"] == .null)
    }

    @Test func nothingToSendMeansNoRequest() async throws {
        let transport = ScriptedTransport(acceptEverything)
        let summary = try await engine(transport).drain(raceID: race)
        #expect(summary == SyncSummary())
        #expect(await transport.requests.isEmpty)
    }

    @Test func duplicatesCountAsSyncedAndRejectionsAreFinal() async throws {
        let events = try await queue(3)
        let ids = events.map { $0.id.uuidString.lowercased() }
        let transport = ScriptedTransport { _ in
            """
            {"accepted_event_ids":["\(ids[0])"],"duplicate_event_ids":["\(ids[1])"],
             "rejected":[{"event_id":"\(ids[2])","code":"stop_locked","message":"Unlock the stop first."}],"race":{}}
            """
        }
        let summary = try await engine(transport).drain(raceID: race)

        #expect(summary.synced == 2)
        #expect(summary.rejected == [RejectedEvent(id: events[2].id, code: "stop_locked")])
        #expect(try await outbox.rejected(raceID: race) == summary.rejected)
        // Everything is settled, so a second drain sends nothing.
        _ = try await engine(transport).drain(raceID: race)
        #expect(await transport.requests.count == 1)
    }

    @Test func aFailedRequestLosesNothingAndTheRetrySendsTheSameEvents() async throws {
        let events = try await queue(2)
        let transport = ScriptedTransport { _ in throw ScriptedTransport.Offline() }
        await #expect(throws: ScriptedTransport.Offline.self) {
            try await engine(transport).drain(raceID: race)
        }
        #expect(try await outbox.pendingCount(raceID: race) == 2)

        await transport.respond(acceptEverything)
        let summary = try await engine(transport).drain(raceID: race)
        #expect(summary.synced == 2)
        let requests = await transport.requests
        #expect(requests.count == 2)
        #expect(eventIDs(requests[0]) == eventIDs(requests[1]))
        #expect(eventIDs(requests[1]) == events.map { $0.id.uuidString.lowercased() })
        // Each attempt is its own batch.
        #expect(requests[0]["batch_id"] != requests[1]["batch_id"])
    }

    @Test func aServerThatSettlesNothingStopsTheLoop() async throws {
        _ = try await queue(2)
        let transport = ScriptedTransport { _ in
            #"{"accepted_event_ids":[],"duplicate_event_ids":[],"rejected":[],"race":{}}"#
        }
        await #expect(throws: SyncError.noProgress) {
            try await engine(transport).drain(raceID: race)
        }
        #expect(await transport.requests.count == 1)
        #expect(try await outbox.pendingCount(raceID: race) == 2)
    }

    @Test func breadcrumbsRideAlongAndAreSentOnce() async throws {
        _ = try await queue(1)
        for i in 0..<5 {
            let crumb = Breadcrumb(
                t: Int64(i) * 10_000, lat: 40.75 + Double(i) / 1000, lng: -73.97, acc: 8, spd: i == 0 ? nil : 1.5)
            try await database.appendBreadcrumb(crumb, raceID: race)
        }
        try await database.appendBreadcrumb(Breadcrumb(t: 1, lat: 0, lng: 0, acc: 1), raceID: UUID())

        let transport = ScriptedTransport(acceptEverything)
        let summary = try await engine(transport, breadcrumbBatch: 3).drain(raceID: race)

        #expect(summary.breadcrumbs == 5)
        let requests = await transport.requests
        #expect(requests.map { $0["breadcrumbs"].items.count } == [3, 2])
        let first = try #require(requests[0]["breadcrumbs"].items.first)
        #expect(first == .object(["t": .int(0), "lat": .double(40.75), "lng": .double(-73.97), "acc": .int(8)]))
        #expect(requests[0]["breadcrumbs"].items[1]["spd"] == .double(1.5))
        // A whole number is written without a fraction, which the API reads as the same number.
        // The second request carries only breadcrumbs: the one event went with the first.
        #expect(eventIDs(requests[1]).isEmpty)
        #expect(try await database.pendingBreadcrumbCount(raceID: race) == 0)
    }

    @Test func motionSegmentsAreSentOnceEvenWithNoEventWaiting() async throws {
        try await database.appendMotion(
            MotionSegment(tStart: 0, tEnd: 30_000, activity: "walking", confidence: "high"), raceID: race)
        try await database.appendMotion(
            MotionSegment(tStart: 30_000, tEnd: 61_500, activity: "running", confidence: "medium"), raceID: race)
        try await database.appendMotion(
            MotionSegment(tStart: 5, tEnd: 9, activity: "cycling", confidence: "low"), raceID: UUID())

        let transport = ScriptedTransport(acceptEverything)
        let summary = try await engine(transport).drain(raceID: race)

        #expect(summary.motion == 2)
        let requests = await transport.requests
        #expect(requests.count == 1)
        #expect(eventIDs(requests[0]).isEmpty)
        #expect(
            requests[0]["motion"].items == [
                .object([
                    "t_start": .int(0), "t_end": .int(30_000), "activity": .string("walking"),
                    "confidence": .string("high"),
                ]),
                .object([
                    "t_start": .int(30_000), "t_end": .int(61_500), "activity": .string("running"),
                    "confidence": .string("medium"),
                ]),
            ])
        #expect(try await database.pendingMotionCount(raceID: race) == 0)
        // Nothing is left, so nothing is sent again.
        #expect(try await engine(transport).drain(raceID: race).motion == 0)
        #expect(await transport.requests.count == 1)
    }

    @Test func backoffDoublesUpToTheCap() {
        let backoff = Backoff(base: 2, cap: 60)
        #expect((1...7).map { backoff.delay(attempt: $0) } == [2, 4, 8, 16, 32, 60, 60])
        #expect(backoff.delay(attempt: 0) == 2)
        #expect(backoff.delay(attempt: 10_000) == 60)
        #expect(Backoff().delay(attempt: 1) == 2)
    }
}
