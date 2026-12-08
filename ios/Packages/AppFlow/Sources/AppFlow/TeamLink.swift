import CityRaceAPI
import Foundation
import Observation
import RaceEngine

/// One teammate on the race screen. `pin` is where they last were, when they are sharing it.
public struct Teammate: Sendable, Equatable, Identifiable {
    public var id: String { userID }
    public var userID: String
    public var name: String
    /// `online`, `stale`, `offline`, `paused` or `inactive`.
    public var presence: String
    public var pin: Pin?
    /// Meters from this racer's last position to the teammate's pin, when both are known.
    public var distanceM: Int?

    public init(userID: String, name: String, presence: String, pin: Pin? = nil, distanceM: Int? = nil) {
        self.userID = userID
        self.name = name
        self.presence = presence
        self.pin = pin
        self.distanceM = distanceM
    }
}

/// What the race screen shows about the team.
public struct TeamDisplay: Sendable, Equatable {
    /// The socket is open; without it teammates' pins are simply old.
    public var connected = false
    public var teammates: [Teammate] = []
    /// Movement rules that fired during this race, newest last.
    public var notices: [String] = []
    /// This racer lets the team see where they are. Their own switch.
    public var sharing = true

    public init(connected: Bool = false, teammates: [Teammate] = [], notices: [String] = [], sharing: Bool = true) {
        self.connected = connected
        self.teammates = teammates
        self.notices = notices
        self.sharing = sharing
    }
}

/// Remembers that the racer stopped sharing their position in a race, so that restarting the app
/// does not quietly share it again.
public protocol SharingChoice: Sendable {
    func paused(raceID: String) -> Bool
    func set(raceID: String, paused: Bool)
}

/// A `SharingChoice` that forgets when the process ends, for tests and previews.
public final class MemorySharingChoice: SharingChoice, @unchecked Sendable {
    private let lock = NSLock()
    private var races: Set<String> = []

    public init() {}

    public func paused(raceID: String) -> Bool { lock.withLock { races.contains(raceID) } }

    public func set(raceID: String, paused: Bool) {
        lock.withLock {
            if paused { races.insert(raceID) } else { races.remove(raceID) }
        }
    }
}

/// Live pins between teammates over the socket of `contracts/realtime.json`. Best-effort by design
/// (CLAUDE.md §4): nothing durable travels here. When the server says the race changed, the caller
/// syncs to read what; when the socket is down, the race goes on and this reconnects on its own.
@MainActor
@Observable
public final class TeamLink {
    public private(set) var display = TeamDisplay()

    private let client: CityRaceClient
    private let connector: any RealtimeConnector
    private let device: @Sendable () -> DeviceInfo
    private let now: @Sendable () -> Date
    private let newID: @Sendable () -> String
    private let pause: @Sendable (Int) async -> Void
    private let jitterMs: @Sendable () -> Int
    private let choice: any SharingChoice

    private var position: Position?
    private var lastSeq: Int?
    /// The race being served, and its socket once the server has welcomed us.
    private var race: String?
    private var live: (any RealtimeSocket)?
    private var paused = false
    /// The last position the team was sent.
    private var shared: Position?

    /// - Parameter pause: waits that many milliseconds; tests make it faster.
    public init(
        client: CityRaceClient,
        connector: any RealtimeConnector,
        device: @escaping @Sendable () -> DeviceInfo,
        now: @escaping @Sendable () -> Date = { Date() },
        newID: @escaping @Sendable () -> String = { UUIDv7.next().uuidString.lowercased() },
        pause: @escaping @Sendable (Int) async -> Void = { try? await Task.sleep(for: .milliseconds($0)) },
        jitterMs: @escaping @Sendable () -> Int = { Int.random(in: 0..<500) },
        choice: any SharingChoice = MemorySharingChoice()
    ) {
        self.client = client
        self.connector = connector
        self.device = device
        self.now = now
        self.newID = newID
        self.pause = pause
        self.jitterMs = jitterMs
        self.choice = choice
    }

    /// The racer's switch: let the team see where they are, or not. Off, no position leaves this
    /// phone for the team and the server forgets the last one. The race itself is not affected:
    /// check-ins and the route the map's rules ask for are still recorded.
    public func setSharing(_ on: Bool) async {
        guard let raceID = race else { return }
        paused = !on
        choice.set(raceID: raceID, paused: !on)
        display.sharing = on
        // The server dropped the last pin with the pause, so the next one is sent even if nobody moved.
        if on { shared = nil }
        await live?.send(RealtimeCodec.pinPause(id: newID(), at: now(), paused: !on))
    }

