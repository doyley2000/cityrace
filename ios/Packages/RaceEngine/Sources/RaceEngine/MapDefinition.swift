import Foundation

extension KeyedDecodingContainer {
    /// A missing key and an explicit null both mean "not set".
    fileprivate func value<T: Decodable>(_ key: Key, default fallback: T) throws -> T {
        try decodeIfPresent(T.self, forKey: key) ?? fallback
    }
}

/// The "I'm Here" policy, on a stop's geofence or in the map rules. Unset fields take the defaults.
public struct ManualPolicy: Decodable, Sendable, Equatable {
    public var enabled: Bool?
    public var maxDistanceM: Double?
    public var requirePhoto: Bool?

    public init(enabled: Bool? = nil, maxDistanceM: Double? = nil, requirePhoto: Bool? = nil) {
        self.enabled = enabled
        self.maxDistanceM = maxDistanceM
        self.requirePhoto = requirePhoto
    }

    var isSet: Bool { enabled != nil || maxDistanceM != nil || requirePhoto != nil }

    enum CodingKeys: String, CodingKey {
        case enabled
        case maxDistanceM = "max_distance_m"
        case requirePhoto = "require_photo"
    }
}

/// Bundle form of an answer: salted hashes, never plaintext.
public struct AnswerSpec: Decodable, Sendable, Equatable {
    public var acceptedAnswerHashes: [String]
    public var salt: String
    public var stripArticles: Bool?
    public var numericTolerance: Double

    public init(
        acceptedAnswerHashes: [String] = [], salt: String = "", stripArticles: Bool? = nil, numericTolerance: Double = 0
    ) {
        self.acceptedAnswerHashes = acceptedAnswerHashes
        self.salt = salt
        self.stripArticles = stripArticles
        self.numericTolerance = numericTolerance
    }

    enum CodingKeys: String, CodingKey {
        case acceptedAnswerHashes = "accepted_answer_hashes"
        case salt
        case stripArticles = "strip_articles"
        case numericTolerance = "numeric_tolerance"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        acceptedAnswerHashes = try c.value(.acceptedAnswerHashes, default: [])
        salt = try c.value(.salt, default: "")
        stripArticles = try c.decodeIfPresent(Bool.self, forKey: .stripArticles)
        numericTolerance = try c.value(.numericTolerance, default: 0)
    }
}

/// The part of a challenge that the rules and grading read.
public struct Challenge: Decodable, Sendable, Equatable {
    public static let question = "question"
    public static let photo = "photo"
    public static let clueDeduction = "clue_deduction"
    static let knownTypes: Set<String> = [question, photo, clueDeduction]

    public var type: String
    public var maxAttempts: Int
    public var answerFormat: String
    public var answer: AnswerSpec?
    private var fallbackBox: [Challenge]

    /// The `fallback_challenge`, played by builds that do not know `type`.
    public var fallback: Challenge? { fallbackBox.first }

    public init(
        type: String = "", maxAttempts: Int = 0, answerFormat: String = "", answer: AnswerSpec? = nil,
        fallback: Challenge? = nil
    ) {
        self.type = type
        self.maxAttempts = maxAttempts
        self.answerFormat = answerFormat
        self.answer = answer
        self.fallbackBox = fallback.map { [$0] } ?? []
    }

    /// The challenge to play: a type this build does not know plays its `fallback_challenge`.
    public var playable: Challenge {
        if let fallback, !Self.knownTypes.contains(type) { return fallback }
        return self
    }

    enum CodingKeys: String, CodingKey {
        case type
        case maxAttempts = "max_attempts"
        case answerFormat = "answer_format"
        case answer
        case fallback = "fallback_challenge"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        type = try c.value(.type, default: "")
        maxAttempts = try c.value(.maxAttempts, default: 0)
        answerFormat = try c.value(.answerFormat, default: "")
        answer = try c.decodeIfPresent(AnswerSpec.self, forKey: .answer)
        fallbackBox = try c.decodeIfPresent(Challenge.self, forKey: .fallback).map { [$0] } ?? []
    }
}

public struct Hint: Decodable, Sendable, Equatable {
    public var penaltySeconds: Int?
    public var appliesTo: String

    enum CodingKeys: String, CodingKey {
        case penaltySeconds = "penalty_seconds"
        case appliesTo = "applies_to"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        penaltySeconds = try c.decodeIfPresent(Int.self, forKey: .penaltySeconds)
        appliesTo = try c.value(.appliesTo, default: "")
    }
}

public struct Geofence: Decodable, Sendable, Equatable {
    public var shape: String
    public var radiusM: Double?
    public var polygon: [Point]
    public var manualCheckin: ManualPolicy?

    init() {
        shape = ""
        polygon = []
    }

    enum CodingKeys: String, CodingKey {
        case shape
        case radiusM = "radius_m"
        case polygon
        case manualCheckin = "manual_checkin"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        shape = try c.value(.shape, default: "")
        radiusM = try c.decodeIfPresent(Double.self, forKey: .radiusM)
        polygon = try c.value(.polygon, default: [])
        manualCheckin = try c.decodeIfPresent(ManualPolicy.self, forKey: .manualCheckin)
    }
}

public struct StopDefinition: Decodable, Sendable, Equatable {
    public var id: String
    public var location: Point
    public var optional: Bool
    public var bonusSeconds: Int
    public var revealAfter: [String]
    public var geofence: Geofence
    public var hints: [Hint]
    public var challenge: Challenge

