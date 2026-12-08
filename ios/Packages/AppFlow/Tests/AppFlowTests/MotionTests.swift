import Foundation
import OfflineStore
import Testing

@testable import AppFlow

private func segment(_ start: Int64, _ end: Int64, _ activity: String, _ confidence: String) -> MotionSegment {
    MotionSegment(tStart: start, tEnd: end, activity: activity, confidence: confidence)
}

@Test func coreMotionReadingsBecomeTheContractsActivities() {
    func pick(_ flags: Set<String>) -> String {
        MotionActivity.pick(
            stationary: flags.contains("s"), walking: flags.contains("w"), running: flags.contains("r"),
            cycling: flags.contains("c"), automotive: flags.contains("a"))
    }
    #expect(pick(["s"]) == "stationary")
    #expect(pick(["w"]) == "walking")
    #expect(pick(["r"]) == "running")
    #expect(pick(["c"]) == "cycling")
    #expect(pick(["a"]) == "automotive")
    #expect(pick([]) == "unknown")
    // A car at a red light is both; how the racer travels is what the rules are about.
    #expect(pick(["a", "s"]) == "automotive")
    #expect(pick(["c", "s"]) == "cycling")
    #expect(pick(["w", "r"]) == "running")
    #expect([0, 1, 2, 7, -1].map(MotionActivity.confidence) == ["low", "medium", "high", "high", "low"])
}

@Test func aChangeOfActivityEndsOneSegmentAndStartsTheNext() {
    var tracker = MotionTracker()
    #expect(tracker.onActivity("walking", confidence: "high", nowMs: 1_000).isEmpty)
    #expect(tracker.tick(nowMs: 11_000).isEmpty)
    #expect(
        tracker.onActivity("running", confidence: "medium", nowMs: 21_000) == [
            segment(1_000, 21_000, "walking", "high")
        ]
    )
    // A change of confidence alone is a new segment too: the rules ask for a minimum confidence.
    #expect(
        tracker.onActivity("running", confidence: "high", nowMs: 25_000) == [
            segment(21_000, 25_000, "running", "medium")
        ]
    )
    #expect(tracker.close(nowMs: 40_000) == [segment(25_000, 40_000, "running", "high")])
    #expect(tracker.close(nowMs: 50_000).isEmpty)
    #expect(tracker.tick(nowMs: 60_000).isEmpty)
}

@Test func aLongStretchGoesOutAsSegmentsThatTouch() {
    // Core Motion says "cycling" once; time passing is all that follows.
    var tracker = MotionTracker(flushMs: 30_000)
    var out = tracker.onActivity("cycling", confidence: "high", nowMs: 0)
    for t in stride(from: Int64(10_000), through: 100_000, by: 10_000) { out += tracker.tick(nowMs: t) }
    out += tracker.close(nowMs: 110_000)
    #expect(
        out == [
            segment(0, 30_000, "cycling", "high"), segment(30_000, 60_000, "cycling", "high"),
            segment(60_000, 90_000, "cycling", "high"), segment(90_000, 110_000, "cycling", "high"),
        ])
    // No two segments of an activity start at the same time: the server keys them by their start.
    #expect(Set(out.map(\.tStart)).count == out.count)
}

@Test func unknownIsNotRecordedAndEndsWhatWasGoing() {
    var tracker = MotionTracker()
    #expect(tracker.onActivity("unknown", confidence: "low", nowMs: 0).isEmpty)
    #expect(tracker.onActivity("walking", confidence: "high", nowMs: 5_000).isEmpty)
    #expect(
        tracker.onActivity("unknown", confidence: "medium", nowMs: 9_000) == [segment(5_000, 9_000, "walking", "high")])
    #expect(tracker.close(nowMs: 20_000).isEmpty)
    // Two readings in the same millisecond leave nothing of zero length behind.
    #expect(tracker.onActivity("walking", confidence: "high", nowMs: 30_000).isEmpty)
    #expect(tracker.onActivity("running", confidence: "high", nowMs: 30_000).isEmpty)
}

@Test func aSegmentIsNeverStretchedOverATimeTheAppWasAway() {
    var tracker = MotionTracker(flushMs: 30_000, staleMs: 120_000)
    _ = tracker.onActivity("running", confidence: "high", nowMs: 0)
    #expect(tracker.tick(nowMs: 10_000).isEmpty)
    // Ten minutes with the app in the background: running is only known up to when it was last seen.
    #expect(tracker.tick(nowMs: 610_000) == [segment(0, 10_000, "running", "high")])
    // Core Motion reports only changes, so with no new reading the racer is still running, from now.
    #expect(tracker.tick(nowMs: 620_000).isEmpty)
    #expect(tracker.close(nowMs: 630_000) == [segment(610_000, 630_000, "running", "high")])

    _ = tracker.onActivity("walking", confidence: "high", nowMs: 1_000_000)
    #expect(tracker.tick(nowMs: 1_020_000).isEmpty)
    // A new reading after the gap ends the old activity where it was last seen.
    #expect(
        tracker.onActivity("cycling", confidence: "high", nowMs: 2_000_000)
            == [segment(1_000_000, 1_020_000, "walking", "high")])
    #expect(tracker.close(nowMs: 3_000_000).isEmpty)
}

@Test func theSessionKeepsMotionSegmentsUntilTheRaceEnds() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    #expect(await session.display.recordsMotion)
    func stored() async throws -> [MotionSegment] {
        try await harness.database.pendingMotion(raceID: RaceHarness.raceID, limit: 100).map(\.segment)
    }

    harness.clock.now = 1_000
    try await session.onActivity("walking", confidence: "high")
    harness.clock.now = 20_000
    try await session.onPosition(RaceHarness.at(40.7600, -73.9772))
    #expect(try await stored().isEmpty)

    harness.clock.now = 40_000
    try await session.onActivity("running", confidence: "medium")
    #expect(try await stored() == [segment(1_000, 40_000, "walking", "high")])

    // Positions are the heartbeat: a stretch that goes on is sent on every half minute.
    harness.clock.now = 60_000
    try await session.onPosition(RaceHarness.at(40.7602, -73.9772))
    harness.clock.now = 71_000
    try await session.onPosition(RaceHarness.at(40.7604, -73.9772))
    #expect(try await stored().last == segment(40_000, 71_000, "running", "medium"))

    // The map's time limit is four hours: nothing is recorded past it.
    harness.clock.now = 14_399_000
    try await session.onPosition(RaceHarness.at(40.7606, -73.9772))
    harness.clock.now = 14_400_500
    try await session.onPosition(RaceHarness.at(40.7608, -73.9772))
    try await session.onActivity("cycling", confidence: "high")
    #expect(
        try await stored() == [
            segment(1_000, 40_000, "walking", "high"), segment(40_000, 71_000, "running", "medium"),
            segment(14_399_000, 14_400_000, "running", "medium"),
        ])
}
