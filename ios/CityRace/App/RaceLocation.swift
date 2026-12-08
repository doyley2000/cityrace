import AppFlow
import CoreLocation
import Foundation

/// The racer's positions for as long as the race is on: also with the phone locked in a pocket or
/// another app in front (iOS shows its blue location marker then). Location access was asked for
/// when the race started; without it the stream stays empty and stops are reached with "I'm here"
/// or a skip.
enum RaceLocation {
    static func positions() -> AsyncStream<Position> {
        AsyncStream { continuation in
            let task = Task {
                // "While using the app" is enough: this session, begun with the race on screen, keeps
                // the updates coming in the background. It needs the location background mode.
                let background = CLBackgroundActivitySession()
                defer { background.invalidate() }
                do {
                    for try await update in CLLocationUpdate.liveUpdates(.fitness) {
                        guard let location = update.location, location.horizontalAccuracy >= 0 else { continue }
                        continuation.yield(
                            Position(
                                lat: location.coordinate.latitude,
                                lng: location.coordinate.longitude,
                                accuracyM: location.horizontalAccuracy,
                                capturedAt: location.timestamp,
                                speedMps: location.speed >= 0 ? location.speed : nil
                            )
                        )
                    }
                } catch {
                    // Location stopped; the race goes on without it.
                }
                continuation.finish()
            }
            continuation.onTermination = { _ in task.cancel() }
        }
    }
}

/// Milliseconds that only ever count up, also while the phone sleeps. Race time is measured on this,
/// never on the wall clock (ADR-0003).
enum Monotonic {
    private static let origin = ContinuousClock.now

    static func ms() -> Int64 {
        let passed = origin.duration(to: .now).components
        return passed.seconds * 1000 + passed.attoseconds / 1_000_000_000_000_000
    }
}

/// Remembers the race in play across launches.
struct UserDefaultsActiveRaceStore: ActiveRaceStore {
    private static let key = "CityRaceActiveRace"

    func load() -> Racing? {
        guard let data = UserDefaults.standard.data(forKey: Self.key) else { return nil }
        return try? JSONDecoder().decode(Racing.self, from: data)
    }

    func save(_ race: Racing?) {
        if let race, let data = try? JSONEncoder().encode(race) {
            UserDefaults.standard.set(data, forKey: Self.key)
        } else {
            UserDefaults.standard.removeObject(forKey: Self.key)
        }
    }
}

/// The race in which the racer stopped sharing their position, kept across launches. One race is in
/// play at a time, so one id is all there is to keep.
struct UserDefaultsSharingChoice: SharingChoice {
    private static let key = "CityRacePausedSharingRace"

    func paused(raceID: String) -> Bool {
        UserDefaults.standard.string(forKey: Self.key) == raceID
    }

    func set(raceID: String, paused: Bool) {
        if paused {
            UserDefaults.standard.set(raceID, forKey: Self.key)
        } else {
            UserDefaults.standard.removeObject(forKey: Self.key)
        }
    }
}
