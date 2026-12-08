import Foundation
import OfflineStore
import RaceEngine
import Testing

@testable import AppFlow

/// A clock and an id source the tests move by hand.
final class TestClock: @unchecked Sendable {
    var now: Int64 = 0
    var ids = 0

    func nextID() -> UUID {
        ids += 1
        return UUID(uuidString: String(format: "00000000-0000-7000-8000-%012d", ids))!
    }
}

enum Contracts {
    /// A file of `contracts/`, found from this source file.
    static func data(_ path: String) throws -> Data {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<6 { url.deleteLastPathComponent() }
        return try Data(contentsOf: url.appendingPathComponent("contracts").appendingPathComponent(path))
    }

    static func seedBundle() throws -> Data { try data("examples/nyc-midtown-to-the-park.bundle.json") }
}

/// Plays the seed map's bundle: four stops in a line, a numeric question, a multiple choice, a photo
/// and a clue deduction.
struct RaceHarness {
    static let raceID = UUID(uuidString: "0193a5b0-0000-7000-8000-00000000000a")!
    static let start = Date(timeIntervalSince1970: 1_796_731_200)  // 2026-12-08T12:00:00Z
    static let photo = "0193a5b0-0000-7000-8000-00000000aaaa"

    let clock = TestClock()
    let database: OfflineDatabase
    let outbox: GRDBOutbox

    let clockStop = RaceHarness.at(40.75272, -73.97722)
    let lions = RaceHarness.at(40.7531, -73.9817)
    let atlas = RaceHarness.at(40.75898, -73.97738)
    let angel = RaceHarness.at(40.77396, -73.97085)

    init() throws {
        database = try OfflineDatabase.inMemory()
        outbox = GRDBOutbox(database: database)
    }

    static func at(_ lat: Double, _ lng: Double) -> Position {
        Position(lat: lat, lng: lng, accuracyM: 8, capturedAt: start)
    }

    func open(users: [String] = ["me"]) async throws -> RaceSession {
        let clock = clock
        return try await RaceSession(
            raceID: Self.raceID, me: "me", users: users, document: try Contracts.seedBundle(), database: database,
            clock: { clock.now },
            wallClock: { Self.start.addingTimeInterval(Double(clock.now) / 1000) },
            newID: { clock.nextID() })
    }

    /// Stands at `position` long enough for the dwell time of every stop.
    @discardableResult
    func arrive(_ session: RaceSession, _ position: Position) async throws -> RaceDisplay {
        try await session.onPosition(position)
        clock.now += 6_000
        return try await session.onPosition(position)
    }

    func events() async throws -> [[String: Any]] {
        try await outbox.pending(raceID: Self.raceID, limit: 500).map {
            try #require(try JSONSerialization.jsonObject(with: $0.payload) as? [String: Any])
        }
    }

    func settleAll() async throws {
        try await outbox.markSynced(try await outbox.pending(raceID: Self.raceID, limit: 500).map(\.id))
    }
}

@Test func aFreshRaceShowsTheWayToTheFirstStopAndNothingElse() async throws {
    let harness = try RaceHarness()
    let view = try await harness.open().display
    #expect(view.title == "Midtown to the Park")
    #expect(view.stops.map(\.state) == [.visible, .locked, .locked, .locked])
    let current = try #require(view.current)
    #expect(current.title == "The Information Booth Clock")
    #expect(current.clue?.hasPrefix("Start where a million commuters") == true)
    #expect(!current.unlocked)
    #expect(current.challenge == nil)
    #expect(current.distanceM == nil)
    #expect(view.skipPenaltySeconds == 600)
    #expect(view.timeLimitSeconds == 14_400)
    #expect(try await harness.events().isEmpty)
}

@Test func stayingAtAStopUnlocksItAndWalkingThroughDoesNot() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    var view = try await session.onPosition(harness.clockStop)
    #expect(view.current?.unlocked == false)
    #expect(view.current?.distanceM == 0)

    harness.clock.now += 2_000
    try await session.onPosition(harness.lions)  // walked away before the three seconds were up
    harness.clock.now += 2_000
    view = try await session.onPosition(harness.clockStop)
    #expect(view.current?.unlocked == false)

    harness.clock.now += 3_000
    view = try await session.onPosition(harness.clockStop)
    #expect(view.current?.unlocked == true)
    #expect(view.message == "You are here. The challenge is open.")
    let challenge = try #require(view.current?.challenge)
    #expect(challenge.answerFormat == "numeric")
    #expect(challenge.attemptsLeft == 3)
    #expect(challenge.prompt.hasPrefix("Count them"))

    let event = try #require(try await harness.events().first)
    #expect(event["type"] as? String == "stop_unlocked")
    #expect(event["method"] as? String == "geofence")
    #expect(event["stop_id"] as? String == "grand-central-clock")
    #expect(event["monotonic_ms"] as? Int == 7_000)
    #expect(event["occurred_at"] as? String == "2026-12-08T12:00:07Z")
    #expect(event["event_id"] as? String == "00000000-0000-7000-8000-000000000001")
    #expect((event["location"] as? [String: Any])?["accuracy_m"] as? Double == 8)
    #expect(view.unsynced == 1)
    #expect(view.elapsedMs == 7_000)
}

