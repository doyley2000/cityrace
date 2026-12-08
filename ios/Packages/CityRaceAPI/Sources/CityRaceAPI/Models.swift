import Foundation

// DTOs for contracts/api.yaml, hand-written and round-tripped against responses recorded from the
// real server (CLAUDE.md §3.2). Enumerations stay strings so a value added in a later v1 release
// does not break decoding; the documented values are listed beside each field.

/// Sent with a sign-in so the server knows which device holds the session.
public struct DeviceInfo: Codable, Sendable, Equatable {
    public var deviceID: String
    /// `ios`, `android` or `web`.
    public var platform: String
    public var appVersion: String?
    public var osVersion: String?

    public init(deviceID: String, platform: String, appVersion: String? = nil, osVersion: String? = nil) {
        self.deviceID = deviceID
        self.platform = platform
        self.appVersion = appVersion
        self.osVersion = osVersion
    }

    enum CodingKeys: String, CodingKey {
        case platform
        case deviceID = "device_id"
        case appVersion = "app_version"
        case osVersion = "os_version"
    }
}

public struct User: Codable, Sendable, Equatable {
    public var id: String
    public var displayName: String
    public var avatarColor: String?
    public var email: String?
    /// `player`, `editor`, `admin`.
    public var roles: [String]
    /// `apple`, `google`.
    public var providers: [String]?
    public var createdAt: Date

    enum CodingKeys: String, CodingKey {
        case id, email, roles, providers
        case displayName = "display_name"
        case avatarColor = "avatar_color"
        case createdAt = "created_at"
    }
}

public struct AuthTokens: Codable, Sendable, Equatable {
    public var accessToken: String
    public var accessTokenExpiresAt: Date
    public var refreshToken: String
    public var user: User
    public var isNewUser: Bool?

    enum CodingKeys: String, CodingKey {
        case user
        case accessToken = "access_token"
        case accessTokenExpiresAt = "access_token_expires_at"
        case refreshToken = "refresh_token"
        case isNewUser = "is_new_user"
    }
}

public struct LatLng: Codable, Sendable, Equatable {
    public var lat: Double
    public var lng: Double

    public init(lat: Double, lng: Double) {
        self.lat = lat
        self.lng = lng
    }
}

/// A location fix as the API takes it.
public struct Fix: Codable, Sendable, Equatable {
    public var lat: Double
    public var lng: Double
    public var accuracyM: Double
    public var capturedAt: Date
    public var altitudeM: Double?
    public var speedMps: Double?
    public var headingDeg: Double?

    public init(
        lat: Double,
        lng: Double,
        accuracyM: Double,
        capturedAt: Date,
        altitudeM: Double? = nil,
        speedMps: Double? = nil,
        headingDeg: Double? = nil
    ) {
        self.lat = lat
        self.lng = lng
        self.accuracyM = accuracyM
        self.capturedAt = capturedAt
        self.altitudeM = altitudeM
        self.speedMps = speedMps
        self.headingDeg = headingDeg
    }

    enum CodingKeys: String, CodingKey {
        case lat, lng
        case accuracyM = "accuracy_m"
        case capturedAt = "captured_at"
        case altitudeM = "altitude_m"
        case speedMps = "speed_mps"
        case headingDeg = "heading_deg"
    }
}

public struct TeamRulesSummary: Codable, Sendable, Equatable {
    public var allowSolo: Bool?
    public var maxSize: Int?
    /// `all_active_members`, `any_member`, `quorum`.
    public var checkinRule: String?

    enum CodingKeys: String, CodingKey {
        case allowSolo = "allow_solo"
        case maxSize = "max_size"
        case checkinRule = "checkin_rule"
    }
}

public struct MapCard: Codable, Sendable, Equatable {
    public var mapID: String
    public var version: Int
    /// `race` or `tour`.
    public var kind: String
    public var title: String
    public var summary: String?
    public var city: String
    public var neighborhoods: [String]?
    /// `linear` or `nonlinear`.
    public var routeMode: String
    public var stopCount: Int
    /// `easy`, `medium`, `hard`.
    public var difficulty: String?
    public var estimatedDurationMinutes: Int?
    public var estimatedDistanceM: Int?
    public var start: LatLng
    /// Distance from the `near` point of the request, when one was given.
    public var distanceM: Double?
    public var coverURL: String?
    public var bundleBytes: Int?
    public var teamRulesSummary: TeamRulesSummary?
    public var availabilityOpenNow: Bool?
    public var bestTimeSeconds: Int?

