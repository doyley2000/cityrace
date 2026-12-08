import Foundation
import OfflineStore
import RaceEngine

/// The race clock: the time since the server-stamped start is estimated once from the wall clock,
/// and from then on only the device's monotonic clock moves it (ADR-0003).
public struct AnchoredClock: Sendable {
    private let offset: Int64
    private let monotonicMs: @Sendable () -> Int64

    public init(startedAtMs: Int64, wallNowMs: Int64, monotonicMs: @escaping @Sendable () -> Int64) {
        offset = max(0, wallNowMs - startedAtMs) - monotonicMs()
        self.monotonicMs = monotonicMs
    }

    /// Milliseconds since the race started.
    public func nowMs() -> Int64 { offset + monotonicMs() }
}

/// UUIDv7 ids (CLAUDE.md §3.6). Ids made by this process always increase: the 48-bit millisecond
/// time and the 12 bits after it work as one counter that never goes back.
public enum UUIDv7 {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var last: UInt64 = 0

    public static func next() -> UUID {
        lock.lock()
        defer { lock.unlock() }
        last = max(UInt64(Date().timeIntervalSince1970 * 1000) << 12, last + 1)
        var b = [UInt8](repeating: 0, count: 16)
        let ms = last >> 12
        for i in 0..<6 { b[i] = UInt8(truncatingIfNeeded: ms >> UInt64(8 * (5 - i))) }
        b[6] = 0x70 | UInt8((last >> 8) & 0x0F)
        b[7] = UInt8(last & 0xFF)
        for i in 8..<16 { b[i] = UInt8.random(in: 0...255) }
        b[8] = (b[8] & 0x3F) | 0x80
        return UUID(
            uuid: (b[0], b[1], b[2], b[3], b[4], b[5], b[6], b[7], b[8], b[9], b[10], b[11], b[12], b[13], b[14], b[15])
        )
    }
}