@Test func aWrongAnswerCostsTimeAndTheRightOneOpensTheNextStop() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    try await harness.arrive(session, harness.clockStop)
    var view = try await session.answer(text: "five")
    #expect(view.message == "Not quite. 30 seconds added.")
    #expect(view.penaltySeconds == 30)
    #expect(view.current?.challenge?.attemptsLeft == 2)

    harness.clock.now += 1_000
    view = try await session.answer(text: " Four ")
    #expect(view.message == "Correct!")
    #expect(view.stops.map(\.state) == [.completed, .visible, .locked, .locked])
    #expect(view.current?.title == "The Library Lions")

    let events = try await harness.events()
    #expect(events[1]["type"] as? String == "challenge_attempt")
    #expect(events[1]["attempt"] as? Int == 1)
    #expect(events[1]["answer_text"] as? String == "five")
    #expect(events[1]["client_verdict"] as? String == "incorrect")
    #expect(events[2]["attempt"] as? Int == 2)
    #expect(events[2]["answer_text"] as? String == "Four")
    #expect(events[2]["client_verdict"] as? String == "correct")
}

@Test func runningOutOfAttemptsLeavesOnlyTheSkip() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    try await harness.arrive(session, harness.clockStop)
    for _ in 0..<3 { try await session.answer(text: "9") }
    var view = try await session.answer(text: "4")
    #expect(view.current?.challenge?.attemptsLeft == 0)
    #expect(view.message == "No attempts left on this stop.")
    #expect(try await harness.events().count == 4)  // the refused attempt was not recorded

    view = try await session.skip()
    #expect(view.message == "Stop skipped.")
    #expect(view.stops[0].state == .skipped)
    #expect(view.penaltySeconds == 90 + 600)
    #expect(view.skipPenaltySeconds == nil)  // one skip per race on this map
    #expect(try await harness.events()[4]["type"] as? String == "stop_skipped")
}

@Test func aHintForTheChallengeWaitsForTheStopAndIsPaidForOnce() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    let before = try #require(try await session.display.current?.hints.first)
    #expect(!before.available)
    #expect(before.text == nil)
    #expect(before.penaltySeconds == 60)
    var view = try await session.useHint(0)
    #expect(view.message == "That hint is for the challenge. Reach the stop first.")
    #expect(view.penaltySeconds == 0)

    try await harness.arrive(session, harness.clockStop)
    try await session.useHint(0)
    view = try await session.useHint(0)
    #expect(view.current?.hints.first?.text == "Walk all the way around the booth before you answer.")
    #expect(view.penaltySeconds == 60)
    let events = try await harness.events()
    #expect(events.count == 2)
    #expect(events[1]["type"] as? String == "hint_used")
    #expect(events[1]["hint_index"] as? Int == 0)
}

@Test func iAmHereWorksNearTheStopAtItsPriceAndNotFromFarAway() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    var view = try await session.onPosition(RaceHarness.at(40.7600, -73.9772))  // 800 m north
    #expect(view.current?.manualCheckinPenaltySeconds == nil)
    view = try await session.checkInManually()
    #expect(view.message == "You are too far from this stop to check in by hand.")
    #expect(try await harness.events().isEmpty)

    harness.clock.now += 200_000  // more than the stop's lookback: that far-away fix no longer matters
    view = try await session.onPosition(RaceHarness.at(40.7540, -73.9772))  // 140 m away, outside the 75 m geofence
    #expect(view.current?.manualCheckinPenaltySeconds == 60)
    view = try await session.checkInManually()
    #expect(view.current?.unlocked == true)
    #expect(view.penaltySeconds == 60)
    let event = try #require(try await harness.events().first)
    #expect(event["method"] as? String == "manual")
    #expect((130...150).contains(try #require(event["distance_m"] as? Int)))
}

