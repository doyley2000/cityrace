import Foundation

/// The words and numbers of the result and leaderboard screens, kept out of SwiftUI so they are tested.
public enum ResultText {
    public static let divisions = [("solo", "Solo"), ("team", "Teams")]
    public static let periods = [("all_time", "All time"), ("month", "Month"), ("week", "Week"), ("day", "Today")]

    /// 3725 seconds as "1:02:05".
    public static func clock(_ seconds: Int) -> String {
        let total = max(0, seconds)
        let minutes = total % 3600 / 60
        let rest = total % 60
        return "\(total / 3600):\(minutes < 10 ? "0" : "")\(minutes):\(rest < 10 ? "0" : "")\(rest)"
    }

    /// The line above the time: the rank, or why there is none.
    public static func headline(rank: Int?, eligible: Bool) -> String {
        if let rank { return "Finished, rank \(rank)" }
        return eligible ? "Finished" : "Finished, not ranked"
    }

    /// "0:12:40 (+0:04:10)": the time to a stop, and from the stop before it.
    public static func split(elapsedSeconds: Int, splitSeconds: Int?) -> String {
        guard let splitSeconds else { return clock(elapsedSeconds) }
        return "\(clock(elapsedSeconds)) (+\(clock(splitSeconds)))"
    }

    /// "4 racers, +90 s penalties", or nil when there is nothing to add to a leaderboard row.
    public static func detail(memberCount: Int?, penaltySeconds: Int?) -> String? {
        var parts: [String] = []
        if let memberCount, memberCount > 1 { parts.append("\(memberCount) racers") }
        if let penaltySeconds, penaltySeconds > 0 { parts.append("+\(penaltySeconds) s penalties") }
        return parts.isEmpty ? nil : parts.joined(separator: ", ")
    }
}
