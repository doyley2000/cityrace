import AppFlow
import CoreMotion
import Foundation

/// How the racer is moving while the race screen is showing, as the contract's activity and
/// confidence values. Core Motion reports when the activity changes, and asks for "Motion &
/// Fitness" access the first time. Without access, or on a device without the motion chip, the
/// stream stays empty: the race goes on and the server has nothing to judge movement rules from.
enum RaceMotion {
    static func activities() -> AsyncStream<(activity: String, confidence: String)> {
        AsyncStream { continuation in
            guard CMMotionActivityManager.isActivityAvailable() else {
                continuation.finish()
                return
            }
            let updates = ActivityUpdates()
            updates.start { activity, confidence in
                _ = continuation.yield((activity: activity, confidence: confidence))
            }
            continuation.onTermination = { _ in updates.stop() }
        }
    }
}

/// Owns the Core Motion manager for one stream. Core Motion calls back on the queue given here;
/// start and stop are each called once.
private final class ActivityUpdates: @unchecked Sendable {
    private let manager = CMMotionActivityManager()
    private let queue = OperationQueue()

    func start(_ report: @escaping @Sendable (String, String) -> Void) {
        queue.maxConcurrentOperationCount = 1
        manager.startActivityUpdates(to: queue) { reading in
            guard let reading else { return }
            report(
                MotionActivity.pick(
                    stationary: reading.stationary, walking: reading.walking, running: reading.running,
                    cycling: reading.cycling, automotive: reading.automotive),
                MotionActivity.confidence(reading.confidence.rawValue))
        }
    }

    func stop() { manager.stopActivityUpdates() }
}
