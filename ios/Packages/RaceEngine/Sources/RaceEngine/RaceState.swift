import Foundation

/// Why an event was rejected: the `code` of a rejected `SyncResponse` result.
public enum Rejection: String, Sendable, Equatable {
    case unknownStop = "unknown_stop"
    case outOfOrder = "out_of_order"
    case stopLocked = "stop_locked"
    case outsideGeofence = "outside_geofence"
    case manualNotAllowed = "manual_not_allowed"
    case attemptsExhausted = "attempts_exhausted"
    case afterFinish = "after_finish"
    case invalidPayload = "invalid_payload"
}

public enum StopState: String, Codable, Sendable, Equatable {
    case locked, visible, unlocked, completed, skipped

    public var done: Bool { self == .completed || self == .skipped }
}

/// The location an event was recorded at.
public struct Fix: Codable, Sendable, Equatable {
    public var lat: Double
    public var lng: Double
    public var accuracyM: Double

    public init(lat: Double = 0, lng: Double = 0, accuracyM: Double = 0) {
        self.lat = lat
        self.lng = lng
        self.accuracyM = accuracyM
    }

    public var point: Point { Point(lat: lat, lng: lng) }

    enum CodingKeys: String, CodingKey {
        case lat, lng
        case accuracyM = "accuracy_m"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        lat = try c.decodeIfPresent(Double.self, forKey: .lat) ?? 0
        lng = try c.decodeIfPresent(Double.self, forKey: .lng) ?? 0
        accuracyM = try c.decodeIfPresent(Double.self, forKey: .accuracyM) ?? 0
    }
}

/// One racer action. A challenge attempt arrives already graded (`correct`); see ``Grading``.
public struct Event: Decodable, Sendable, Equatable {
    public static let stopUnlocked = "stop_unlocked"
    public static let challengeAttempt = "challenge_attempt"
    public static let hintUsed = "hint_used"
    public static let stopSkipped = "stop_skipped"
    public static let raceFinished = "race_finished"
    public static let movementWarningAck = "movement_warning_ack"
    /// Not a wire event: re-checks the team rules, for example when a teammate goes inactive.
    public static let refresh = "refresh"

    public static let methodGeofence = "geofence"
    public static let methodManual = "manual"

    public var id: String
    public var type: String
    public var user: String
    public var monotonicMs: Int64
    public var stopID: String
    public var method: String
    public var fix: Fix?
    public var evidenceMediaID: String
    public var correct: Bool
    public var mediaID: String
    public var hintIndex: Int
    /// The racers who count for team rules; nil means everyone.
    public var active: [String]?
    /// Racers whose latest pin is within proximity of the stop.
    public var nearby: [String]

    public init(
        id: String = "", type: String, user: String = "", monotonicMs: Int64 = 0, stopID: String = "",
        method: String = "", fix: Fix? = nil, evidenceMediaID: String = "", correct: Bool = false,
        mediaID: String = "", hintIndex: Int = 0, active: [String]? = nil, nearby: [String] = []
    ) {
        self.id = id
        self.type = type
        self.user = user
        self.monotonicMs = monotonicMs
        self.stopID = stopID
        self.method = method
        self.fix = fix
        self.evidenceMediaID = evidenceMediaID
        self.correct = correct
        self.mediaID = mediaID
        self.hintIndex = hintIndex
        self.active = active
        self.nearby = nearby
    }

    enum CodingKeys: String, CodingKey {
        case id = "event_id"
        case type, user
        case monotonicMs = "monotonic_ms"
        case stopID = "stop_id"
        case method, fix
        case evidenceMediaID = "evidence_media_id"
        case correct
        case mediaID = "media_id"
        case hintIndex = "hint_index"
        case active = "active_user_ids"
        case nearby = "nearby_user_ids"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        type = try c.decode(String.self, forKey: .type)
        user = try c.decodeIfPresent(String.self, forKey: .user) ?? ""
        monotonicMs = try c.decodeIfPresent(Int64.self, forKey: .monotonicMs) ?? 0
        stopID = try c.decodeIfPresent(String.self, forKey: .stopID) ?? ""
        method = try c.decodeIfPresent(String.self, forKey: .method) ?? ""
        fix = try c.decodeIfPresent(Fix.self, forKey: .fix)
        evidenceMediaID = try c.decodeIfPresent(String.self, forKey: .evidenceMediaID) ?? ""
        correct = try c.decodeIfPresent(Bool.self, forKey: .correct) ?? false
        mediaID = try c.decodeIfPresent(String.self, forKey: .mediaID) ?? ""
        hintIndex = try c.decodeIfPresent(Int.self, forKey: .hintIndex) ?? 0
        active = try c.decodeIfPresent([String].self, forKey: .active)
        nearby = try c.decodeIfPresent([String].self, forKey: .nearby) ?? []
    }
}

