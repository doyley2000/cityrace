import Foundation

/// The race state machine: stop states, route progress, team check-in rules, penalties and the
/// finish. A pure fold over events with no I/O.
///
/// The rule book is the docstring of `scripts/reference_engine.py`. This type must agree with it,
/// and so with the server (`backend/internal/engine`) and Android's `:core:race-engine`, on every
/// scenario in `contracts/examples/scoring-scenarios.json`. The client applies events
/// optimistically; the server's verdict in `SyncResponse.race` wins (CLAUDE.md §4).
public struct Race: Sendable {
    public enum ResumeError: Error, Equatable {
        /// The stored state is for another map.
        case stopCountMismatch(state: Int, map: Int)
    }

    public let definition: MapDefinition
    public private(set) var state: RaceState
    private let index: [String: Int]

    /// Starts a race over `definition` for the given racers.
    public init(definition: MapDefinition, users: [String]) {
        self.definition = definition
        self.index = Self.index(of: definition)
        self.state = RaceState(users: users, stops: definition.stops.map { StopProgress(stopID: $0.id) })
        reveal()
    }

    /// Resumes a race from stored state.
    public init(definition: MapDefinition, resuming state: RaceState) throws {
        guard state.stops.count == definition.stops.count else {
            throw ResumeError.stopCountMismatch(state: state.stops.count, map: definition.stops.count)
        }
        self.definition = definition
        self.index = Self.index(of: definition)
        self.state = state
    }

    private static func index(of definition: MapDefinition) -> [String: Int] {
        var index: [String: Int] = [:]
        for (i, stop) in definition.stops.enumerated() { index[stop.id] = i }
        return index
    }

    // MARK: - Route

    private func done(_ id: String) -> Bool { index[id].map { state.stops[$0].state.done } ?? false }

    private var required: Int {
        let n = definition.route.requiredStopCount
        return n > 0 ? n : definition.stops.filter { !$0.optional }.count
    }

    private func requiredDone(excluding: String) -> Int {
        definition.stops.enumerated().filter { i, stop in
            !stop.optional && stop.id != excluding && state.stops[i].state.done
        }.count
    }

    private func reachable(_ i: Int) -> Bool {
        let stop = definition.stops[i]
        let route = definition.route
        if route.linear { return state.stops[..<i].allSatisfy { $0.state.done } }
        if !stop.revealAfter.allSatisfy(done) { return false }
        if !route.firstStopID.isEmpty && route.firstStopID != stop.id && !done(route.firstStopID) { return false }
        return route.lastStopID != stop.id || requiredDone(excluding: route.lastStopID) >= required - 1
    }

    private mutating func reveal() {
        for i in state.stops.indices where state.stops[i].state == .locked && reachable(i) {
            state.stops[i].state = .visible
        }
    }

    /// Whether a `race_finished` event would be accepted now.
    public var finishable: Bool {
        if definition.route.linear { return state.stops.allSatisfy { $0.state.done } }
        let last = definition.route.lastStopID
        return requiredDone(excluding: "") >= required && (last.isEmpty || done(last))
    }

    /// The last monotonic offset at which an event still counts.
    public var timeLimitMs: Int64 { Int64(definition.rules.scoring.timeLimitSeconds) * 1000 }

    // MARK: - Helpers

    private mutating func penalty(_ reason: String, _ seconds: Int, _ event: Event, stop i: Int) {
        if seconds <= 0 { return }
        state.penalties.append(
            Penalty(
                reason: reason, seconds: seconds, stopID: state.stops[i].stopID, user: event.user,
                sourceEventID: event.id, atMs: event.monotonicMs))
        state.stops[i].penaltySeconds += seconds
    }

    private func active(_ event: Event) -> [String] {
        guard let active = event.active else { return state.users }
        return state.users.filter(active.contains)
    }