@Test func aWholeRaceEndsWithTheFinishAndTheClockStops() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    try await harness.arrive(session, harness.clockStop)
    try await session.answer(text: "4")
    harness.clock.now += 600_000
    var view = try await harness.arrive(session, harness.lions)
    #expect(view.current?.challenge?.choices.count == 4)
    try await session.answer(choiceID: "patience-fortitude")
    harness.clock.now += 600_000
    view = try await harness.arrive(session, harness.atlas)
    #expect(view.current?.challenge?.type == "photo")
    view = try await session.answer()  // a photo challenge needs a photo
    #expect(view.stops[2].state == .unlocked)
    try await session.answer(mediaID: RaceHarness.photo)
    harness.clock.now += 900_000
    view = try await harness.arrive(session, harness.angel)
    #expect(view.current?.challenge?.clues.count == 3)
    view = try await session.answer(text: "The Croton Aqueduct")

    #expect(view.message == "Correct. You have finished!")
    #expect(view.current == nil)
    #expect(view.finish == Finish(rawSeconds: 2_124, penaltySeconds: 0, bonusSeconds: 0, adjustedSeconds: 2_124))
    // Events never share a millisecond: unlock, answer, finish.
    #expect(view.elapsedMs == 2_124_002)
    harness.clock.now += 60_000
    #expect(try await session.refreshed().elapsedMs == 2_124_002)

    let events = try await harness.events()
    #expect(
        events.map { $0["type"] as? String } == [
            "stop_unlocked", "challenge_attempt", "stop_unlocked", "challenge_attempt", "stop_unlocked",
            "challenge_attempt", "stop_unlocked", "challenge_attempt", "race_finished",
        ])
    #expect(events[5]["media_id"] as? String == RaceHarness.photo)
    #expect(events[8]["final_stop_id"] as? String == "bethesda-angel")

    try await session.skip()  // nothing happens after the finish
    #expect(try await harness.events().count == 9)
}

@Test func aRaceInPlaySurvivesTheAppBeingKilled() async throws {
    let harness = try RaceHarness()
    let first = try await harness.open()
    try await harness.arrive(first, harness.clockStop)
    try await first.answer(text: "7")
    var before = try await first.useHint(0)

    var again = try await harness.open().display
    #expect(again.penaltySeconds == 90)
    let current = try #require(again.current)
    #expect(current.unlocked)
    #expect(current.challenge?.attemptsLeft == 2)
    #expect(current.hints.first?.text != nil)
    before.current = nil
    before.message = nil
    again.current = nil
    #expect(before == again)
}

@Test func theServersSnapshotWinsOnceItHasSeenEverything() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    try await harness.arrive(session, harness.clockStop)
    try await session.answer(text: "4")
    // The server graded the answer as wrong (say the map's answer was corrected after the bundle was made).
    let snapshot = Data(
        """
        {"id":"race-1","status":"in_progress","started_at":"2026-12-08T12:00:00Z","penalty_seconds":30,"bonus_seconds":0,
         "stops":[
          {"stop_id":"grand-central-clock","state":"unlocked","unlocked_at":"2026-12-08T12:00:06Z","unlock_method":"geofence",
           "attempts":1,"hints_used":0,"penalty_seconds":30,"checkin_satisfied_user_ids":["me"]},
          {"stop_id":"nypl-lions","state":"locked","attempts":0,"hints_used":0,"penalty_seconds":0},
          {"stop_id":"atlas-rockefeller","state":"locked","attempts":0,"hints_used":0,"penalty_seconds":0},
          {"stop_id":"bethesda-angel","state":"locked","attempts":0,"hints_used":0,"penalty_seconds":0}],
         "penalties":[{"id":"p1","reason":"wrong_answer","seconds":30,"stop_id":"grand-central-clock","user_id":"me",
           "source_event_id":"event-2"}]}
        """.utf8)

    // Two events are still in the outbox: the snapshot is older than they are.
    var view = try await session.reconcile(snapshot)
    #expect(view.stops[0].state == .completed)

    let refused = try #require(try await harness.outbox.pending(raceID: RaceHarness.raceID, limit: 10).last)
    try await harness.settleAll()
    view = try await session.reconcile(snapshot, rejected: [RejectedEvent(id: refused.id, code: "invalid_payload")])
    #expect(view.stops.map(\.state) == [.unlocked, .locked, .locked, .locked])
    #expect(view.penaltySeconds == 30)
    #expect(view.current?.challenge?.attemptsLeft == 2)
    #expect(view.unsynced == 0)
    #expect(view.message?.hasPrefix("The server did not accept everything") == true)
    #expect(try await harness.open().display.penaltySeconds == 30)  // and it is what a restart sees
}