    enum CodingKeys: String, CodingKey {
        case id, location, optional
        case bonusSeconds = "bonus_seconds"
        case revealAfter = "reveal_after_stop_ids"
        case geofence, hints, challenge
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        location = try c.value(.location, default: Point())
        optional = try c.value(.optional, default: false)
        bonusSeconds = try c.value(.bonusSeconds, default: 0)
        revealAfter = try c.value(.revealAfter, default: [])
        geofence = try c.value(.geofence, default: Geofence())
        hints = try c.value(.hints, default: [])
        challenge = try c.value(.challenge, default: Challenge())
    }
}

public struct Route: Decodable, Sendable, Equatable {
    public var mode: String = ""
    public var requiredStopCount: Int = 0
    public var firstStopID: String = ""
    public var lastStopID: String = ""

    public var linear: Bool { mode != "nonlinear" }

    init() {}

    enum CodingKeys: String, CodingKey {
        case mode
        case requiredStopCount = "required_stop_count"
        case firstStopID = "first_stop_id"
        case lastStopID = "last_stop_id"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        mode = try c.value(.mode, default: "")
        requiredStopCount = try c.value(.requiredStopCount, default: 0)
        firstStopID = try c.value(.firstStopID, default: "")
        lastStopID = try c.value(.lastStopID, default: "")
    }
}

public struct ScoringRules: Decodable, Sendable, Equatable {
    public var timeLimitSeconds: Int = 0
    public var hintPenaltySeconds: Int?
    public var wrongAnswerPenaltySeconds: Int?
    public var skipPenaltySeconds: Int?
    public var manualCheckinPenaltySeconds: Int?
    public var allowSkip: Bool?
    public var maxSkips: Int?

    init() {}

    enum CodingKeys: String, CodingKey {
        case timeLimitSeconds = "time_limit_seconds"
        case hintPenaltySeconds = "hint_penalty_seconds"
        case wrongAnswerPenaltySeconds = "wrong_answer_penalty_seconds"
        case skipPenaltySeconds = "skip_penalty_seconds"
        case manualCheckinPenaltySeconds = "manual_checkin_penalty_seconds"
        case allowSkip = "allow_skip"
        case maxSkips = "max_skips"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        timeLimitSeconds = try c.value(.timeLimitSeconds, default: 0)
        hintPenaltySeconds = try c.decodeIfPresent(Int.self, forKey: .hintPenaltySeconds)
        wrongAnswerPenaltySeconds = try c.decodeIfPresent(Int.self, forKey: .wrongAnswerPenaltySeconds)
        skipPenaltySeconds = try c.decodeIfPresent(Int.self, forKey: .skipPenaltySeconds)
        manualCheckinPenaltySeconds = try c.decodeIfPresent(Int.self, forKey: .manualCheckinPenaltySeconds)
        allowSkip = try c.decodeIfPresent(Bool.self, forKey: .allowSkip)
        maxSkips = try c.decodeIfPresent(Int.self, forKey: .maxSkips)
    }
}

public struct VerificationRules: Decodable, Sendable, Equatable {
    public var geofenceRadiusM: Double?
    public var accuracySlackFactor: Double?
    public var maxAccuracySlackM: Double?
    public var manualCheckin: ManualPolicy?

    init() {}

    enum CodingKeys: String, CodingKey {
        case geofenceRadiusM = "geofence_radius_m"
        case accuracySlackFactor = "accuracy_slack_factor"
        case maxAccuracySlackM = "max_accuracy_slack_m"
        case manualCheckin = "manual_checkin"
    }
}

public struct TeamRules: Decodable, Sendable, Equatable {
    public var checkinRule: String = ""
    public var quorumFraction: Double?
    public var challengeAnsweredBy: String = ""

    init() {}

    enum CodingKeys: String, CodingKey {
        case checkinRule = "checkin_rule"
        case quorumFraction = "quorum_fraction"
        case challengeAnsweredBy = "challenge_answered_by"
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        checkinRule = try c.value(.checkinRule, default: "")
        quorumFraction = try c.decodeIfPresent(Double.self, forKey: .quorumFraction)
        challengeAnsweredBy = try c.value(.challengeAnsweredBy, default: "")
    }
}

public struct Rules: Decodable, Sendable, Equatable {
    public var scoring = ScoringRules()
    public var verification = VerificationRules()
    public var team = TeamRules()

    init() {}

    enum CodingKeys: String, CodingKey {
        case scoring, verification, team
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        scoring = try c.value(.scoring, default: ScoringRules())
        verification = try c.value(.verification, default: VerificationRules())
        team = try c.value(.team, default: TeamRules())
    }
}

/// The part of a map document the engine reads. Authoring and bundle form are the same here,
/// apart from answers, which the engine never looks at (see ``Grading``).
public struct MapDefinition: Decodable, Sendable, Equatable {
    public var route: Route
    public var rules: Rules
    public var stops: [StopDefinition]

    enum CodingKeys: String, CodingKey {
        case route, rules, stops
    }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        route = try c.value(.route, default: Route())
        rules = try c.value(.rules, default: Rules())
        stops = try c.value(.stops, default: [])
        // Challenges of a type this build does not know are replaced by their fallback.
        for i in stops.indices { stops[i].challenge = stops[i].challenge.playable }
    }

    /// Reads the engine's view of a map document or bundle. Throws `DecodingError` on bad JSON.
    public static func parse(_ json: Data) throws -> MapDefinition {
        try JSONDecoder().decode(MapDefinition.self, from: json)
    }
}