    /// Unlocks a visible stop when the check-in rule holds. `method` is the check-in method of the
    /// event that triggered the check ("" for a refresh).
    private mutating func teamRule(stop i: Int, _ event: Event, method: String) {
        let stop = state.stops[i]
        if stop.state != .visible { return }
        let active = active(event)
        let checked = active.filter(stop.checkedIn.contains).count
        let counted = active.filter { stop.checkedIn.contains($0) || event.nearby.contains($0) }.count
        let team = definition.rules.team
        let ok: Bool
        switch team.checkinRule {
        case "any_member":
            ok = counted >= 1
        case "quorum":
            let need = Int(((team.quorumFraction ?? 0.5) * Double(active.count) - 1e-9).rounded(.up))
            ok = counted >= max(1, need)
        default:
            ok = !active.isEmpty && counted == active.count
        }
        if !ok { return }
        state.stops[i].state = .unlocked
        state.stops[i].unlockedMs = event.monotonicMs
        let everyone = state.users.allSatisfy(stop.checkedIn.contains)
        if counted > checked {
            state.stops[i].unlockMethod = "proximity"
        } else if !everyone || method.isEmpty {
            state.stops[i].unlockMethod = "team_rule"
        } else {
            state.stops[i].unlockMethod = method
        }
    }

    private mutating func complete(stop i: Int, at ms: Int64) {
        state.stops[i].state = .completed
        state.stops[i].completedMs = ms
        if definition.stops[i].optional { state.bonusSeconds += definition.stops[i].bonusSeconds }
        reveal()
    }

    private var eachMember: Bool {
        definition.rules.team.challengeAnsweredBy == "each_member" && state.users.count > 1
    }

    private func everyonePassed(stop i: Int, _ event: Event) -> Bool {
        let passed = state.stops[i].passed
        return !passed.isEmpty && active(event).allSatisfy(passed.contains)
    }

    // MARK: - Apply

    /// Folds one event into the race. Returns nil when accepted; a rejected event leaves the state untouched.
    public mutating func apply(_ event: Event) -> Rejection? {
        if state.finished || event.monotonicMs > timeLimitMs { return .afterFinish }
        switch event.type {
        case Event.movementWarningAck:
            return nil
        case Event.refresh:
            refresh(event)
            return nil
        case Event.raceFinished:
            if !finishable { return .outOfOrder }
            state.finishedMs = event.monotonicMs
            return nil
        default:
            break
        }
        guard let i = index[event.stopID] else { return .unknownStop }
        let stopState = state.stops[i].state
        if stopState.done { return event.type == Event.stopUnlocked ? nil : .outOfOrder }
        if stopState == .locked { return definition.route.linear ? .outOfOrder : .stopLocked }
        switch event.type {
        case Event.stopUnlocked: return stopUnlocked(event, i)
        case Event.challengeAttempt: return challengeAttempt(event, i)
        case Event.hintUsed: return hintUsed(event, i)
        case Event.stopSkipped: return stopSkipped(event, i)
        default: return .invalidPayload
        }
    }

    /// Whether `fix` is inside the geofence of a stop, with the map's accuracy slack. False for an unknown stop.
    public func insideGeofence(stopID: String, fix: Fix) -> Bool {
        guard let i = index[stopID] else { return false }
        let stop = definition.stops[i]
        let v = definition.rules.verification
        let factor = v.accuracySlackFactor ?? 0.5
        let slack = v.maxAccuracySlackM ?? 40
        if stop.geofence.shape == "polygon" {
            return Geo.polygon(
                ring: stop.geofence.polygon, fix: fix.point, accuracyM: fix.accuracyM, factor: factor, maxSlackM: slack
            ).inside
        }
        let radius = stop.geofence.radiusM ?? v.geofenceRadiusM ?? 60
        return Geo.circle(
            centre: stop.location, radiusM: radius, fix: fix.point, accuracyM: fix.accuracyM, factor: factor,
            maxSlackM: slack
        ).inside
    }

