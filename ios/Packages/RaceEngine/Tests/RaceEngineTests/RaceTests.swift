import Foundation
import Testing

@testable import RaceEngine

@Suite struct RaceTests {
    /// The state in the shape of `expected` in the scenario file.
    private func snapshot(_ race: Race, results: [JSONValue]) -> JSONValue {
        let s = race.state
        let stops = s.stops.map { stop -> JSONValue in
            var fields: [String: JSONValue] = [
                "stop_id": .string(stop.stopID),
                "state": .string(stop.state.rawValue),
                "attempts": .int(stop.attempts),
                "hints_used": .int(stop.hintsUsed),
                "penalty_seconds": .int(stop.penaltySeconds),
                "checkin_satisfied_user_ids": .array(stop.checkedIn.map(JSONValue.string)),
            ]
            if let method = stop.unlockMethod { fields["unlock_method"] = .string(method) }
            if let ms = stop.unlockedMs { fields["unlocked_ms"] = .int(ms) }
            if let ms = stop.completedMs { fields["completed_ms"] = .int(ms) }
            return .object(fields)
        }
        let penalties = s.penalties.map { p -> JSONValue in
            .object([
                "reason": .string(p.reason), "seconds": .int(p.seconds), "stop_id": .string(p.stopID),
                "user": .string(p.user), "source_event_id": .string(p.sourceEventID),
            ])
        }
        var out: [String: JSONValue] = [
            "results": .array(results),
            "stops": .array(stops),
            "penalties": .array(penalties),
            "penalty_seconds": .int(s.penaltySeconds),
            "bonus_seconds": .int(s.bonusSeconds),
            "skips_used": .int(s.skips),
            "finished": .bool(s.finished),
        ]
        if let finishedMs = s.finishedMs {
            out["finished_ms"] = .int(finishedMs)
            out["raw_elapsed_seconds"] = .int(s.rawSeconds)
            out["adjusted_elapsed_seconds"] = .int(s.adjustedSeconds)
        }
        return .object(out)
    }

    @Test func scoringScenarios() throws {
        let scenarios = try Vectors.example("scoring-scenarios.json")["scenarios"].items
        #expect(scenarios.count >= 16)
        let encoder = JSONEncoder()
        let decoder = JSONDecoder()
        for scenario in scenarios {
            let name = scenario["name"].string
            let definition = try MapDefinition.parse(scenario["map"].data())
            var race = Race(definition: definition, users: scenario["users"].items.map(\.string))
            var results: [JSONValue] = []
            for raw in scenario["events"].items {
                let event = try decoder.decode(Event.self, from: raw.data())
                // Store and reload between events: the state must survive a round trip.
                let before = race.state
                let stored = try encoder.encode(before)
                race = try Race(definition: definition, resuming: decoder.decode(RaceState.self, from: stored))
                #expect(race.state == before, "\(name) \(event.id): the state changed in storage")
                let rejection = race.apply(event)
                if event.type == Event.refresh { continue }
                var result: [String: JSONValue] = [
                    "event_id": .string(event.id), "result": .string(rejection == nil ? "accepted" : "rejected"),
                ]
                if let rejection {
                    result["code"] = .string(rejection.rawValue)
                    #expect(race.state == before, "\(name) \(event.id): a rejected event changed the state")
                }
                results.append(.object(result))
            }
            let got = snapshot(race, results: results).fields
            let want = scenario["expected"].fields
            for (key, value) in want {
                #expect(got[key] == value, "\(name): \(key)")
            }
            #expect(Set(got.keys) == Set(want.keys), "\(name)")
        }
    }

    private let twoStops = """
        {"route":{"mode":"linear"},"rules":{"scoring":{"time_limit_seconds":600,"wrong_answer_penalty_seconds":0}},
         "stops":[{"id":"a","location":{"lat":0,"lng":0},"challenge":{"type":"vision_photo","max_attempts":9,
           "fallback_challenge":{"type":"photo","max_attempts":1}}},
           {"id":"b","location":{"lat":0,"lng":0},"challenge":{"type":"question"}}]}
        """

    @Test func edges() throws {
        #expect(throws: DecodingError.self) { try MapDefinition.parse(Data("{".utf8)) }
        let definition = try MapDefinition.parse(Data(twoStops.utf8))
        #expect(throws: Race.ResumeError.stopCountMismatch(state: 0, map: 2)) {
            try Race(definition: definition, resuming: RaceState())
        }

        var race = Race(definition: definition, users: ["u1"])
        #expect(race.timeLimitMs == 600_000)
        #expect(!race.state.finished)
        #expect(!race.finishable)
        #expect(race.state.stops.map(\.state) == [.visible, .locked])

