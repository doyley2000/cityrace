import Foundation
import OfflineStore

/// The contract's `Activity` and `Confidence` values, from what Core Motion reports.
public enum MotionActivity {
    public static let stationary = "stationary"
    public static let walking = "walking"
    public static let running = "running"
    public static let cycling = "cycling"
    public static let automotive = "automotive"
    public static let unknown = "unknown"

    /// The activity of one Core Motion reading, given its flags. More than one flag can be set
    /// (a car at a red light is automotive and stationary); the way of moving wins over standing still.
    public static func pick(stationary: Bool, walking: Bool, running: Bool, cycling: Bool, automotive: Bool) -> String {
        if automotive { return Self.automotive }
        if cycling { return Self.cycling }
        if running { return Self.running }
        if walking { return Self.walking }
        if stationary { return Self.stationary }
        return unknown
    }

    /// Core Motion's confidence is 0 (low), 1 (medium) or 2 (high).
    public static func confidence(_ level: Int) -> String {
        if level >= 2 { return "high" }
        return level == 1 ? "medium" : "low"
    }
}

/// Turns "the racer is now walking / running / ..." readings into the segments the server judges
/// the map's movement rules from. Times are milliseconds on the race clock.
///
/// Core Motion reports an activity only when it changes, so the latest reading stands until the
/// next one. A segment cannot be changed once sent (the server keys it by its start), so a long
/// stretch goes out as a chain of segments that touch; the server joins those again. A segment is
/// never stretched over a time the app was not running: when nothing called for `staleMs`, it ends
/// at the last call and the same activity starts again now.
public struct MotionTracker: Sendable {
    private struct Open: Sendable {
        let activity: String
        let confidence: String
        var startMs: Int64
    }

    private let flushMs: Int64
    private let staleMs: Int64
    private var open: Open?
    private var lastSeenMs: Int64 = 0

    public init(flushMs: Int64 = 30_000, staleMs: Int64 = 120_000) {
        self.flushMs = flushMs
        self.staleMs = staleMs
    }

    /// A new reading. Returns the segments that are finished and ready to store.
    public mutating func onActivity(_ activity: String, confidence: String, nowMs: Int64) -> [MotionSegment] {
        if let current = open, current.activity == activity, current.confidence == confidence {
            return tick(nowMs: nowMs)
        }
        let finished = close(nowMs: nowMs)
        lastSeenMs = nowMs
        open =
            activity == MotionActivity.unknown ? nil : Open(activity: activity, confidence: confidence, startMs: nowMs)
        return finished
    }

    /// Time passed without a new reading: sends on what has been going for a while.
    public mutating func tick(nowMs: Int64) -> [MotionSegment] {
        guard let current = open else { return [] }
        if nowMs - lastSeenMs > staleMs {
            let finished = close(nowMs: nowMs)
            lastSeenMs = nowMs
            open = Open(activity: current.activity, confidence: current.confidence, startMs: nowMs)
            return finished
        }
        lastSeenMs = nowMs
        if nowMs - current.startMs < flushMs { return [] }
        open?.startMs = nowMs
        return [segment(current, end: nowMs)].compactMap { $0 }
    }

    /// Ends whatever is going, at `nowMs` or at the last call when that is long ago.
    public mutating func close(nowMs: Int64) -> [MotionSegment] {
        guard let current = open else { return [] }
        open = nil
        return [segment(current, end: nowMs - lastSeenMs > staleMs ? lastSeenMs : nowMs)].compactMap { $0 }
    }

    private func segment(_ open: Open, end: Int64) -> MotionSegment? {
        end > open.startMs
            ? MotionSegment(tStart: open.startMs, tEnd: end, activity: open.activity, confidence: open.confidence) : nil
    }
}
