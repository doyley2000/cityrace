import CityRaceAPI
import Foundation
import OfflineStore
import RaceEngine
import Testing

@testable import AppFlow

/// A server that accepts every event and has nothing to add about the race.
actor RaceServer: HTTPTransport {
    static let raceID = "0193a5b0-0000-7000-8000-00000000000a"

    var requests: [String] = []
    var offline = false
    var status = "in_progress"

    func set(_ change: @Sendable (isolated RaceServer) -> Void) { change(self) }

    func send(_ request: HTTPRequest) async throws -> HTTPResponse {
        if offline { throw URLError(.notConnectedToInternet) }
        let url = request.url.absoluteString
        let path = url.hasPrefix("http://api.test") ? String(url.dropFirst("http://api.test".count)) : url
        requests.append("\(request.method) \(path)")
        let snapshot = #"{"id":"\#(Self.raceID)","status":"\#(status)","started_at":"2026-12-08T12:00:00Z","stops":[]}"#
        if path.hasSuffix("/sync") {
            let body = try JSONSerialization.jsonObject(with: request.body ?? Data()) as? [String: Any]
            let events = body?["events"] as? [[String: Any]] ?? []
            let ids = events.compactMap { $0["event_id"] as? String }.map { "\"\($0)\"" }.joined(separator: ",")
            return json(#"{"accepted_event_ids":[\#(ids)],"duplicate_event_ids":[],"rejected":[],"race":\#(snapshot)}"#)
        }
        if path == "/v1/races/\(Self.raceID)" { return json(snapshot) }
        if path.hasSuffix("/media") {
            return json(
                #"{"upload_id":"u1","method":"PUT","url":"http://storage.test/photo","#
                    + #""headers":{"Content-Type":"image/jpeg"},"expires_at":"2026-12-08T12:00:00Z"}"#,
                status: 201
            )
        }
        if url == "http://storage.test/photo" { return HTTPResponse(status: 200) }
        return json(#"{"type":"about:blank","title":"Not found","status":404,"code":"not_found"}"#, status: 404)
    }

    private func json(_ body: String, status: Int = 200) -> HTTPResponse {
        HTTPResponse(status: status, headers: ["content-type": "application/json"], body: Data(body.utf8))
    }
}

struct NoAssets: AssetFetcher {
    func fetch(_ url: URL) async throws -> Data { Data() }
}

@MainActor
struct RunnerHarness {
    nonisolated static let start = Date(timeIntervalSince1970: 1_796_731_200)  // 2026-12-08T12:00:00Z

    let server = RaceServer()
    let clock = TestClock()
    let directory: TempDirectory
    let database: OfflineDatabase
    let client: CityRaceClient
    let photos: PhotoUploads
    let runner: RaceRunner
    let race = Racing(
        raceID: RaceServer.raceID, mapID: "midtown", mapVersion: 3, mapTitle: "Midtown to the Park",
        startedAt: RunnerHarness.start, users: ["user-me"])
    let positions: AsyncStream<Position>
    let walk: AsyncStream<Position>.Continuation

    init(installed: Bool = true) async throws {
        directory = try TempDirectory()
        database = try OfflineDatabase.inMemory()
        let session = try CityRaceJSON.decoder().decode(AuthTokens.self, from: Data(FakeServer.session.utf8))
        client = CityRaceClient(
            transport: server, baseURL: URL(string: "http://api.test")!, tokens: InMemoryTokenStore(session),
            now: { RunnerHarness.start })
        let bundles = try BundleStore(
            database: database, assetsDirectory: directory.url.appendingPathComponent("assets"))
        if installed {
            let document = String(decoding: try Contracts.seedBundle(), as: UTF8.self)
            let envelope =
                #"{"map_id":"midtown","version":3,"bundle_sha256":"\#(String(repeating: "ab", count: 32))","#
                + #""assets_expire_at":"2026-12-08T12:00:00Z","document":\#(document),"assets":[]}"#
            try await bundles.install(Data(envelope.utf8), fetcher: NoAssets())
        }
        photos = PhotoUploads(
            directory: directory.url.appendingPathComponent("media"), client: client, transport: server)
        let clock = clock
        clock.now = 1_000
        runner = RaceRunner(
            client: client,
            bundles: bundles,
            database: database,
            sync: SyncEngine(
                database: database, transport: ClientSyncTransport(client: client),
                deviceID: UUID(uuidString: "0193a5b0-0000-7000-8000-00000000d0d0")!),
            photos: photos,
            monotonicMs: { clock.now },
            wallClock: { RunnerHarness.start }
        )
        (positions, walk) = AsyncStream.makeStream(of: Position.self)
    }

    func until(_ what: String, _ condition: () -> Bool) async throws {
        for _ in 0..<1_000 where !condition() {
            try await Task.sleep(for: .milliseconds(5))
        }
        if !condition() { throw TimedOut(what: what) }
    }

    struct TimedOut: Error { let what: String }

    /// Runs the race in the background, walks to the first stop and waits for its challenge.
    func atFirstStop() async throws -> Task<Bool, Never> {
        let runner = runner
        let race = race
        let positions = positions
        let task = Task { await runner.run(race: race, me: "user-me", positions: positions) }
        try await until("the race is on screen") { runner.display != nil }
        let clockStop = Position(lat: 40.75272, lng: -73.97722, accuracyM: 8, capturedAt: Self.start)
        walk.yield(clockStop)
        try await until("the first position is in") { runner.display?.current?.distanceM != nil }
        clock.now += 4_000
        walk.yield(clockStop)
        try await until("the first stop unlocks") { runner.display?.current?.unlocked == true }
        return task
    }
}

@MainActor @Test func anActionIsKeptOnTheDeviceFirstAndSentRightAfter() async throws {
    let harness = try await RunnerHarness()
    let task = try await harness.atFirstStop()
    await harness.runner.answer(text: "4")
    let display = try #require(harness.runner.display)
    #expect(display.stops[0].state == .completed)
    #expect(display.unsynced == 0)
    #expect(await harness.server.requests.contains("POST /v1/races/\(RaceServer.raceID)/sync"))
    #expect(harness.runner.elapsedMs() == 4_000)

    task.cancel()
    #expect(await task.value)
    #expect(harness.runner.display == nil)
}

@MainActor @Test func withoutAConnectionTheRaceGoesOnAndEverythingIsSentLater() async throws {
    let harness = try await RunnerHarness()
    await harness.server.set { $0.offline = true }
    let task = try await harness.atFirstStop()
    await harness.runner.answer(text: "4")
    let display = try #require(harness.runner.display)
    #expect(display.stops[0].state == .completed)
    #expect(display.unsynced == 2)

    await harness.server.set { $0.offline = false }
    await harness.runner.syncNow()
    #expect(harness.runner.display?.unsynced == 0)
    task.cancel()
    _ = await task.value
}

@MainActor @Test func aRaceTheServerEndedClosesOnScreen() async throws {
    let harness = try await RunnerHarness()
    let task = try await harness.atFirstStop()
    await harness.server.set { $0.status = "abandoned" }
    await harness.runner.syncNow()
    #expect(harness.runner.display?.closed == true)
    #expect(harness.runner.display?.current == nil)
    task.cancel()
    _ = await task.value
}

@MainActor @Test func aRaceWhoseBundleIsNotOnTheDeviceDoesNotOpen() async throws {
    let harness = try await RunnerHarness(installed: false)
    #expect(await !harness.runner.run(race: harness.race, me: "user-me", positions: harness.positions))
}

@MainActor @Test func aPhotoWaitsOnTheDeviceUntilTheServerHasIt() async throws {
    let harness = try await RunnerHarness()
    let id = RaceServer.raceID
    let file = try harness.photos.file(raceID: id, stopID: "atlas-rockefeller", mediaID: RaceHarness.photo)
    try Data(repeating: 7, count: 2_000).write(to: file)
    await harness.server.set { $0.offline = true }
    #expect(await harness.photos.upload(raceID: id) == 1)

    await harness.server.set { $0.offline = false }
    #expect(await harness.photos.upload(raceID: id) == 0)
    // Ask where to put it, put it there, and ask again so the server notices it has landed.
    #expect(
        await harness.server.requests == [
            "POST /v1/races/\(id)/media", "PUT http://storage.test/photo", "POST /v1/races/\(id)/media",
        ])
    #expect(harness.photos.waiting(raceID: id).isEmpty)
}