    enum CodingKeys: String, CodingKey {
        case version, kind, title, summary, city, neighborhoods, difficulty, start
        case mapID = "map_id"
        case routeMode = "route_mode"
        case stopCount = "stop_count"
        case estimatedDurationMinutes = "estimated_duration_minutes"
        case estimatedDistanceM = "estimated_distance_m"
        case distanceM = "distance_m"
        case coverURL = "cover_url"
        case bundleBytes = "bundle_bytes"
        case teamRulesSummary = "team_rules_summary"
        case availabilityOpenNow = "availability_open_now"
        case bestTimeSeconds = "best_time_seconds"
    }
}

public struct MapPage: Codable, Sendable, Equatable {
    public var items: [MapCard]
    public var nextCursor: String?

    enum CodingKeys: String, CodingKey {
        case items
        case nextCursor = "next_cursor"
    }
}

public struct TeamMember: Codable, Sendable, Equatable {
    public var userID: String
    public var displayName: String
    public var avatarColor: String?
    /// `captain` or `member`.
    public var role: String
    public var ready: Bool
    public var joinedAt: Date

    enum CodingKeys: String, CodingKey {
        case role, ready
        case userID = "user_id"
        case displayName = "display_name"
        case avatarColor = "avatar_color"
        case joinedAt = "joined_at"
    }
}

public struct Team: Codable, Sendable, Equatable {
    public var id: String
    public var mapID: String
    public var name: String
    public var inviteCode: String
    public var inviteURL: String?
    /// `lobby`, `racing`, `finished`, `disbanded`.
    public var status: String
    public var maxSize: Int
    public var members: [TeamMember]
    public var activeRaceID: String?
    public var createdAt: Date

    enum CodingKeys: String, CodingKey {
        case id, name, status, members
        case mapID = "map_id"
        case inviteCode = "invite_code"
        case inviteURL = "invite_url"
        case maxSize = "max_size"
        case activeRaceID = "active_race_id"
        case createdAt = "created_at"
    }
}

public struct StopProgress: Codable, Sendable, Equatable {
    public var stopID: String
    /// `locked`, `visible`, `unlocked`, `completed`, `skipped`.
    public var state: String
    public var unlockedAt: Date?
    /// `geofence`, `manual`, `proximity`, `team_rule`.
    public var unlockMethod: String?
    public var completedAt: Date?
    public var attempts: Int?
    public var hintsUsed: Int?
    public var penaltySeconds: Int?
    public var checkinSatisfiedUserIDs: [String]?

    enum CodingKeys: String, CodingKey {
        case state, attempts
        case stopID = "stop_id"
        case unlockedAt = "unlocked_at"
        case unlockMethod = "unlock_method"
        case completedAt = "completed_at"
        case hintsUsed = "hints_used"
        case penaltySeconds = "penalty_seconds"
        case checkinSatisfiedUserIDs = "checkin_satisfied_user_ids"
    }
}

public struct Penalty: Codable, Sendable, Equatable {
    public var id: String
    /// `hint`, `wrong_answer`, `skip`, `manual_checkin`, `movement_violation`, `admin_adjustment`.
    public var reason: String
    public var seconds: Int
    public var stopID: String?
    public var userID: String?
    public var sourceEventID: String?
    public var appliedAt: Date

    enum CodingKeys: String, CodingKey {
        case id, reason, seconds
        case stopID = "stop_id"
        case userID = "user_id"
        case sourceEventID = "source_event_id"
        case appliedAt = "applied_at"
    }
}

public struct Violation: Codable, Sendable, Equatable {
    public var id: String
    public var userID: String
    public var activity: String
    /// `warn`, `time_penalty`, `disqualify_leaderboard`.
    public var action: String
    public var startedAt: Date
    public var durationSeconds: Int?
    public var penaltyID: String?

    enum CodingKeys: String, CodingKey {
        case id, activity, action
        case userID = "user_id"
        case startedAt = "started_at"
        case durationSeconds = "duration_seconds"
        case penaltyID = "penalty_id"
    }
}

/// The server's authoritative race (`Race`, which includes every `RaceSummary` field).
public struct Race: Codable, Sendable, Equatable {
    public var id: String
    public var mapID: String
    public var mapVersion: Int
    public var mapTitle: String?
    public var teamID: String?
    /// `lobby`, `in_progress`, `finished`, `abandoned`, `timed_out`.
    public var status: String
    public var startedAt: Date?
    public var finishedAt: Date?
    public var adjustedElapsedSeconds: Int?
    public var participantUserIDs: [String]
    public var rawElapsedSeconds: Int?
    public var penaltySeconds: Int
    public var bonusSeconds: Int
    public var leaderboardEligible: Bool
    /// `movement_disqualified`, `timed_out`, `abandoned`, `admin`.
    public var ineligibleReason: String?
    public var timeLimitAt: Date?
    public var stops: [StopProgress]
    public var penalties: [Penalty]?
    public var violations: [Violation]?
    public var syncCursor: String?

