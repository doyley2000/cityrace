import CityRaceAPI
import Foundation
import Testing

@testable import AppFlow

/// One connection as the test's server sees it.
final class FakeSocket: RealtimeSocket, @unchecked Sendable {
    let incoming: AsyncStream<String>
    private let feed: AsyncStream<String>.Continuation
    private let lock = NSLock()
    private var frames: [String] = []
    private var code: Int?

    init() {
        (incoming, feed) = AsyncStream.makeStream(of: String.self)
    }

    var sent: [String] { lock.withLock { frames } }

    var types: [String] {
        sent.compactMap { frame in
            guard let range = frame.range(of: #""type":""#) else { return nil }
            return String(frame[range.upperBound...].prefix { $0 != "\"" })
        }
    }

    func closeCode() async -> Int? { lock.withLock { code } }

    func send(_ text: String) async { lock.withLock { frames.append(text) } }

    func close() async { feed.finish() }

    func push(_ type: String, _ payload: String, seq: Int? = nil) {
        let sequence = seq.map { "\"seq\":\($0)," } ?? ""
        feed.yield(#"{"v":1,"type":"\#(type)","id":"x","ts":"2026-12-08T12:00:00Z",\#(sequence)"payload":\#(payload)}"#)
    }

    func welcome() {
        push(
            "session.welcome",
            #"{"race_id":"race-1","user_id":"user-me","server_time":"2026-12-08T12:00:00Z","#
                + #""heartbeat_interval_seconds":25,"pin_min_interval_seconds":5,"seq":0}"#
        )
    }

    func drop(code: Int? = nil) {
        lock.withLock { self.code = code }
        feed.finish()
    }
}

/// Hands out tickets and sockets, and remembers what was asked of it.
actor TeamServer: HTTPTransport, RealtimeConnector {
    var sockets: [FakeSocket] = []
    var urls: [String] = []
    var pauses: [Int] = []
    var changes = 0
    var offline = false
    var ticketStatus = 201

    func set(_ change: @Sendable (isolated TeamServer) -> Void) { change(self) }

    func paused(_ ms: Int) { pauses.append(ms) }

    func changed() { changes += 1 }

    func send(_ request: HTTPRequest) async throws -> HTTPResponse {
        if offline { throw URLError(.notConnectedToInternet) }
        if ticketStatus != 201 {
            let problem =
                #"{"type":"about:blank","title":"Conflict","status":\#(ticketStatus),"code":"race_not_active"}"#
            return HTTPResponse(status: ticketStatus, body: Data(problem.utf8))
        }
        let ticket =
            #"{"ticket":"t\#(urls.count)","url":"ws://api.test/v1/realtime?ticket=t\#(urls.count)","#
            + #""expires_at":"2026-12-08T12:00:00Z"}"#
        return HTTPResponse(status: 201, body: Data(ticket.utf8))
    }

    func connect(url: URL) async throws -> any RealtimeSocket {
        urls.append(url.absoluteString)
        let socket = FakeSocket()
        sockets.append(socket)
        return socket
    }
}

@MainActor
struct TeamHarness {
    nonisolated static let start = Date(timeIntervalSince1970: 1_796_731_200)  // 2026-12-08T12:00:00Z
    static let names = ["user-me": "Me", "user-sam": "Sam"]
    static let samPin = #"{"lat":40.7531,"lng":-73.9817,"accuracy_m":10,"captured_at":"2026-12-08T12:00:00Z"}"#

    let server = TeamServer()
    let choice = MemorySharingChoice()
    let link: TeamLink

    init() throws {
        let session = try CityRaceJSON.decoder().decode(AuthTokens.self, from: Data(FakeServer.session.utf8))
        let server = server
        let client = CityRaceClient(
            transport: server, baseURL: URL(string: "http://api.test")!, tokens: InMemoryTokenStore(session),
            now: { TeamHarness.start })
        link = TeamLink(
            client: client,
            connector: server,
            device: {
                DeviceInfo(deviceID: "0193a5b0-0000-7000-8000-00000000d0d0", platform: "ios", appVersion: "1.0")
            },
            now: { TeamHarness.start },
            newID: { "id" },
            // Timers run a thousand times faster than they say, so the test neither waits nor spins.
            pause: { ms in
                await server.paused(ms)
                try? await Task.sleep(for: .milliseconds(ms / 1000 + 1))
            },
            jitterMs: { 0 },
            choice: choice
        )
    }

    func until(_ what: String, _ condition: () async -> Bool) async throws {
        for _ in 0..<2_000 {
            if await condition() { return }
            try await Task.sleep(for: .milliseconds(2))
        }
        throw TimedOut(what: what)
    }

    struct TimedOut: Error { let what: String }

    func connect() -> Task<Void, Never> {
        let link = link
        let server = server
        return Task {
            await link.run(raceID: "race-1", me: "user-me", names: Self.names) { await server.changed() }
        }
    }

    func socket(_ number: Int) async throws -> FakeSocket {
        try await until("connection \(number) is open") { await server.sockets.count >= number }
        return await server.sockets[number - 1]
    }
}

@MainActor @Test func teammatesAppearWithTheirPinsAndHowFarAwayTheyAre() async throws {
    let harness = try TeamHarness()
    let link = harness.link
    let task = harness.connect()
    let server = try await harness.socket(1)
    #expect(await harness.server.urls == ["ws://api.test/v1/realtime?ticket=t0"])
    try await harness.until("hello is sent") { !server.sent.isEmpty }
    #expect(server.sent[0].contains(#""type":"session.hello""#))
    #expect(server.sent[0].contains(#""race_id":"race-1""#))
    #expect(!server.sent[0].contains("last_seq"))
    // Before the server has said anything, the team is known by name and nobody is online.
    #expect(link.display.teammates == [Teammate(userID: "user-sam", name: "Sam", presence: "offline")])
    #expect(!link.display.connected)

    server.welcome()
    server.push(
        "pin.snapshot",
        #"{"members":[{"user_id":"user-me","presence":"online","pin":null},"#
            + #"{"user_id":"user-sam","presence":"online","pin":\#(TeamHarness.samPin)}]}"#
    )
    try await harness.until("the snapshot is in") { link.display.teammates.first?.pin != nil }
    #expect(link.display.connected)
    #expect(link.display.teammates.map(\.name) == ["Sam"])
    #expect(link.display.teammates.first?.distanceM == nil)

    link.onPosition(Position(lat: 40.75272, lng: -73.97722, accuracyM: 8, capturedAt: TeamHarness.start))
    #expect(link.display.teammates.first?.distanceM == 380)

    server.push(
        "pin.updated",
        #"{"user_id":"user-sam","pin":{"lat":40.75272,"lng":-73.97722,"accuracy_m":10,"#
            + #""captured_at":"2026-12-08T12:01:00Z"}}"#
    )
    try await harness.until("Sam has moved") { link.display.teammates.first?.distanceM == 0 }
    server.push("member.presence", #"{"user_id":"user-sam","presence":"paused"}"#)
    try await harness.until("Sam stopped sharing") { link.display.teammates.first?.presence == "paused" }
    #expect(link.display.teammates.first?.pin == nil)

    task.cancel()
    await task.value
    #expect(link.display == TeamDisplay())
}

@MainActor @Test func thisRacersPositionIsSharedWhenItIsNewAndTheSocketIsKeptAlive() async throws {
    let harness = try TeamHarness()
    harness.link.onPosition(
        Position(lat: 40.75272, lng: -73.97722, accuracyM: 8, capturedAt: TeamHarness.start, speedMps: 1.4))
    let task = harness.connect()
    let server = try await harness.socket(1)
    server.welcome()
    try await harness.until("the first pin is sent") { server.types.contains("pin.update") }
    let pin = try #require(server.sent.first { $0.contains("pin.update") })
    #expect(
        pin.contains(
            #""payload":{"accuracy_m":8,"captured_at":"2026-12-08T12:00:00Z","lat":40.75272,"lng":-73.97722,"speed_mps":1.4}"#
        ))
    try await harness.until("a ping is sent") { server.types.contains("ping") }
    // The same position is not sent twice, however long the racer stands still.
    #expect(server.types.filter { $0 == "pin.update" }.count == 1)
    let pauses = await harness.server.pauses
    #expect(pauses.contains(5_000) && pauses.contains(25_000))

    harness.link.onPosition(
        Position(lat: 40.7531, lng: -73.9817, accuracyM: 8, capturedAt: TeamHarness.start.addingTimeInterval(60)))
    try await harness.until("the new position is sent") { server.types.filter { $0 == "pin.update" }.count == 2 }
    task.cancel()
    await task.value
}

@MainActor @Test func theRacerCanStopSharingAndTheChoiceOutlivesAReconnectAndARestart() async throws {
    let harness = try TeamHarness()
    let link = harness.link
    link.onPosition(Position(lat: 40.75272, lng: -73.97722, accuracyM: 8, capturedAt: TeamHarness.start))
    var task = harness.connect()
    let first = try await harness.socket(1)
    first.welcome()
    try await harness.until("the first pin is sent") { first.types.contains("pin.update") }
    // On every connection the server is told where the switch stands.
    #expect(first.sent.contains { $0.contains("pin.pause") && $0.contains(#""payload":{"paused":false}"#) })
    #expect(link.display.sharing)

    await link.setSharing(false)
    #expect(!link.display.sharing)
    #expect(first.sent.contains { $0.contains(#""payload":{"paused":true}"#) })
    let pinsBefore = first.types.filter { $0 == "pin.update" }.count
    link.onPosition(
        Position(lat: 40.7531, lng: -73.9817, accuracyM: 8, capturedAt: TeamHarness.start.addingTimeInterval(60)))
    var intervals = await harness.server.pauses.filter { $0 == 5_000 }.count
    try await harness.until("a few intervals have passed") {
        await harness.server.pauses.filter { $0 == 5_000 }.count >= intervals + 4
    }
    #expect(first.types.filter { $0 == "pin.update" }.count == pinsBefore)

    // A new connection is told again, and still shares nothing.
    first.drop()
    let second = try await harness.socket(2)
    second.welcome()
    try await harness.until("the pause is repeated") {
        second.sent.contains { $0.contains(#""payload":{"paused":true}"#) }
    }
    intervals = await harness.server.pauses.filter { $0 == 5_000 }.count
    try await harness.until("a few more intervals have passed") {
        await harness.server.pauses.filter { $0 == 5_000 }.count >= intervals + 4
    }
    #expect(!second.types.contains("pin.update"))

    // Switched back on, the position goes out again although the racer has not moved since.
    await link.setSharing(true)
    try await harness.until("sharing resumes") { second.types.contains("pin.update") }
    #expect(second.sent.last { $0.contains("pin.pause") }?.contains(#""paused":false"#) == true)
    task.cancel()
    await task.value

    // No race is running: the switch does nothing and nothing is remembered.
    await link.setSharing(false)
    #expect(!harness.choice.paused(raceID: "race-1"))

    // The app restarts in the same race: the switch is where the racer left it.
    harness.choice.set(raceID: "race-1", paused: true)
    task = harness.connect()
    try await harness.until("the team is shown") { !link.display.teammates.isEmpty }
    #expect(!link.display.sharing)
    task.cancel()
    await task.value
}

@MainActor @Test func aChangeOnTheServerAsksForASyncAndAMovementNoticeIsShown() async throws {
    let harness = try TeamHarness()
    let task = harness.connect()
    let server = try await harness.socket(1)
    server.welcome()
    server.push(
        "team.stop_unlocked", #"{"stop_id":"nypl-lions","unlocked_at":"2026-12-08T12:00:00Z","method":"team_rule"}"#,
        seq: 4)
    try await harness.until("a sync is asked for") { await harness.server.changes == 1 }
    server.push(
        "movement.notice",
        #"{"user_id":"user-sam","activity":"cycling","action":"time_penalty","penalty_seconds":300}"#, seq: 5)
    try await harness.until("the notice is shown") { !harness.link.display.notices.isEmpty }
    #expect(harness.link.display.notices == ["Sam was seen cycling: +300 s."])
    try await harness.until("the penalty is synced") { await harness.server.changes == 2 }
    task.cancel()
    await task.value
}

@MainActor @Test func aDroppedSocketComesBackWithAFreshTicketAndAsksForWhatItMissed() async throws {
    let harness = try TeamHarness()
    let task = harness.connect()
    let first = try await harness.socket(1)
    first.welcome()
    first.push(
        "team.stop_completed", #"{"stop_id":"a","completed_at":"2026-12-08T12:00:00Z","outcome":"passed"}"#, seq: 7)
    try await harness.until("the event is in") { await harness.server.changes == 1 }
    first.drop()

    let second = try await harness.socket(2)
    try await harness.until("hello is sent again") { !second.sent.isEmpty }
    #expect(second.sent[0].contains(#""last_seq":7"#))
    #expect(await harness.server.urls.last == "ws://api.test/v1/realtime?ticket=t1")
    #expect(await harness.server.pauses.contains(1_000))
    task.cancel()
    await task.value
}

@MainActor @Test func withoutAConnectionItKeepsTryingMoreSlowlyEachTime() async throws {
    let harness = try TeamHarness()
    await harness.server.set { $0.offline = true }
    let task = harness.connect()
    try await harness.until("four attempts have failed") { await harness.server.pauses.count >= 4 }
    #expect(await Array(harness.server.pauses.prefix(4)) == [1_000, 2_000, 4_000, 8_000])
    #expect(await harness.server.sockets.isEmpty)
    await harness.server.set { $0.offline = false }
    _ = try await harness.socket(1)
    task.cancel()
    await task.value
    #expect((1...7).map(TeamLink.backoffMs) == [1_000, 2_000, 4_000, 8_000, 16_000, 30_000, 30_000])
}

@MainActor @Test func itStopsWhenTheRaceIsOverOrAnotherDeviceHasTakenOver() async throws {
    let harness = try TeamHarness()
    await harness.server.set { $0.ticketStatus = 409 }
    await harness.link.run(raceID: "race-1", me: "user-me", names: TeamHarness.names) {}
    #expect(await harness.server.sockets.isEmpty)

    await harness.server.set { $0.ticketStatus = 201 }
    let task = harness.connect()
    let server = try await harness.socket(1)
    server.welcome()
    try await harness.until("the welcome is in") { harness.link.display.connected }
    server.drop(code: 4409)
    await task.value
    #expect(await harness.server.sockets.count == 1)
}

@Test func theTeamSectionReadsPlainly() {
    let start = TeamHarness.start
    let now = start.addingTimeInterval(150)
    let pin = Pin(lat: 40.7, lng: -73.9, accuracyM: 10, capturedAt: start)
    func mate(_ presence: String, _ pin: Pin? = nil, _ distance: Int? = nil) -> Teammate {
        Teammate(userID: "s", name: "Sam", presence: presence, pin: pin, distanceM: distance)
    }
    #expect(TeamText.line(mate("online", pin, 120), now: now) == "Sam: 120 m from you, 2 min ago")
    #expect(TeamText.line(mate("offline", pin, 1234), now: now) == "Sam: 1.2 km from you, 2 min ago, offline")
    #expect(TeamText.line(mate("offline"), now: now) == "Sam: offline")
    #expect(TeamText.line(mate("online"), now: now) == "Sam: no position yet")
    #expect(TeamText.line(mate("paused"), now: now) == "Sam: not sharing location")
    #expect(
        TeamText.notice(who: "You", activity: "running", action: "warn", penaltySeconds: nil)
            == "You were seen running. Stay on foot.")
    #expect(
        TeamText.notice(who: "Sam", activity: "automotive", action: "disqualify_leaderboard", penaltySeconds: nil)
            == "Sam was seen automotive. This race will not be on the leaderboard.")
}
