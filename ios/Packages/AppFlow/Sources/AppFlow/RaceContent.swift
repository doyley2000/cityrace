import Foundation

/// One answer of a multiple-choice question.
public struct Choice: Sendable, Equatable {
    public let id: String
    public let label: String
}

public struct HintContent: Sendable, Equatable {
    public let text: String
    public let forNavigation: Bool
}

/// One card of a stop's story: `text`, `image` or `audio` (map-schema `ContentCard`). An image or
/// audio card names an asset of the bundle; `description` is that asset's alt text or transcript.
public struct StoryCard: Sendable, Equatable {
    public static let text = "text"
    public static let image = "image"
    public static let audio = "audio"

    public let type: String
    public let heading: String?
    /// The body of a text card, or the caption of an image.
    public let body: String?
    public let assetID: String?
    public let mimeType: String?
    public let description: String?
    /// An audio card that starts playing when it is shown.
    public let autoplay: Bool

    public init(
        type: String, heading: String? = nil, body: String? = nil, assetID: String? = nil, mimeType: String? = nil,
        description: String? = nil, autoplay: Bool = false
    ) {
        self.type = type
        self.heading = heading
        self.body = body
        self.assetID = assetID
        self.mimeType = mimeType
        self.description = description
        self.autoplay = autoplay
    }
}

/// The words of one stop. Which answers are right and what each action costs is the engine's business.
public struct StopContent: Sendable, Equatable {
    public let id: String
    public let title: String
    public let address: String?
    public let approachClue: String?
    /// `question`, `photo` or `clue_deduction`; a type this build does not know has been replaced by its fallback.
    public let challengeType: String
    public let prompt: String
    /// `multiple_choice`, `free_text` or `numeric` for a question; empty otherwise.
    public let answerFormat: String
    public let choices: [Choice]
    public let clues: [String]
    public let hints: [HintContent]
    /// The story told when the racer arrives, before the challenge.
    public let arrival: [StoryCard]
    /// What the racer gets once the stop is done.
    public let completion: [StoryCard]
    /// Seconds to stay inside the geofence before the stop unlocks by itself.
    public let dwellSeconds: Int
    /// How old a position may be and still count for the "I'm here" fallback.
    public let manualLookbackSeconds: Int
}

/// What the race screen shows, read from a bundle's map document (`contracts/map-schema.json`).
/// The engine's `MapDefinition` reads the rules from the same document; this reads the words.
public struct RaceContent: Sendable, Equatable {
    public let title: String
    public let safetyNotes: String?
    public let stops: [StopContent]
    public let breadcrumbIntervalSeconds: Int
    public let breadcrumbMinDistanceM: Double
    /// `rules.telemetry.record_motion_activity`: whether the map wants to know how the racer moves.
    public let recordMotion: Bool
    /// A linear route with `reveal: all` (the default): the stops still to come are shown, greyed.
    public let showsUpcoming: Bool

    public struct NotAMapDocument: Error {}

    public func stop(_ id: String) -> StopContent? { stops.first { $0.id == id } }

    private static let knownChallenges: Set<String> = ["question", "photo", "clue_deduction"]

    /// Throws when `document` is not a JSON object.
    public static func parse(_ document: Data) throws -> RaceContent {
        guard let root = try JSONSerialization.jsonObject(with: document) as? [String: Any] else {
            throw NotAMapDocument()
        }
        let map = root["map"] as? [String: Any]
        let locale = map?["default_locale"] as? String
        let rules = root["rules"] as? [String: Any]
        let verification = rules?["verification"] as? [String: Any]
        let dwell = int(verification?["dwell_seconds"]) ?? 0
        let lookback = int((verification?["manual_checkin"] as? [String: Any])?["lookback_seconds"]) ?? 120
        let telemetry = rules?["telemetry"] as? [String: Any]
        let route = root["route"] as? [String: Any]
        var assets: [String: [String: Any]] = [:]
        for asset in objects(root["assets"]) {
            if let id = asset["id"] as? String { assets[id] = asset }
        }
        let stops = (root["stops"] as? [Any] ?? []).compactMap { entry -> StopContent? in
            guard let stop = entry as? [String: Any] else { return nil }
            return Self.stop(stop, locale: locale, defaultDwell: dwell, defaultLookback: lookback, assets: assets)
        }
        return RaceContent(
            title: text(map?["title"], locale) ?? "",
            safetyNotes: text(map?["safety_notes"], locale),
            stops: stops,
            breadcrumbIntervalSeconds: int(telemetry?["breadcrumb_interval_seconds"]) ?? 10,
            breadcrumbMinDistanceM: double(telemetry?["breadcrumb_min_distance_m"]) ?? 15,
            recordMotion: telemetry?["record_motion_activity"] as? Bool ?? true,
            showsUpcoming: route?["mode"] as? String != "nonlinear" && (route?["reveal"] as? String ?? "all") == "all"
        )
    }