@Test func aTeamMatesProgressArrivesWithTheSnapshot() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open(users: ["me", "sam"])
    var view = try await harness.arrive(session, harness.clockStop)
    #expect(view.message == "Checked in. Waiting for your team.")
    #expect(view.current?.waitingForTeam == true)
    #expect(view.current?.unlocked == false)

    try await harness.settleAll()
    view = try await session.reconcile(
        Data(
            """
            {"status":"in_progress","started_at":"2026-12-08T12:00:00Z","bonus_seconds":0,"penalties":[],
             "stops":[{"stop_id":"grand-central-clock","state":"unlocked","unlocked_at":"2026-12-08T12:00:20Z",
               "unlock_method":"team_rule","attempts":0,"hints_used":0,"penalty_seconds":0,
               "checkin_satisfied_user_ids":["me","sam"]}]}
            """.utf8))
    #expect(view.current?.unlocked == true)
    #expect(view.current?.challenge != nil)
}

@Test func aFinishTheServerRefusedIsSentAgain() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    for (position, answer) in [
        (harness.clockStop, "4"), (harness.lions, ""), (harness.atlas, ""), (harness.angel, "croton"),
    ] {
        try await harness.arrive(session, position)
        try await session.answer(text: answer, choiceID: "patience-fortitude", mediaID: RaceHarness.photo)
    }
    #expect(try await session.display.finish != nil)
    #expect(try await harness.events().count == 9)
    try await harness.settleAll()
    harness.clock.now += 30_000
    let stops = ["grand-central-clock", "nypl-lions", "atlas-rockefeller", "bethesda-angel"]
        .map { #"{"stop_id":"\#($0)","state":"completed","attempts":1,"hints_used":0,"penalty_seconds":0}"# }
        .joined(separator: ",")
    let view = try await session.reconcile(
        Data(
            #"{"status":"in_progress","started_at":"2026-12-08T12:00:00Z","bonus_seconds":0,"penalties":[],"stops":[\#(stops)]}"#
                .utf8))
    let waiting = try await harness.events()
    #expect(waiting.count == 1)
    #expect(waiting[0]["type"] as? String == "race_finished")
    #expect(view.finish?.rawSeconds == 54)
    #expect(view.unsynced == 1)
}

@Test func aRaceTheServerClosedStopsTakingActions() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    var view = try await session.reconcile(
        Data(#"{"status":"abandoned","started_at":"2026-12-08T12:00:00Z","stops":[]}"#.utf8))
    #expect(view.closed)
    #expect(view.current == nil)
    view = try await harness.arrive(session, harness.clockStop)
    #expect(try await harness.events().isEmpty)
}

@Test func timeRunsOutAtTheMapsLimit() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    try await harness.arrive(session, harness.clockStop)
    harness.clock.now = 14_400_001
    let view = try await session.answer(text: "4")
    #expect(view.message == "Time is up.")
    #expect(view.current == nil)
    #expect(try await harness.events().count == 1)
}

@Test func breadcrumbsKeepToTheMapsIntervalAndDistance() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    try await session.onPosition(RaceHarness.at(40.7600, -73.9772))
    harness.clock.now += 5_000
    try await session.onPosition(RaceHarness.at(40.7610, -73.9772))  // too soon
    harness.clock.now += 10_000
    try await session.onPosition(RaceHarness.at(40.76001, -73.9772))  // late enough but has not moved 15 m
    harness.clock.now += 1_000
    try await session.onPosition(RaceHarness.at(40.7610, -73.9772))
    #expect(try await harness.database.pendingBreadcrumbCount(raceID: RaceHarness.raceID) == 2)
}

@Test func aChallengeFromANewerSchemaPlaysItsFallback() throws {
    let content = try RaceContent.parse(
        Data(
            """
            {"map":{"title":"Plain title"},"stops":[{"id":"s1","title":{"es-US":"Parada","en-US":"Stop"},
             "challenge":{"type":"vision_photo","prompt":"new",
              "fallback_challenge":{"type":"question","prompt":"old","answer_format":"free_text"}}}]}
            """.utf8))
    #expect(content.title == "Plain title")
    let stop = try #require(content.stops.first)
    #expect(stop.title == "Stop")  // no default locale: the first by name
    #expect(stop.challengeType == "question")
    #expect(stop.prompt == "old")
    #expect(content.breadcrumbIntervalSeconds == 10)
}