/// One race in play on this device, offline-first (CLAUDE.md §4): every action is applied to the
/// local engine, written to the outbox and saved before the screen changes. Nothing here waits
/// for the network. The server grades everything again on sync and `reconcile` takes its word.
///
/// Actions run one at a time, in the order they were made. Each returns what the screen shows next.
public actor RaceSession {
    public nonisolated let raceID: UUID
    private let me: String
    private let content: RaceContent
    private var race: Race
    private let database: OfflineDatabase
    private let outbox: GRDBOutbox
    private let clock: @Sendable () -> Int64
    private let wallClock: @Sendable () -> Date
    private let newID: @Sendable () -> UUID

    private var tail: Task<Void, Never>?
    private var selected: String?
    private var message: String?
    private var closed = false
    private var last: Position?
    private var recent: [(position: Position, ms: Int64)] = []
    private var insideSince: [String: Int64] = [:]
    private var lastCrumb: (point: Point, ms: Int64)?
    private var lastEventMs: Int64 = -1
    private var finishRetries = 0
    private var motion = MotionTracker()
    // Stops seen completed so far; nil until the first look, so a race picked up again shows no old reward.
    private var completed: Set<String>?
    private var reward: Reward?

    /// What the screen shows now.
    public private(set) var display: RaceDisplay

    /// Opens the race for the racer `me`: picks up where a killed app left off, or starts fresh for
    /// `users`. `document` is the bundle's map document; throws when it cannot be read.
    public init(
        raceID: UUID,
        me: String,
        users: [String],
        document: Data,
        database: OfflineDatabase,
        clock: @escaping @Sendable () -> Int64,
        wallClock: @escaping @Sendable () -> Date = { Date() },
        newID: @escaping @Sendable () -> UUID = { UUIDv7.next() }
    ) async throws {
        let definition = try MapDefinition.parse(document)
        let content = try RaceContent.parse(document)
        var race = Race(definition: definition, users: users)
        if let saved = try await database.raceState(raceID: raceID),
            let state = try? JSONDecoder().decode(RaceState.self, from: saved),
            let resumed = try? Race(definition: definition, resuming: state)
        {
            race = resumed
        }
        self.raceID = raceID
        self.me = me
        self.content = content
        self.race = race
        self.database = database
        self.outbox = GRDBOutbox(database: database)
        self.clock = clock
        self.wallClock = wallClock
        self.newID = newID
        self.display = RaceDisplay(title: content.title, stops: [])
        try await publish()
    }

    // MARK: Positions

    /// A new position: leaves a breadcrumb and unlocks a stop the racer has stayed at long enough.
    @discardableResult
    public func onPosition(_ position: Position) async throws -> RaceDisplay {
        try await exclusive { session in
            let now = session.clock()
            session.last = position
            session.recent.append((position, now))
            session.recent.removeAll { now - $0.ms > Self.recentMs }
            if session.over(now) {
                try await session.keep(session.motion.close(nowMs: session.raceEnd(now)))
            } else {
                try await session.keep(session.motion.tick(nowMs: now))
                try await session.breadcrumb(position, now)
                let fix = Fix(lat: position.lat, lng: position.lng, accuracyM: position.accuracyM)
                let waiting = session.race.state.stops.filter {
                    $0.state == .visible && !$0.checkedIn.contains(session.me)
                }
                for stop in waiting {
                    guard session.race.insideGeofence(stopID: stop.stopID, fix: fix) else {
                        session.insideSince[stop.stopID] = nil
                        continue
                    }
                    let since = session.insideSince[stop.stopID] ?? now
                    session.insideSince[stop.stopID] = since
                    let dwell = Int64(session.content.stop(stop.stopID)?.dwellSeconds ?? 0) * 1000
                    if now - since >= dwell {
                        _ = try await session.unlock(
                            stop.stopID, method: Event.methodGeofence, from: position, now: now)
                    }
                }
            }
            return try await session.publish()
        }
    }

    /// What Core Motion says the racer is doing: one of the contract's `Activity` values, with
    /// `low`, `medium` or `high` confidence. Kept as motion segments for the server, which judges
    /// the map's movement rules; nothing is judged on the phone.
    public func onActivity(_ activity: String, confidence: String) async throws {
        try await exclusive { session in
            guard session.content.recordMotion else { return }
            let now = session.clock()
            if session.over(now) {
                try await session.keep(session.motion.close(nowMs: session.raceEnd(now)))
            } else {
                try await session.keep(session.motion.onActivity(activity, confidence: confidence, nowMs: now))
            }
        }
    }

    /// No motion is recorded past the end of the race.
    private func raceEnd(_ now: Int64) -> Int64 {
        let end = min(now, race.state.finishedMs ?? now)
        return race.timeLimitMs > 0 ? min(end, race.timeLimitMs) : end
    }

    private func keep(_ segments: [MotionSegment]) async throws {
        for segment in segments { try await database.appendMotion(segment, raceID: raceID) }
    }

    private func breadcrumb(_ position: Position, _ now: Int64) async throws {
        let point = Point(lat: position.lat, lng: position.lng)
        if let previous = lastCrumb {
            if now - previous.ms < Int64(content.breadcrumbIntervalSeconds) * 1000 { return }
            if Geo.haversine(previous.point, point) < content.breadcrumbMinDistanceM { return }
        }
        lastCrumb = (point, now)
        let speed = position.speedMps.flatMap { $0 >= 0 ? $0 : nil }
        try await database.appendBreadcrumb(
            Breadcrumb(t: now, lat: position.lat, lng: position.lng, acc: position.accuracyM, spd: speed),
            raceID: raceID)
    }

    private func unlock(_ stopID: String, method: String, from position: Position, now: Int64) async throws
        -> Rejection?
    {
        guard let stop = definition(stopID) else { return .unknownStop }
        let event = Event(
            id: key(newID()), type: Event.stopUnlocked, user: me, monotonicMs: now, stopID: stopID, method: method,
            fix: Fix(lat: position.lat, lng: position.lng, accuracyM: position.accuracyM))
        let rejection = try await record(
            event,
            wire: [
                "stop_id": stopID,
                "method": method,
                "distance_m": Int(Geo.haversine(stop.location, Point(lat: position.lat, lng: position.lng)).rounded()),
                "location": [
                    "lat": position.lat, "lng": position.lng, "accuracy_m": position.accuracyM,
                    "captured_at": Self.timestamp(position.capturedAt),
                ] as [String: Any],
            ])
        if rejection == nil {
            insideSince[stopID] = nil
            selected = stopID
            reward = nil  // the next stop's story takes the place of the last one's
            message =
                progress(stopID)?.state == .unlocked
                ? "You are here. The challenge is open." : "Checked in. Waiting for your team."
        }
        return rejection
    }

    // MARK: Actions

    /// The racer has read what the completed stop gave them.
    @discardableResult
    public func dismissReward() async throws -> RaceDisplay {
        try await exclusive { session in
            session.reward = nil
            return try await session.publish()
        }
    }

    /// Looks at another open stop (non-linear routes).
    @discardableResult
    public func select(_ stopID: String) async throws -> RaceDisplay {
        try await exclusive { session in
            session.selected = stopID
            session.message = nil
            return try await session.publish()
        }
    }

    /// "I'm here": checks in from the closest recent position, when the map allows it from there.
    @discardableResult
    public func checkInManually() async throws -> RaceDisplay {
        try await act { session, now in
            guard let stop = session.current() else { return }
            guard let from = session.manualPosition(stop.stopID, now) else {
                session.message = "You are too far from this stop to check in by hand."
                return
            }
            if try await session.unlock(stop.stopID, method: Event.methodManual, from: from, now: now) != nil {
                session.message = "You cannot check in by hand here."
            }
        }
    }

    /// Answers the open challenge: free text or a number in `text`, a choice in `choiceID`, a photo in `mediaID`.
    @discardableResult
    public func answer(text: String = "", choiceID: String = "", mediaID: String = "") async throws -> RaceDisplay {
        try await act { session, now in
            guard let stop = session.current(), stop.state == .unlocked,
                let challenge = session.definition(stop.stopID)?.challenge
            else { return }
            if challenge.type == Challenge.photo && mediaID.isEmpty { return }
            let given = text.trimmingCharacters(in: .whitespacesAndNewlines)
            let grade = Grading.grade(challenge, answerText: given, choiceID: choiceID)
            let event = Event(
                id: session.key(session.newID()), type: Event.challengeAttempt, user: session.me, monotonicMs: now,
                stopID: stop.stopID, correct: grade == .correct, mediaID: mediaID)
            var wire: [String: Any] = ["stop_id": stop.stopID, "attempt": stop.attempts + 1]
            if !given.isEmpty { wire["answer_text"] = String(given.prefix(Self.maxAnswer)) }
            if !choiceID.isEmpty { wire["choice_id"] = choiceID }
            if !mediaID.isEmpty { wire["media_id"] = mediaID }
            wire["client_verdict"] = grade == .correct ? "correct" : grade == .wrong ? "incorrect" : "pending"
            // An answer the device cannot grade is sent as it is; the stop moves when the server has graded it.
            let rejection = try await session.record(event, applyLocally: grade != .pending, wire: wire)
            let cost = session.race.definition.rules.scoring.wrongAnswerPenaltySeconds ?? Self.defaultWrongAnswer
            if rejection == .attemptsExhausted {
                session.message = "No attempts left on this stop."
            } else if rejection != nil {
                session.message = "That is not possible right now."
            } else if grade == .pending {
                session.message = "Your answer will be checked as soon as you are online."
            } else if grade == .wrong {
                session.message = cost > 0 ? "Not quite. \(cost) seconds added." : "Not quite. Try again."
            } else if session.race.state.finished {
                session.message = "Correct. You have finished!"
            } else if session.progress(stop.stopID)?.state != .completed {
                session.message = "Correct. Waiting for your teammates to answer."
            } else {
                session.message = "Correct!"
            }
        }
    }

    /// Buys a hint. Buying it again costs nothing.
    @discardableResult
    public func useHint(_ index: Int) async throws -> RaceDisplay {
        try await act { session, now in
            guard let stop = session.current() else { return }
            session.message = nil
            if stop.hints.contains(index) { return }  // already bought: nothing to record
            let event = Event(
                id: session.key(session.newID()), type: Event.hintUsed, user: session.me, monotonicMs: now,
                stopID: stop.stopID, hintIndex: index)
            let rejection = try await session.record(event, wire: ["stop_id": stop.stopID, "hint_index": index])
            session.message = rejection == nil ? nil : "That hint is for the challenge. Reach the stop first."
        }
    }

    /// Gives up on the stop in play, at the map's price.
    @discardableResult
    public func skip() async throws -> RaceDisplay {
        try await act { session, now in
            guard let stop = session.current() else { return }
            let event = Event(
                id: session.key(session.newID()), type: Event.stopSkipped, user: session.me, monotonicMs: now,
                stopID: stop.stopID)
            let rejection = try await session.record(event, wire: ["stop_id": stop.stopID])
            session.message = rejection == nil ? "Stop skipped." : "This stop cannot be skipped."
        }
    }

    /// Takes the server's word after a sync: `serverRace` is a `Race` as the server sees it. While
    /// actions are still waiting in the outbox the server has not seen everything, so a snapshot of
    /// a race that is still running waits too.
    @discardableResult
    public func reconcile(_ serverRace: Data, rejected: [RejectedEvent] = []) async throws -> RaceDisplay {
        try await exclusive { session in
            if !rejected.isEmpty {
                session.message =
                    "The server did not accept everything you did offline. The race now shows what counts."
            }
            if let snapshot = try JSONSerialization.jsonObject(with: serverRace) as? [String: Any] {
                // A race the server has ended is over, whatever is still waiting here.
                let running = snapshot["status"] as? String == "in_progress"
                let pending = try await session.outbox.pendingCount(raceID: session.raceID)
                if !running || pending == 0 { try await session.adopt(snapshot) }
            }
            return try await session.publish()
        }
    }

    /// The display with the clock read again, for a screen that has been idle.
    public func refreshed() async throws -> RaceDisplay {
        try await exclusive { session in try await session.publish() }
    }

    private func adopt(_ snapshot: [String: Any]) async throws {
        guard let startedAt = Self.date(snapshot["started_at"]) else { return }
        var state = race.state
        for entry in (snapshot["stops"] as? [Any] ?? []).compactMap({ $0 as? [String: Any] }) {
            guard let id = entry["stop_id"] as? String, let i = state.stops.firstIndex(where: { $0.stopID == id })
            else { continue }
            if let name = entry["state"] as? String, let value = StopState(rawValue: name) {
                state.stops[i].state = value
            }
            state.stops[i].unlockMethod = entry["unlock_method"] as? String
            state.stops[i].unlockedMs = Self.date(entry["unlocked_at"]).map { Self.ms(from: startedAt, to: $0) }
            state.stops[i].completedMs = Self.date(entry["completed_at"]).map { Self.ms(from: startedAt, to: $0) }
            state.stops[i].attempts = Self.int(entry["attempts"]) ?? state.stops[i].attempts
            state.stops[i].hintsUsed = Self.int(entry["hints_used"]) ?? state.stops[i].hintsUsed
            state.stops[i].penaltySeconds = Self.int(entry["penalty_seconds"]) ?? state.stops[i].penaltySeconds
            if let ids = entry["checkin_satisfied_user_ids"] as? [Any] {
                state.stops[i].checkedIn = ids.compactMap { $0 as? String }
            }
        }
        if let penalties = snapshot["penalties"] as? [Any] {
            let objects: [[String: Any]] = penalties.compactMap { $0 as? [String: Any] }
            let fields: [[String: Any]] = objects.map { p in
                [
                    "reason": p["reason"] as? String ?? "",
                    "seconds": Self.int(p["seconds"]) ?? 0,
                    "stop_id": p["stop_id"] as? String ?? "",
                    "user": p["user_id"] as? String ?? "",
                    "source_event_id": p["source_event_id"] as? String ?? "",
                    "at_ms": 0,
                ]
            }
            state.penalties = try JSONDecoder().decode(
                [Penalty].self, from: JSONSerialization.data(withJSONObject: fields))
        }
        state.bonusSeconds = Self.int(snapshot["bonus_seconds"]) ?? state.bonusSeconds
        state.skips = state.stops.filter { $0.state == .skipped }.count
        switch snapshot["status"] as? String {
        case "finished":
            state.finishedMs =
                Self.int(snapshot["raw_elapsed_seconds"]).map { Int64($0) * 1000 } ?? state.finishedMs ?? clock()
        case "abandoned", "timed_out":
            closed = true
        default:
            // The server has every event and still runs the clock: it refused the finish, so finish again.
            state.finishedMs = nil
        }
        race = try Race(definition: race.definition, resuming: state)
        try await database.saveRaceState(try JSONEncoder().encode(race.state), raceID: raceID)
        if !over(clock()) && race.finishable && finishRetries < Self.maxFinishRetries {
            finishRetries += 1
            let event = Event(id: key(newID()), type: Event.raceFinished, user: me, monotonicMs: clock())
            _ = try await record(event, wire: [:])
        }
    }

    // MARK: Plumbing

    /// Runs `body` after everything submitted before it has finished, so actions never interleave.
    private func exclusive<T: Sendable>(
        _ body: @escaping @Sendable (isolated RaceSession) async throws -> T
    ) async throws -> T {
        let previous = tail
        let task = Task { () async throws -> T in
            await previous?.value
            return try await body(self)
        }
        tail = Task { _ = try? await task.value }
        return try await task.value
    }

    private func act(
        _ action: @escaping @Sendable (isolated RaceSession, Int64) async throws -> Void
    ) async throws -> RaceDisplay {
        try await exclusive { session in
            let now = session.clock()
            if session.over(now) {
                session.message = session.race.state.finished ? nil : "Time is up."
            } else {
                try await action(session, now)
            }
            return try await session.publish()
        }
    }

    private func over(_ now: Int64) -> Bool {
        closed || race.state.finished || (race.timeLimitMs > 0 && now > race.timeLimitMs)
    }

    /// Applies an event to the engine and, if it stands, makes it durable. Finishes the race when that was the last step.
    private func record(_ action: Event, applyLocally: Bool = true, wire: [String: Any]) async throws -> Rejection? {
        // The server applies events in (monotonic_ms, event_id) order, so no two events share a millisecond.
        var event = action
        event.monotonicMs = max(action.monotonicMs, lastEventMs + 1)
        var next = race
        if applyLocally, let rejection = next.apply(event) { return rejection }
        var payload = wire
        payload["event_id"] = event.id
        payload["type"] = event.type
        payload["occurred_at"] = Self.timestamp(wallClock())
        payload["monotonic_ms"] = event.monotonicMs
        guard let id = UUID(uuidString: event.id) else { return .invalidPayload }
        let data = try JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys])
        try await outbox.append(OutboxEvent(id: id, raceID: raceID, monotonicMs: event.monotonicMs, payload: data))
        try await database.saveRaceState(try JSONEncoder().encode(next.state), raceID: raceID)
        race = next
        lastEventMs = event.monotonicMs
        if event.type != Event.raceFinished && !race.state.finished && race.finishable {
            let finish = Event(id: key(newID()), type: Event.raceFinished, user: me, monotonicMs: event.monotonicMs)
            _ = try await record(finish, wire: ["final_stop_id": event.stopID])
        }
        return nil
    }

    private func key(_ id: UUID) -> String { id.uuidString.lowercased() }

    private func progress(_ stopID: String) -> StopProgress? { race.state.stops.first { $0.stopID == stopID } }

    private func definition(_ stopID: String) -> StopDefinition? { race.definition.stops.first { $0.id == stopID } }

    /// The stop in play: the one the racer picked while it is open, else an unlocked one, else the first visible.
    private func current() -> StopProgress? {
        let open = race.state.stops.filter { $0.state == .visible || $0.state == .unlocked }
        return open.first { $0.stopID == selected } ?? open.first { $0.state == .unlocked } ?? open.first
    }

    private func manualPolicy(_ stop: StopDefinition) -> ManualPolicy {
        if let own = stop.geofence.manualCheckin,
            own.enabled != nil || own.maxDistanceM != nil || own.requirePhoto != nil
        {
            return own
        }
        return race.definition.rules.verification.manualCheckin ?? ManualPolicy()
    }

    /// The closest recent position that the "I'm here" rule accepts for the stop, if any. Photo evidence is not supported yet.
    private func manualPosition(_ stopID: String, _ now: Int64) -> Position? {
        guard let stop = definition(stopID) else { return nil }
        let policy = manualPolicy(stop)
        if policy.enabled == false || policy.requirePhoto == true { return nil }
        let lookback = Int64(content.stop(stopID)?.manualLookbackSeconds ?? Self.defaultLookback) * 1000
        func distance(_ p: Position) -> Double { Geo.haversine(stop.location, Point(lat: p.lat, lng: p.lng)) }
        let closest = recent.filter { now - $0.ms <= lookback }.map(\.position).min { distance($0) < distance($1) }
        guard let closest, distance(closest) <= policy.maxDistanceM ?? Self.defaultManualDistance else { return nil }
        return closest
    }

    @discardableResult
    private func publish() async throws -> RaceDisplay {
        let state = race.state
        let scoring = race.definition.rules.scoring
        let canSkip = (scoring.allowSkip ?? true) && state.skips < (scoring.maxSkips ?? 1)
        let now = clock()
        var next = RaceDisplay(
            title: content.title,
            stops: state.stops.map {
                StopLine(
                    id: $0.stopID, title: content.stop($0.stopID)?.title ?? $0.stopID, state: $0.state,
                    penaltySeconds: $0.penaltySeconds, hidden: $0.state == .locked && !content.showsUpcoming)
            })
        next.current = over(now) ? nil : current().flatMap { currentStop($0, now) }
        next.pins = pins(current: next.current?.id)
        next.penaltySeconds = state.penaltySeconds
        next.bonusSeconds = state.bonusSeconds
        next.skipPenaltySeconds = canSkip ? scoring.skipPenaltySeconds ?? Self.defaultSkip : nil
        next.timeLimitSeconds = scoring.timeLimitSeconds
        if state.finished {
            next.finish = Finish(
                rawSeconds: state.rawSeconds, penaltySeconds: state.penaltySeconds, bonusSeconds: state.bonusSeconds,
                adjustedSeconds: state.adjustedSeconds)
        }
        next.closed = closed
        next.unsynced = try await outbox.pendingCount(raceID: raceID)
        next.message = message
        next.elapsedMs = state.finishedMs ?? now
        next.recordsMotion = content.recordMotion
        let done = state.stops.filter { $0.state == .completed }.map(\.stopID)
        // The newest completion with something to read replaces what was showing.
        if let before = completed,
            let id = done.last(where: { !before.contains($0) && !(content.stop($0)?.completion.isEmpty ?? true) }),
            let words = content.stop(id)
        {
            reward = Reward(stopID: id, title: words.title, cards: words.completion)
        }
        completed = Set(done)
        next.reward = reward
        display = next
        return next
    }

    private func pins(current: String?) -> [StopPin] {
        let defaultRadius = race.definition.rules.verification.geofenceRadiusM ?? Self.defaultRadius
        return race.state.stops.compactMap { progress in
            guard progress.state != .locked || content.showsUpcoming, let stop = definition(progress.stopID) else {
                return nil
            }
            return StopPin(
                id: progress.stopID,
                title: content.stop(progress.stopID)?.title ?? progress.stopID,
                lat: stop.location.lat,
                lng: stop.location.lng,
                state: progress.state,
                current: progress.stopID == current,
                radiusM: stop.geofence.shape == "polygon" ? 0 : stop.geofence.radiusM ?? defaultRadius)
        }
    }

    private func currentStop(_ progress: StopProgress, _ now: Int64) -> CurrentStop? {
        guard let stop = definition(progress.stopID) else { return nil }
        let words = content.stop(progress.stopID)
        let unlocked = progress.state == .unlocked
        let checkedIn = progress.checkedIn.contains(me)
        let rules = race.definition.rules
        let each = rules.team.challengeAnsweredBy == "each_member" && race.state.users.count > 1
        let used = each ? progress.userAttempts[me] ?? 0 : progress.attempts
        var challenge: ChallengeDisplay?
        if unlocked, let words {
            challenge = ChallengeDisplay(
                type: words.challengeType, prompt: words.prompt, answerFormat: words.answerFormat,
                choices: words.choices, clues: words.clues,
                attemptsLeft: stop.challenge.maxAttempts > 0 ? max(0, stop.challenge.maxAttempts - used) : nil,
                passed: progress.passed.contains(me))
        }
        let manualOffered = !unlocked && !checkedIn && manualPosition(progress.stopID, now) != nil
        return CurrentStop(
            id: progress.stopID,
            title: words?.title ?? progress.stopID,
            address: words?.address,
            clue: words?.approachClue,
            unlocked: unlocked,
            distanceM: last.map { Int(Geo.haversine(stop.location, Point(lat: $0.lat, lng: $0.lng)).rounded()) },
            waitingForTeam: !unlocked && checkedIn,
            manualCheckinPenaltySeconds: manualOffered ? rules.scoring.manualCheckinPenaltySeconds ?? 0 : nil,
            challenge: challenge,
            hints: stop.hints.enumerated().map { i, hint in
                HintDisplay(
                    index: i,
                    text: progress.hints.contains(i) ? words?.hints[safe: i]?.text : nil,
                    penaltySeconds: hint.penaltySeconds ?? rules.scoring.hintPenaltySeconds ?? Self.defaultHint,
                    available: hint.appliesTo == "navigation" || unlocked)
            },
            arrival: unlocked ? words?.arrival ?? [] : []
        )
    }

    private static let recentMs: Int64 = 10 * 60 * 1000
    private static let maxAnswer = 200
    private static let defaultWrongAnswer = 30
    private static let defaultHint = 120
    private static let defaultSkip = 600
    private static let defaultLookback = 120
    private static let defaultManualDistance = 300.0
    private static let defaultRadius = 60.0
    private static let maxFinishRetries = 3

    private static func int(_ value: Any?) -> Int? { (value as? NSNumber)?.intValue }

    private static func ms(from start: Date, to end: Date) -> Int64 {
        Int64((end.timeIntervalSince(start) * 1000).rounded())
    }

    /// RFC 3339 in UTC, to the second.
    static func timestamp(_ date: Date) -> String {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime]
        return formatter.string(from: date)
    }

    private static func date(_ value: Any?) -> Date? {
        guard let text = value as? String else { return nil }
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime]
        if let date = formatter.date(from: text) { return date }
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return formatter.date(from: text)
    }
}

extension Array {
    fileprivate subscript(safe index: Int) -> Element? { indices.contains(index) ? self[index] : nil }
}