/// The progress of one stop. The fields after `checkedIn` are engine bookkeeping.
public struct StopProgress: Codable, Sendable, Equatable {
    public var stopID: String
    public var state: StopState = .locked
    public var unlockMethod: String?
    public var unlockedMs: Int64?
    public var completedMs: Int64?
    public var attempts = 0
    public var hintsUsed = 0
    public var penaltySeconds = 0
    public var checkedIn: [String] = []
    public var userAttempts: [String: Int] = [:]
    public var hints: [Int] = []
    public var manual = false
    public var passed: [String] = []

    public init(stopID: String, state: StopState = .locked, completedMs: Int64? = nil) {
        self.stopID = stopID
        self.state = state
        self.completedMs = completedMs
    }

    enum CodingKeys: String, CodingKey {
        case stopID = "stop_id"
        case state
        case unlockMethod = "unlock_method"
        case unlockedMs = "unlocked_ms"
        case completedMs = "completed_ms"
        case attempts
        case hintsUsed = "hints_used"
        case penaltySeconds = "penalty_seconds"
        case checkedIn = "checkin_satisfied_user_ids"
        case userAttempts = "user_attempts"
        case hints, manual, passed
    }
}

/// Time added to the race.
public struct Penalty: Codable, Sendable, Equatable {
    public var reason: String
    public var seconds: Int
    public var stopID: String
    public var user: String
    public var sourceEventID: String
    public var atMs: Int64

    enum CodingKeys: String, CodingKey {
        case reason, seconds
        case stopID = "stop_id"
        case user
        case sourceEventID = "source_event_id"
        case atMs = "at_ms"
    }
}

/// The time a stop was completed at.
public struct Split: Sendable, Equatable {
    public let stopID: String
    /// Seconds from the race start.
    public let elapsedSeconds: Int
    /// Seconds from the previous completion (from the start for the first).
    public let splitSeconds: Int

    public init(stopID: String, elapsedSeconds: Int, splitSeconds: Int) {
        self.stopID = stopID
        self.elapsedSeconds = elapsedSeconds
        self.splitSeconds = splitSeconds
    }
}

/// Everything the engine accumulates. It is `Codable` so a race in play survives the app being killed.
public struct RaceState: Codable, Sendable, Equatable {
    public var users: [String] = []
    public var stops: [StopProgress] = []
    public var penalties: [Penalty] = []
    public var bonusSeconds = 0
    public var skips = 0
    public var finishedMs: Int64?

    public init(users: [String] = [], stops: [StopProgress] = []) {
        self.users = users
        self.stops = stops
    }

    enum CodingKeys: String, CodingKey {
        case users, stops, penalties
        case bonusSeconds = "bonus_seconds"
        case skips = "skips_used"
        case finishedMs = "finished_ms"
    }

    public var penaltySeconds: Int { penalties.reduce(0) { $0 + $1.seconds } }

    public var finished: Bool { finishedMs != nil }

    /// Meaningful once `finished`.
    public var rawSeconds: Int { Scoring.rawSeconds(finishedMs: finishedMs ?? 0) }

    /// Meaningful once `finished`.
    public var adjustedSeconds: Int {
        Scoring.adjusted(rawSeconds: rawSeconds, penaltySeconds: penaltySeconds, bonusSeconds: bonusSeconds)
    }

    /// The completed stops in the order they were completed.
    public func splits() -> [Split] {
        var previous = 0
        var out: [Split] = []
        // sorted(by:) is not guaranteed stable, so ties keep map order through the offset.
        let done = stops.enumerated().compactMap { offset, stop in
            stop.state == .completed ? stop.completedMs.map { (offset, stop.stopID, $0) } : nil
        }
        for (_, stopID, ms) in done.sorted(by: { ($0.2, $0.0) < ($1.2, $1.0) }) {
            let at = Scoring.rawSeconds(finishedMs: ms)
            out.append(Split(stopID: stopID, elapsedSeconds: at, splitSeconds: at - previous))
            previous = at
        }
        return out
    }
}