@Test func theRaceClockIsAnchoredOnceAndThenFollowsTheMonotonicClock() {
    let monotonic = TestClock()
    monotonic.now = 5_000
    let clock = AnchoredClock(startedAtMs: 1_000_000, wallNowMs: 1_090_000) { monotonic.now }
    #expect(clock.nowMs() == 90_000)
    monotonic.now += 2_500
    #expect(clock.nowMs() == 92_500)
    // A wall clock that is behind the server's start never gives a negative time.
    #expect(AnchoredClock(startedAtMs: 1_000_000, wallNowMs: 999_000) { 7 }.nowMs() == 0)
}

@Test func eventIdsAreVersion7UuidsInTimeOrder() {
    let ids = (0..<50).map { _ in UUIDv7.next().uuidString.lowercased() }
    let pattern = /[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}/
    #expect(ids.allSatisfy { $0.wholeMatch(of: pattern) != nil })
    #expect(Set(ids).count == 50)
    #expect(ids == ids.sorted())
}

@Test func aStopTellsItsStoryOnArrivalAndGivesItsRewardWhenItIsDone() async throws {
    let harness = try RaceHarness()
    let session = try await harness.open()
    // Nothing of the story is shown on the way there.
    var view = await session.display
    #expect(view.current?.arrival.isEmpty == true)
    #expect(view.reward == nil)

    view = try await harness.arrive(session, harness.clockStop)
    let audio = try #require(view.current?.arrival.first)
    #expect(view.current?.arrival.count == 1)
    #expect(audio.type == StoryCard.audio)
    #expect(audio.heading == "Listen: a ceiling full of backwards stars")
    #expect(audio.assetID == "audio-grand-central-intro")
    #expect(audio.mimeType == "audio/mp4")
    #expect(audio.description?.hasPrefix("Welcome to Grand Central Terminal") == true)
    #expect(!audio.autoplay)

    // A wrong answer earns nothing; the right one brings the stop's completion cards.
    #expect(try await session.answer(text: "five").reward == nil)
    harness.clock.now += 1_000
    let reward = try #require(try await session.answer(text: "4").reward)
    #expect(reward.stopID == "grand-central-clock")
    #expect(reward.cards.map(\.type) == [StoryCard.text])
    #expect(reward.cards.first?.body?.hasPrefix("Each face is made of opal") == true)
    // It stays while the racer walks on, and survives nothing else: a reopened race shows none.
    harness.clock.now += 1_000
    #expect(try await session.onPosition(RaceHarness.at(40.7530, -73.9790)).reward == reward)
    let reopened = try await harness.open()
    #expect(await reopened.display.reward == nil)

    // Arriving at the next stop puts its story in the place of the last reward.
    view = try await harness.arrive(session, harness.lions)
    #expect(view.reward == nil)
    #expect(view.current?.arrival.first?.heading == "Guardians of the stacks")

    // The racer can also put a reward away.
    harness.clock.now += 1_000
    #expect(try await session.answer(choiceID: "patience-fortitude").reward?.stopID == "nypl-lions")
    #expect(try await session.dismissReward().reward == nil)

    // A skipped stop gives nothing.
    harness.clock.now += 1_000
    #expect(try await session.skip().reward == nil)
}

@Test func cardsThisBuildCannotShowAreLeftOut() throws {
    let document = """
        {"map": {"default_locale": "en-US"},
         "assets": [{"id": "pic", "kind": "image", "mime_type": "image/jpeg", "alt_text": {"en-US": "A lion."}}],
         "stops": [{"id": "s1", "title": "One", "challenge": {"type": "photo"},
           "arrival_cards": [
             {"type": "image", "asset_id": "pic", "caption": {"en-US": "Patience"}},
             {"type": "hologram", "asset_id": "pic"},
             {"type": "text"},
             {"type": "audio", "asset_id": "gone", "autoplay": true}
           ]}]}
        """
    let stop = try #require(try RaceContent.parse(Data(document.utf8)).stops.first)
    #expect(
        stop.arrival == [
            StoryCard(
                type: StoryCard.image, body: "Patience", assetID: "pic", mimeType: "image/jpeg", description: "A lion."),
            // An asset the bundle does not list still makes a card; it just has no file to show.
            StoryCard(type: StoryCard.audio, assetID: "gone", autoplay: true),
        ])
    #expect(stop.completion.isEmpty)
}