    /// This racer moved: the next pin carries it, and the distances to teammates follow.
    public func onPosition(_ latest: Position) {
        position = latest
        for index in display.teammates.indices {
            display.teammates[index].distanceM = distance(to: display.teammates[index].pin)
        }
    }

    /// Keeps the team connected for the race `raceID` until the task is cancelled, or until the server
    /// says there is nothing to connect to (the race is over, or another device took over). `names`
    /// are the teammates' display names by user id; `onRaceChanged` is called when a sync is due.
    public func run(
        raceID: String, me: String, names: [String: String],
        onRaceChanged: @escaping @MainActor @Sendable () async -> Void
    ) async {
        lastSeq = nil
        paused = choice.paused(raceID: raceID)
        race = raceID
        display = TeamDisplay(
            teammates: names.filter { $0.key != me }.sorted { $0.value < $1.value }.map {
                Teammate(userID: $0.key, name: $0.value, presence: "offline")
            },
            sharing: !paused)
        defer {
            race = nil
            display = TeamDisplay()
        }
        var failures = 0
        while !Task.isCancelled {
            switch await open(raceID) {
            case .never:
                return
            case .later:
                break
            case .socket(let socket):
                let welcomed = await serve(socket, raceID: raceID, me: me, names: names, onRaceChanged: onRaceChanged)
                display.connected = false
                if welcomed { failures = 0 }
                if let code = await socket.closeCode(), Self.finalCloseCodes.contains(code) { return }
            }
            if Task.isCancelled { return }
            failures += 1
            await pause(Self.backoffMs(failures) + jitterMs())
        }
    }

    private enum Opened {
        case socket(any RealtimeSocket)
        case later
        /// There is no point in trying again.
        case never
    }

    private func open(_ raceID: String) async -> Opened {
        do {
            let ticket = try await client.realtimeTicket(raceID: raceID)
            guard let url = URL(string: ticket.url) else { return .later }
            return .socket(try await connector.connect(url: url))
        } catch APIError.problem(let problem) {
            // 409 race_not_active, 403, 404: the race is over or not ours. Server trouble passes.
            return problem.isRetryable ? .later : .never
        } catch APIError.signedOut {
            return .never
        } catch {
            return .later
        }
    }

    /// Talks on one open socket until it ends. True when the server welcomed us, so the next failure
    /// starts the backoff afresh.
    private func serve(
        _ socket: any RealtimeSocket,
        raceID: String,
        me: String,
        names: [String: String],
        onRaceChanged: @escaping @MainActor @Sendable () async -> Void
    ) async -> Bool {
        var welcomed = false
        var timers: [Task<Void, Never>] = []
        await socket.send(
            RealtimeCodec.hello(id: newID(), at: now(), raceID: raceID, lastSeq: lastSeq, device: device()))
        for await text in socket.incoming {
            guard let frame = RealtimeCodec.decode(text) else { continue }
            if let seq = frame.seq { lastSeq = max(lastSeq ?? seq, seq) }
            switch frame.event {
            case .welcome(let heartbeatSeconds, let pinMinIntervalSeconds):
                welcomed = true
                display.connected = true
                // The server may remember another answer from before; this phone's switch is the truth.
                await socket.send(RealtimeCodec.pinPause(id: newID(), at: now(), paused: paused))
                live = socket
                for timer in timers { timer.cancel() }
                timers = [
                    Task { [weak self] in await self?.keepAlive(socket, everySeconds: heartbeatSeconds) },
                    Task { [weak self] in await self?.sharePins(socket, everySeconds: pinMinIntervalSeconds) },
                ]
            case .snapshot(let members):
                display.teammates = members.filter { $0.userID != me }.map {
                    Teammate(
                        userID: $0.userID,
                        name: $0.displayName ?? names[$0.userID] ?? "Teammate",
                        presence: $0.presence,
                        pin: $0.pin,
                        distanceM: distance(to: $0.pin)
                    )
                }
            case .pinUpdated(let userID, let pin):
                update(userID) {
                    $0.pin = pin
                    $0.presence = "online"
                    $0.distanceM = self.distance(to: pin)
                }
            case .presence(let userID, let presence):
                update(userID) {
                    $0.presence = presence
                    // A racer who stops sharing takes their last pin with them.
                    if presence == "paused" {
                        $0.pin = nil
                        $0.distanceM = nil
                    }
                }
            case .raceChanged:
                Task { await onRaceChanged() }
            case .movementNotice(let userID, let activity, let action, let penaltySeconds):
                let who = userID == me ? "You" : names[userID] ?? "A teammate"
                let notice = TeamText.notice(
                    who: who, activity: activity, action: action, penaltySeconds: penaltySeconds)
                display.notices = Array((display.notices + [notice]).suffix(5))
                Task { await onRaceChanged() }
            case .failure:
                break  // rate_limited and the like: the next pin is simply later
            }
        }
        live = nil
        for timer in timers { timer.cancel() }
        await socket.close()
        return welcomed
    }

