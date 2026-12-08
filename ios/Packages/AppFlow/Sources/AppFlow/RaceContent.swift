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
    /// What the racer reads once the stop is done.
    public let completion: [String]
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
        let stops = (root["stops"] as? [Any] ?? []).compactMap { entry -> StopContent? in
            guard let stop = entry as? [String: Any] else { return nil }
            return Self.stop(stop, locale: locale, defaultDwell: dwell, defaultLookback: lookback)
        }
        return RaceContent(
            title: text(map?["title"], locale) ?? "",
            safetyNotes: text(map?["safety_notes"], locale),
            stops: stops,
            breadcrumbIntervalSeconds: int(telemetry?["breadcrumb_interval_seconds"]) ?? 10,
            breadcrumbMinDistanceM: double(telemetry?["breadcrumb_min_distance_m"]) ?? 15,
            recordMotion: telemetry?["record_motion_activity"] as? Bool ?? true
        )
    }

    private static func stop(
        _ stop: [String: Any], locale: String?, defaultDwell: Int, defaultLookback: Int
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
            completion: objects(stop["completion_cards"]).compactMap { card in
                let lines = [text(card["heading"], locale), text(card["body"], locale)].compactMap { $0 }
                return lines.isEmpty ? nil : lines.joined(separator: "\n")
            },
            dwellSeconds: int(geofence?["dwell_seconds"]) ?? defaultDwell,
            manualLookbackSeconds: int((geofence?["manual_checkin"] as? [String: Any])?["lookback_seconds"])
                ?? defaultLookback
        )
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
