import Foundation

#if canImport(FoundationNetworking)
    import FoundationNetworking
#endif

/// A racer's live position (realtime.json `Pin`). Shared with teammates only, never stored by the server.
public struct Pin: Codable, Sendable, Equatable {
    public var lat: Double
    public var lng: Double
    public var accuracyM: Double
    public var headingDeg: Double?
    public var speedMps: Double?
    public var activity: String?
    public var batteryPct: Int?
    public var capturedAt: Date

    public init(
        lat: Double,
        lng: Double,
        accuracyM: Double,
        headingDeg: Double? = nil,
        speedMps: Double? = nil,
        activity: String? = nil,
        batteryPct: Int? = nil,
        capturedAt: Date
    ) {
        self.lat = lat
        self.lng = lng
        self.accuracyM = accuracyM
        self.headingDeg = headingDeg
        self.speedMps = speedMps
        self.activity = activity
        self.batteryPct = batteryPct
        self.capturedAt = capturedAt
    }

    enum CodingKeys: String, CodingKey {
        case lat, lng, activity
        case accuracyM = "accuracy_m"
        case headingDeg = "heading_deg"
        case speedMps = "speed_mps"
        case batteryPct = "battery_pct"
        case capturedAt = "captured_at"
    }
}

/// One racer of the team as the socket sees them (realtime.json `MemberPin`).
public struct MemberPin: Codable, Sendable, Equatable {
    public var userID: String
    public var displayName: String?
    /// `online`, `stale`, `offline`, `paused` or `inactive`.
    public var presence: String
    public var pin: Pin?

    enum CodingKeys: String, CodingKey {
        case presence, pin
        case userID = "user_id"
        case displayName = "display_name"
    }
}

/// What the server said, reduced to what the app acts on.
public enum RealtimeEvent: Sendable, Equatable {
    case welcome(heartbeatSeconds: Int, pinMinIntervalSeconds: Int)
    case snapshot([MemberPin])
    case pinUpdated(userID: String, pin: Pin)
    case presence(userID: String, presence: String)
    /// A fact that sync already committed has changed (a stop unlocked or completed, check-in
    /// progress, the race's state). The socket is never the source of truth: sync to read it.
    case raceChanged(type: String)
    /// A movement rule fired. `action` is `warn`, `time_penalty` or `disqualify_leaderboard`.
    case movementNotice(userID: String, activity: String, action: String, penaltySeconds: Int?)
    case failure(code: String, message: String)
}

/// A decoded server frame: its team sequence number, when it carries one, and what it means.
public struct RealtimeFrame: Sendable, Equatable {
    public var seq: Int?
    public var event: RealtimeEvent

    public init(seq: Int?, event: RealtimeEvent) {
        self.seq = seq
        self.event = event
    }
}

/// Reads and writes the frames of `contracts/realtime.json` (subprotocol `cityrace.v1`).
public enum RealtimeCodec {
    public static let subprotocol = "cityrace.v1"

    private struct Head: Decodable {
        let type: String
        let seq: Int?
    }

    private struct Body<Payload: Decodable>: Decodable {
        let payload: Payload
    }

    private struct Welcome: Decodable {
        let heartbeatIntervalSeconds: Int
        let pinMinIntervalSeconds: Int

        enum CodingKeys: String, CodingKey {
            case heartbeatIntervalSeconds = "heartbeat_interval_seconds"
            case pinMinIntervalSeconds = "pin_min_interval_seconds"
        }
    }

    private struct Snapshot: Decodable {
        let members: [MemberPin]
    }

    private struct Moved: Decodable {
        let userID: String
        let pin: Pin

        enum CodingKeys: String, CodingKey {
            case pin
            case userID = "user_id"
        }
    }

    private struct Presence: Decodable {
        let userID: String
        let presence: String

        enum CodingKeys: String, CodingKey {
            case presence
            case userID = "user_id"
        }
    }

    private struct Notice: Decodable {
        let userID: String
        let activity: String
        let action: String
        let penaltySeconds: Int?

        enum CodingKeys: String, CodingKey {
            case activity, action
            case userID = "user_id"
            case penaltySeconds = "penalty_seconds"
        }
    }

    private struct Failure: Decodable {
        let code: String
        let message: String
    }