        let here = Fix()
        let steps: [(Event, Rejection?)] = [
            (Event(type: "teleport", stopID: "a"), .invalidPayload),
            (Event(type: Event.stopUnlocked, stopID: "nowhere"), .unknownStop),
            (Event(type: Event.stopUnlocked, stopID: "b", method: "geofence", fix: here), .outOfOrder),
            (Event(type: Event.stopUnlocked, stopID: "a", method: "wormhole", fix: here), .invalidPayload),
            (Event(type: Event.stopUnlocked, stopID: "a", method: "geofence"), .invalidPayload),
            (Event(type: Event.challengeAttempt, user: "u1", stopID: "a", mediaID: "m"), .stopLocked),
            (Event(type: Event.stopUnlocked, user: "u1", stopID: "a", method: "geofence", fix: here), nil),
            // The unknown challenge type plays its fallback: a photo with one attempt.
            (Event(type: Event.challengeAttempt, user: "u1", stopID: "a"), .invalidPayload),
            (Event(type: Event.challengeAttempt, user: "u1", stopID: "a", correct: true, mediaID: "m"), nil),
            (Event(type: Event.challengeAttempt, user: "u1", stopID: "a", mediaID: "m"), .outOfOrder),
            (Event(type: Event.stopUnlocked, user: "u1", stopID: "a", method: "geofence", fix: here), nil),
            (Event(type: Event.movementWarningAck), nil),
            (Event(type: Event.raceFinished), .outOfOrder),
            (Event(type: Event.stopUnlocked, user: "u1", stopID: "b", method: "geofence", fix: here), nil),
            (Event(type: Event.refresh), nil),
            // A zero penalty is not recorded.
            (Event(type: Event.challengeAttempt, user: "u1", stopID: "b"), nil),
            (Event(type: Event.stopSkipped, user: "u1", stopID: "b"), nil),
            (Event(type: Event.raceFinished, monotonicMs: 600_001), .afterFinish),
            (Event(type: Event.raceFinished, monotonicMs: 599_999), nil),
            (Event(type: Event.movementWarningAck), .afterFinish),
        ]
        for (i, step) in steps.enumerated() {
            #expect(race.apply(step.0) == step.1, "step \(i)")
        }
        #expect(race.state.penalties.map(\.reason) == ["skip"])
        #expect(race.state.stops[1].attempts == 1)
        #expect(race.state.rawSeconds == 599)
        #expect(race.state.adjustedSeconds == 1199)
    }

    @Test func attemptsRunOut() throws {
        let json = twoStops.replacingOccurrences(of: "vision_photo", with: "photo")
            .replacingOccurrences(of: "\"max_attempts\":9", with: "\"max_attempts\":2")
        var race = Race(definition: try MapDefinition.parse(Data(json.utf8)), users: ["u1"])
        let attempt = Event(type: Event.challengeAttempt, user: "u1", stopID: "a", mediaID: "m")
        #expect(
            race.apply(Event(type: Event.stopUnlocked, user: "u1", stopID: "a", method: "geofence", fix: Fix())) == nil)
        #expect(race.apply(attempt) == nil)
        #expect(race.apply(attempt) == nil)
        #expect(race.apply(attempt) == .attemptsExhausted)
        #expect(race.state.stops[0].attempts == 2)
    }

    @Test func geofenceCheckForTheMapScreen() throws {
        let json = """
            {"rules":{"verification":{"geofence_radius_m":50}},"stops":[
              {"id":"pin","location":{"lat":40.75272,"lng":-73.97722}},
              {"id":"box","location":{"lat":40.7739,"lng":-73.9708},"geofence":{"shape":"polygon","polygon":[
                {"lat":40.7745,"lng":-73.9716},{"lat":40.7745,"lng":-73.97},{"lat":40.7733,"lng":-73.97},
                {"lat":40.7733,"lng":-73.9716},{"lat":40.7745,"lng":-73.9716}]}}]}
            """
        let race = Race(definition: try MapDefinition.parse(Data(json.utf8)), users: ["u1"])
        #expect(race.insideGeofence(stopID: "pin", fix: Fix(lat: 40.75272, lng: -73.97722, accuracyM: 5)))
        #expect(!race.insideGeofence(stopID: "pin", fix: Fix(lat: 40.7545, lng: -73.97722, accuracyM: 5)))
        #expect(race.insideGeofence(stopID: "box", fix: Fix(lat: 40.7739, lng: -73.9708, accuracyM: 10)))
        #expect(!race.insideGeofence(stopID: "box", fix: Fix(lat: 40.78, lng: -73.9708, accuracyM: 10)))
        #expect(!race.insideGeofence(stopID: "nowhere", fix: Fix()))
    }

    @Test func splits() {
        let state = RaceState(stops: [
            StopProgress(stopID: "a", state: .completed, completedMs: 300_500),
            StopProgress(stopID: "b", state: .skipped),
            StopProgress(stopID: "c", state: .completed, completedMs: 90_000),
            StopProgress(stopID: "d", state: .unlocked),
        ])
        #expect(
            state.splits() == [
                Split(stopID: "c", elapsedSeconds: 90, splitSeconds: 90),
                Split(stopID: "a", elapsedSeconds: 300, splitSeconds: 210),
            ])
        #expect(RaceState().splits().isEmpty)
    }
}
