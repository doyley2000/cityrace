/// Time arithmetic for results and leaderboards. The server's numbers are authoritative; these match them.
public enum Scoring {
    /// Whole seconds from the start to the finish, from the monotonic clock (ADR-0003).
    public static func rawSeconds(finishedMs: Int64) -> Int { Int(finishedMs / 1000) }

    /// Raw time plus penalties minus bonuses, never below zero.
    public static func adjusted(rawSeconds: Int, penaltySeconds: Int, bonusSeconds: Int) -> Int {
        max(0, rawSeconds + penaltySeconds - bonusSeconds)
    }

    public struct Result: Sendable, Equatable {
        public let adjustedSeconds: Int
        public let penaltySeconds: Int
        public let finishedAtUnix: Int64

        public init(adjustedSeconds: Int, penaltySeconds: Int, finishedAtUnix: Int64) {
            self.adjustedSeconds = adjustedSeconds
            self.penaltySeconds = penaltySeconds
            self.finishedAtUnix = finishedAtUnix
        }
    }

    /// Leaderboard order: lower adjusted time first; ties go to fewer penalties unless
    /// `tieBreaker` is `earliest_finish`, then to the earlier finish.
    public static func less(_ a: Result, _ b: Result, tieBreaker: String) -> Bool {
        if a.adjustedSeconds != b.adjustedSeconds { return a.adjustedSeconds < b.adjustedSeconds }
        if tieBreaker != "earliest_finish" && a.penaltySeconds != b.penaltySeconds {
            return a.penaltySeconds < b.penaltySeconds
        }
        return a.finishedAtUnix < b.finishedAtUnix
    }
}