    private static func stop(
        _ stop: [String: Any], locale: String?, defaultDwell: Int, defaultLookback: Int, assets: [String: [String: Any]]
    ) -> StopContent? {
        guard let id = stop["id"] as? String else { return nil }
        var challenge = stop["challenge"] as? [String: Any] ?? [:]
        // A challenge from a newer schema plays its fallback (CLAUDE.md §3.3).
        if !knownChallenges.contains(challenge["type"] as? String ?? ""),
            let fallback = challenge["fallback_challenge"] as? [String: Any]
        {
            challenge = fallback
        }
        let geofence = stop["geofence"] as? [String: Any]
        return StopContent(
            id: id,
            title: text(stop["title"], locale) ?? id,
            address: stop["address"] as? String,
            approachClue: text(stop["approach_clue"], locale),
            challengeType: challenge["type"] as? String ?? "",
            prompt: text(challenge["prompt"], locale) ?? "",
            answerFormat: challenge["answer_format"] as? String ?? "",
            choices: objects(challenge["choices"]).compactMap { choice in
                guard let choiceID = choice["id"] as? String else { return nil }
                return Choice(id: choiceID, label: text(choice["label"], locale) ?? choiceID)
            },
            clues: (challenge["clues"] as? [Any] ?? []).compactMap { text($0, locale) },
            hints: objects(stop["hints"]).map {
                HintContent(
                    text: text($0["text"], locale) ?? "", forNavigation: $0["applies_to"] as? String == "navigation")
            },
            arrival: objects(stop["arrival_cards"]).compactMap { card($0, locale, assets) },
            completion: objects(stop["completion_cards"]).compactMap { card($0, locale, assets) },
            dwellSeconds: int(geofence?["dwell_seconds"]) ?? defaultDwell,
            manualLookbackSeconds: int((geofence?["manual_checkin"] as? [String: Any])?["lookback_seconds"])
                ?? defaultLookback
        )
    }

    /// A card of a type this build does not know, or one with nothing to show, is left out.
    private static func card(_ card: [String: Any], _ locale: String?, _ assets: [String: [String: Any]]) -> StoryCard?
    {
        let heading = text(card["heading"], locale)
        let assetID = card["asset_id"] as? String
        let asset = assetID.flatMap { assets[$0] }
        let mime = asset?["mime_type"] as? String
        switch card["type"] as? String {
        case StoryCard.text:
            guard let body = text(card["body"], locale) else { return nil }
            return StoryCard(type: StoryCard.text, heading: heading, body: body)
        case StoryCard.image:
            guard let assetID else { return nil }
            return StoryCard(
                type: StoryCard.image, heading: heading, body: text(card["caption"], locale), assetID: assetID,
                mimeType: mime, description: text(asset?["alt_text"], locale))
        case StoryCard.audio:
            guard let assetID else { return nil }
            return StoryCard(
                type: StoryCard.audio, heading: heading, assetID: assetID, mimeType: mime,
                description: text(asset?["transcript"], locale), autoplay: card["autoplay"] as? Bool ?? false)
        default:
            return nil
        }
    }

    /// `LocalizedText`: a plain string, or a map by locale. The map's default locale wins, then the first by name.
    private static func text(_ value: Any?, _ locale: String?) -> String? {
        if let plain = value as? String { return plain }
        guard let byLocale = value as? [String: Any] else { return nil }
        if let locale, let wanted = byLocale[locale] as? String { return wanted }
        return byLocale.keys.sorted().lazy.compactMap { byLocale[$0] as? String }.first
    }

    private static func objects(_ value: Any?) -> [[String: Any]] {
        (value as? [Any] ?? []).compactMap { $0 as? [String: Any] }
    }

    private static func int(_ value: Any?) -> Int? { (value as? NSNumber)?.intValue }

    private static func double(_ value: Any?) -> Double? { (value as? NSNumber)?.doubleValue }
}