    /// Nil for anything that is not a frame this build knows: unknown types are ignored (CLAUDE.md §3.3).
    public static func decode(_ text: String) -> RealtimeFrame? {
        let data = Data(text.utf8)
        let decoder = CityRaceJSON.decoder()
        guard let head = try? decoder.decode(Head.self, from: data) else { return nil }
        func payload<Payload: Decodable>(_ type: Payload.Type) -> Payload? {
            (try? decoder.decode(Body<Payload>.self, from: data))?.payload
        }
        let event: RealtimeEvent?
        switch head.type {
        case "session.welcome":
            event = payload(Welcome.self).map {
                .welcome(
                    heartbeatSeconds: $0.heartbeatIntervalSeconds, pinMinIntervalSeconds: $0.pinMinIntervalSeconds)
            }
        case "pin.snapshot":
            event = payload(Snapshot.self).map { .snapshot($0.members) }
        case "pin.updated":
            event = payload(Moved.self).map { .pinUpdated(userID: $0.userID, pin: $0.pin) }
        case "member.presence":
            event = payload(Presence.self).map { .presence(userID: $0.userID, presence: $0.presence) }
        case "team.checkin_progress", "team.stop_unlocked", "team.stop_completed", "race.state":
            event = .raceChanged(type: head.type)
        case "movement.notice":
            event = payload(Notice.self).map {
                .movementNotice(
                    userID: $0.userID, activity: $0.activity, action: $0.action, penaltySeconds: $0.penaltySeconds)
            }
        case "error":
            event = payload(Failure.self).map { .failure(code: $0.code, message: $0.message) }
        default:
            event = nil
        }
        return event.map { RealtimeFrame(seq: head.seq, event: $0) }
    }

    private struct Envelope<Payload: Encodable>: Encodable {
        let v = 1
        let type: String
        let id: String
        let ts: Date
        let payload: Payload

        enum CodingKeys: String, CodingKey {
            case v, type, id, ts, payload
        }
    }

    private struct Hello: Encodable {
        struct Client: Encodable {
            let platform: String
            let appVersion: String
            let deviceID: String

            enum CodingKeys: String, CodingKey {
                case platform
                case appVersion = "app_version"
                case deviceID = "device_id"
            }
        }

        let raceID: String
        let lastSeq: Int?
        let client: Client

        enum CodingKeys: String, CodingKey {
            case client
            case raceID = "race_id"
            case lastSeq = "last_seq"
        }
    }

    private struct Empty: Encodable {}

    /// The first frame of every connection. `lastSeq` asks for the team events missed since then.
    public static func hello(id: String, at: Date, raceID: String, lastSeq: Int?, device: DeviceInfo) -> String {
        let client = Hello.Client(
            platform: device.platform, appVersion: device.appVersion ?? "0", deviceID: device.deviceID)
        return frame("session.hello", id, at, Hello(raceID: raceID, lastSeq: lastSeq, client: client))
    }

    /// Fields the phone does not know (heading, activity, battery) are left out, not sent as null.
    public static func pinUpdate(id: String, at: Date, pin: Pin) -> String {
        frame("pin.update", id, at, pin)
    }

    public static func ping(id: String, at: Date) -> String {
        frame("ping", id, at, Empty())
    }

    private struct Pause: Encodable {
        let paused: Bool
    }

    /// The racer's privacy switch: `paused` stops their position reaching the team.
    public static func pinPause(id: String, at: Date, paused: Bool) -> String {
        frame("pin.pause", id, at, Pause(paused: paused))
    }

    private static func frame(_ type: String, _ id: String, _ at: Date, _ payload: some Encodable) -> String {
        let envelope = Envelope(type: type, id: id, ts: at, payload: payload)
        guard let data = try? CityRaceJSON.encoder().encode(envelope) else { return "" }
        return String(decoding: data, as: UTF8.self)
    }
}

/// One open socket. `incoming` ends when the connection does.
public protocol RealtimeSocket: Sendable {
    /// Frames from the server, in order.
    var incoming: AsyncStream<String> { get }

    /// The WebSocket close code, once `incoming` has ended. Nil when the connection just dropped.
    func closeCode() async -> Int?

    func send(_ text: String) async

    func close() async
}

/// Opens a socket to a ticket's URL. Throws when it cannot be opened.
public protocol RealtimeConnector: Sendable {
    func connect(url: URL) async throws -> any RealtimeSocket
}

#if canImport(Darwin)
    /// `RealtimeConnector` over `URLSessionWebSocketTask`. A socket that cannot be opened shows as one
    /// whose `incoming` ends at once.
    public struct URLSessionRealtimeConnector: RealtimeConnector {
        private let session: URLSession

        public init(session: URLSession = .shared) {
            self.session = session
        }

        public func connect(url: URL) async throws -> any RealtimeSocket {
            let task = session.webSocketTask(with: url, protocols: [RealtimeCodec.subprotocol])
            task.resume()
            return URLSessionRealtimeSocket(task: task)
        }
    }

    final class URLSessionRealtimeSocket: RealtimeSocket, @unchecked Sendable {
        private let task: URLSessionWebSocketTask
        let incoming: AsyncStream<String>

        init(task: URLSessionWebSocketTask) {
            self.task = task
            incoming = AsyncStream { continuation in
                let reader = Task {
                    while !Task.isCancelled {
                        guard let message = try? await task.receive() else { break }
                        if case .string(let text) = message { continuation.yield(text) }
                    }
                    continuation.finish()
                }
                continuation.onTermination = { _ in reader.cancel() }
            }
        }

        func closeCode() async -> Int? {
            let code = task.closeCode.rawValue
            return code > 0 ? code : nil
        }

        func send(_ text: String) async {
            try? await task.send(.string(text))
        }

        func close() async {
            task.cancel(with: .normalClosure, reason: nil)
        }
    }
#endif
