import Testing

@testable import RaceEngine

@Suite struct ScoringTests {
    @Test func rawTimeDropsTheMilliseconds() {
        #expect(Scoring.rawSeconds(finishedMs: 999) == 0)
        #expect(Scoring.rawSeconds(finishedMs: 1000) == 1)
        #expect(Scoring.rawSeconds(finishedMs: 3_599_999) == 3599)
    }

    @Test func adjustedTimeNeverGoesBelowZero() {
        #expect(Scoring.adjusted(rawSeconds: 1200, penaltySeconds: 180, bonusSeconds: 60) == 1320)
        #expect(Scoring.adjusted(rawSeconds: 10, penaltySeconds: 0, bonusSeconds: 600) == 0)
    }

    @Test func leaderboardOrder() {
        let fast = Scoring.Result(adjustedSeconds: 100, penaltySeconds: 30, finishedAtUnix: 50)
        let slow = Scoring.Result(adjustedSeconds: 101, penaltySeconds: 0, finishedAtUnix: 10)
        #expect(Scoring.less(fast, slow, tieBreaker: "fewest_penalties"))
        #expect(!Scoring.less(slow, fast, tieBreaker: "fewest_penalties"))

        let clean = Scoring.Result(adjustedSeconds: 100, penaltySeconds: 0, finishedAtUnix: 90)
        #expect(Scoring.less(clean, fast, tieBreaker: "fewest_penalties"))
        #expect(!Scoring.less(clean, fast, tieBreaker: "earliest_finish"))
        #expect(Scoring.less(fast, clean, tieBreaker: "earliest_finish"))

        let later = Scoring.Result(adjustedSeconds: 100, penaltySeconds: 30, finishedAtUnix: 51)
        #expect(Scoring.less(fast, later, tieBreaker: "fewest_penalties"))
        #expect(!Scoring.less(fast, fast, tieBreaker: "fewest_penalties"))
    }
}