    private mutating func stopUnlocked(_ event: Event, _ i: Int) -> Rejection? {
        let stop = definition.stops[i]
        switch event.method {
        case Event.methodGeofence:
            guard let fix = event.fix else { return .invalidPayload }
            if !insideGeofence(stopID: stop.id, fix: fix) { return .outsideGeofence }
        case Event.methodManual:
            var policy = definition.rules.verification.manualCheckin ?? ManualPolicy()
            if let own = stop.geofence.manualCheckin, own.isSet { policy = own }
            guard policy.enabled ?? true, let fix = event.fix,
                !((policy.requirePhoto ?? false) && event.evidenceMediaID.isEmpty),
                Geo.haversine(stop.location, fix.point) <= policy.maxDistanceM ?? 300
            else { return .manualNotAllowed }
            if !state.stops[i].manual {
                state.stops[i].manual = true
                penalty("manual_checkin", definition.rules.scoring.manualCheckinPenaltySeconds ?? 0, event, stop: i)
            }
        default:
            return .invalidPayload
        }
        if !state.stops[i].checkedIn.contains(event.user) { state.stops[i].checkedIn.append(event.user) }
        teamRule(stop: i, event, method: event.method)
        return nil
    }

    private mutating func challengeAttempt(_ event: Event, _ i: Int) -> Rejection? {
        let challenge = definition.stops[i].challenge
        if state.stops[i].state != .unlocked { return .stopLocked }
        if challenge.type == Challenge.photo && event.mediaID.isEmpty { return .invalidPayload }
        let each = eachMember
        if each && state.stops[i].passed.contains(event.user) { return nil }
        let used = each ? state.stops[i].userAttempts[event.user] ?? 0 : state.stops[i].attempts
        if challenge.maxAttempts > 0 && used >= challenge.maxAttempts { return .attemptsExhausted }
        if each { state.stops[i].userAttempts[event.user] = used + 1 }
        state.stops[i].attempts += 1
        if !event.correct {
            penalty("wrong_answer", definition.rules.scoring.wrongAnswerPenaltySeconds ?? 30, event, stop: i)
            return nil
        }
        if each {
            state.stops[i].passed.append(event.user)
            if !everyonePassed(stop: i, event) { return nil }
        }
        complete(stop: i, at: event.monotonicMs)
        return nil
    }

    private mutating func hintUsed(_ event: Event, _ i: Int) -> Rejection? {
        let hints = definition.stops[i].hints
        guard hints.indices.contains(event.hintIndex) else { return .invalidPayload }
        let hint = hints[event.hintIndex]
        if hint.appliesTo != "navigation" && state.stops[i].state != .unlocked { return .stopLocked }
        if !state.stops[i].hints.contains(event.hintIndex) {
            state.stops[i].hints.append(event.hintIndex)
            state.stops[i].hintsUsed += 1
            let seconds = hint.penaltySeconds ?? definition.rules.scoring.hintPenaltySeconds ?? 120
            penalty("hint", seconds, event, stop: i)
        }
        return nil
    }

    private mutating func stopSkipped(_ event: Event, _ i: Int) -> Rejection? {
        let scoring = definition.rules.scoring
        if !(scoring.allowSkip ?? true) || state.skips >= scoring.maxSkips ?? 1 { return .invalidPayload }
        state.skips += 1
        state.stops[i].state = .skipped
        penalty("skip", scoring.skipPenaltySeconds ?? 600, event, stop: i)
        reveal()
        return nil
    }

    private mutating func refresh(_ event: Event) {
        var tick = event
        tick.nearby = []
        for i in state.stops.indices {
            let stop = state.stops[i]
            if stop.state == .visible && !stop.checkedIn.isEmpty {
                teamRule(stop: i, tick, method: "")
            } else if stop.state == .unlocked && everyonePassed(stop: i, event) {
                complete(stop: i, at: event.monotonicMs)
            }
        }
    }
}
