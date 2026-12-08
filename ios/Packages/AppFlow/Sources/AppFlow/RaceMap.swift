import Foundation
import RaceEngine

/// A stop as the race map draws it. Only stops the racer may already know about get one:
/// a stop that is still locked stays off the map, as it stays out of the clue.
public struct StopPin: Sendable, Equatable, Identifiable {
    public let id: String
    public let title: String
    public let lat: Double
    public let lng: Double
    public let state: StopState
    /// The stop in play.
    public let current: Bool
    /// Meters around the stop inside which it unlocks; 0 when the area is not a circle.
    public let radiusM: Double

    public init(
        id: String, title: String, lat: Double, lng: Double, state: StopState, current: Bool, radiusM: Double
    ) {
        self.id = id
        self.title = title
        self.lat = lat
        self.lng = lng
        self.state = state
        self.current = current
        self.radiusM = radiusM
    }
}

/// A teammate as the race map draws them.
public struct TeammatePin: Sendable, Equatable, Identifiable {
    public let id: String
    public let name: String
    /// What stands in the marker: the first letter of the name.
    public let initial: String
    public let lat: Double
    public let lng: Double
    /// The position is old or the teammate is offline: drawn faded.
    public let faded: Bool
}

public enum RaceMap {
    /// A pin older than this is drawn faded even when the teammate still counts as online.
    static let freshSeconds: TimeInterval = 120

    /// The teammates with a position to show. One who paused sharing is not drawn at all.
    public static func teammates(_ team: TeamDisplay, now: Date) -> [TeammatePin] {
        team.teammates.compactMap { mate in
            guard let pin = mate.pin, mate.presence != "paused", mate.presence != "inactive" else { return nil }
            let old = now.timeIntervalSince(pin.capturedAt) > freshSeconds
            return TeammatePin(
                id: mate.userID,
                name: mate.name,
                initial: mate.name.trimmingCharacters(in: .whitespaces).first.map { String($0).uppercased() } ?? "?",
                lat: pin.lat,
                lng: pin.lng,
                faded: old || mate.presence != "online")
        }
    }
}