    private func keepAlive(_ socket: any RealtimeSocket, everySeconds: Int) async {
        while !Task.isCancelled {
            await pause(everySeconds * 1000)
            if Task.isCancelled { return }
            await socket.send(RealtimeCodec.ping(id: newID(), at: now()))
        }
    }

    /// Sends this racer's position at most once per interval, only when it is new, and never while
    /// sharing is off.
    private func sharePins(_ socket: any RealtimeSocket, everySeconds: Int) async {
        shared = nil
        while !Task.isCancelled {
            if !paused, let latest = position, latest != shared {
                let pin = Pin(
                    lat: latest.lat,
                    lng: latest.lng,
                    accuracyM: min(max(latest.accuracyM, 0), 10_000),
                    speedMps: latest.speedMps.map { min(max($0, 0), 100) },
                    capturedAt: latest.capturedAt
                )
                await socket.send(RealtimeCodec.pinUpdate(id: newID(), at: now(), pin: pin))
                shared = latest
            }
            await pause(everySeconds * 1000)
        }
    }

    private func update(_ userID: String, _ change: (inout Teammate) -> Void) {
        guard let index = display.teammates.firstIndex(where: { $0.userID == userID }) else { return }
        change(&display.teammates[index])
    }

    private func distance(to pin: Pin?) -> Int? {
        guard let mine = position, let pin else { return nil }
        let meters = Geo.haversine(Point(lat: mine.lat, lng: mine.lng), Point(lat: pin.lat, lng: pin.lng))
        return Int(meters.rounded())
    }

    /// 1 s, 2 s, 4 s ... capped at 30 s, as the protocol asks; the caller adds jitter.
    public nonisolated static func backoffMs(_ failures: Int) -> Int {
        min(30_000, 1000 << min(max(failures - 1, 0), 5))
    }

    /// Close codes after which connecting again is wrong: not a member, no such race, another device took over.
    private static let finalCloseCodes: Set<Int> = [4403, 4404, 4409]
}

/// The words of the team section, kept out of SwiftUI so they are tested.
public enum TeamText {
    public static func notice(who: String, activity: String, action: String, penaltySeconds: Int?) -> String {
        let seen = who == "You" ? "You were seen \(activity)" : "\(who) was seen \(activity)"
        switch action {
        case "time_penalty": return "\(seen): +\(penaltySeconds ?? 0) s."
        case "disqualify_leaderboard": return "\(seen). This race will not be on the leaderboard."
        default: return "\(seen). Stay on foot."
        }
    }

    /// "Sam: 120 m from you, 2 min ago" or "Sam: offline".
    public static func line(_ teammate: Teammate, now: Date) -> String {
        let place: String
        if teammate.presence == "paused" {
            place = "not sharing location"
        } else if let pin = teammate.pin {
            var parts: [String] = []
            if let distance = teammate.distanceM {
                if distance >= 1000 {
                    let tenths = (distance + 50) / 100
                    parts.append("\(tenths / 10).\(tenths % 10) km from you")
                } else {
                    parts.append("\(distance) m from you")
                }
            }
            parts.append(age(pin.capturedAt, now))
            if teammate.presence == "offline" || teammate.presence == "inactive" { parts.append("offline") }
            place = parts.joined(separator: ", ")
        } else {
            place = teammate.presence == "online" ? "no position yet" : "offline"
        }
        return "\(teammate.name): \(place)"
    }

    private static func age(_ at: Date, _ now: Date) -> String {
        let seconds = max(0, Int(now.timeIntervalSince(at)))
        if seconds < 60 { return "just now" }
        if seconds < 3600 { return "\(seconds / 60) min ago" }
        return "\(seconds / 3600) h ago"
    }
}
