import CityRaceAPI
import CoreLocation

/// One position fix, for the start-area check when a race starts. Tracking during the race is
/// LocationKit's job (I5).
@MainActor
final class CurrentLocation {
    private let manager = CLLocationManager()

    /// Asks for permission the first time, then waits up to `seconds` for a fix. Nil when the player
    /// refused location access or no fix arrived in time.
    func request(seconds: Double = 30) async -> Fix? {
        switch manager.authorizationStatus {
        case .notDetermined: manager.requestWhenInUseAuthorization()
        case .denied, .restricted: return nil
        default: break
        }
        return await withTaskGroup(of: Fix?.self) { group in
            group.addTask {
                do {
                    for try await update in CLLocationUpdate.liveUpdates() {
                        guard let location = update.location, location.horizontalAccuracy >= 0 else { continue }
                        return Fix(
                            lat: location.coordinate.latitude,
                            lng: location.coordinate.longitude,
                            accuracyM: location.horizontalAccuracy,
                            capturedAt: location.timestamp
                        )
                    }
                } catch {
                    return nil
                }
                return nil
            }
            group.addTask {
                try? await Task.sleep(for: .seconds(seconds))
                return nil
            }
            let first: Fix? = await group.next() ?? nil
            group.cancelAll()
            return first
        }
    }
}