    enum CodingKeys: String, CodingKey {
        case id, status, stops, penalties, violations
        case mapID = "map_id"
        case mapVersion = "map_version"
        case mapTitle = "map_title"
        case teamID = "team_id"
        case startedAt = "started_at"
        case finishedAt = "finished_at"
        case adjustedElapsedSeconds = "adjusted_elapsed_seconds"
        case participantUserIDs = "participant_user_ids"
        case rawElapsedSeconds = "raw_elapsed_seconds"
        case penaltySeconds = "penalty_seconds"
        case bonusSeconds = "bonus_seconds"
        case leaderboardEligible = "leaderboard_eligible"
        case ineligibleReason = "ineligible_reason"
        case timeLimitAt = "time_limit_at"
        case syncCursor = "sync_cursor"
    }
}

public struct Split: Codable, Sendable, Equatable {
    public var stopID: String
    public var elapsedSeconds: Int
    public var splitSeconds: Int?

    enum CodingKeys: String, CodingKey {
        case stopID = "stop_id"
        case elapsedSeconds = "elapsed_seconds"
        case splitSeconds = "split_seconds"
    }
}

public struct RaceResult: Codable, Sendable, Equatable {
    public var race: Race
    /// Nil when the race is not on the leaderboard.
    public var rank: Int?
    /// `solo` or `team`.
    public var division: String?
    public var splits: [Split]
}

public struct LeaderboardEntry: Codable, Sendable, Equatable {
    public var rank: Int
    public var raceID: String
    public var name: String
    public var memberCount: Int?
    public var adjustedElapsedSeconds: Int
    public var rawElapsedSeconds: Int?
    public var penaltySeconds: Int?
    public var finishedAt: Date

    enum CodingKeys: String, CodingKey {
        case rank, name
        case raceID = "race_id"
        case memberCount = "member_count"
        case adjustedElapsedSeconds = "adjusted_elapsed_seconds"
        case rawElapsedSeconds = "raw_elapsed_seconds"
        case penaltySeconds = "penalty_seconds"
        case finishedAt = "finished_at"
    }
}

public struct Leaderboard: Codable, Sendable, Equatable {
    public var mapID: String
    public var version: Int
    /// `solo` or `team`.
    public var division: String
    /// `all_time`, `month`, `week`, `day`.
    public var period: String
    public var totalEntries: Int?
    public var entries: [LeaderboardEntry]
    public var me: LeaderboardEntry?
    public var nextCursor: String?

    enum CodingKeys: String, CodingKey {
        case version, division, period, entries, me
        case mapID = "map_id"
        case totalEntries = "total_entries"
        case nextCursor = "next_cursor"
    }
}

/// A single-use ticket for the team's live socket.
public struct RealtimeTicket: Codable, Sendable, Equatable {
    public var ticket: String
    public var url: String
    public var expiresAt: Date

    enum CodingKeys: String, CodingKey {
        case ticket, url
        case expiresAt = "expires_at"
    }
}

public struct BundleAssetRef: Codable, Sendable, Equatable {
    public var id: String
    public var uri: String
    public var bytes: Int
    public var sha256: String
    public var mimeType: String?
    public var requiredOffline: Bool

    enum CodingKeys: String, CodingKey {
        case id, uri, bytes, sha256
        case mimeType = "mime_type"
        case requiredOffline = "required_offline"
    }
}

/// The bundle envelope without its map document, which the race engine parses and the offline store keeps.
public struct BundleInfo: Codable, Sendable, Equatable {
    public var mapID: String
    public var version: Int
    public var bundleSHA256: String
    public var generatedAt: Date
    public var assetsExpireAt: Date
    public var assets: [BundleAssetRef]
    public var totalBytes: Int?

    enum CodingKeys: String, CodingKey {
        case version, assets
        case mapID = "map_id"
        case bundleSHA256 = "bundle_sha256"
        case generatedAt = "generated_at"
        case assetsExpireAt = "assets_expire_at"
        case totalBytes = "total_bytes"
    }
}

/// A downloaded bundle: the exact response `body` (what the offline store installs) beside its decoded envelope.
public struct BundleDownload: Sendable, Equatable {
    public var body: Data
    public var etag: String?
    public var info: BundleInfo

    public init(body: Data, etag: String?, info: BundleInfo) {
        self.body = body
        self.etag = etag
        self.info = info
    }
}

/// Where and how to upload one file: send `method` to `url` with exactly these `headers`.
public struct UploadSlot: Codable, Sendable, Equatable {
    public var uploadID: String
    public var method: String
    public var url: String
    public var headers: [String: String]
    public var expiresAt: Date
    public var storageKey: String?

    enum CodingKeys: String, CodingKey {
        case method, url, headers
        case uploadID = "upload_id"
        case expiresAt = "expires_at"
        case storageKey = "storage_key"
    }
}
