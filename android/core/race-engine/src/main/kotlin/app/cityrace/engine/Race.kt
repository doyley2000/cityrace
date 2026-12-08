package app.cityrace.engine

import kotlin.math.ceil
import kotlin.math.max

/**
 * The race state machine: stop states, route progress, team check-in rules, penalties and the
 * finish. A pure fold over events with no I/O.
 *
 * The rule book is the docstring of `scripts/reference_engine.py`. This class must agree with it,
 * and so with the server (`backend/internal/engine`) and the iOS `RaceEngine`, on every scenario
 * in `contracts/examples/scoring-scenarios.json`. The client applies events optimistically; the
 * server's verdict in `SyncResponse.race` wins (CLAUDE.md §4).
 */
class Race private constructor(private val def: MapDefinition, val state: RaceState) {
    private val index: Map<String, Int> = def.stops.withIndex().associate { (i, stop) -> stop.id to i }

    companion object {
        /** Starts a race over [def] for the given racers. */
        fun start(def: MapDefinition, users: List<String>): Race {
            val race = Race(def, RaceState(users = users.toList(), stops = def.stops.map { StopProgress(stopId = it.id) }))
            race.reveal()
            return race
        }

        /** Resumes a race from stored state. Throws `IllegalArgumentException` if the state is for another map. */
        fun resume(def: MapDefinition, state: RaceState): Race {
            require(state.stops.size == def.stops.size) { "race state has ${state.stops.size} stops, map has ${def.stops.size}" }
            return Race(def, state)
        }
    }

    // ---- route

    private fun done(id: String): Boolean = index[id]?.let { state.stops[it].state.done } ?: false

    private val required: Int
        get() = def.route.requiredStopCount.takeIf { it > 0 } ?: def.stops.count { !it.optional }

    private fun requiredDone(excluding: String): Int =
        def.stops.withIndex().count { (i, stop) -> !stop.optional && stop.id != excluding && state.stops[i].state.done }

    private fun reachable(i: Int): Boolean {
        val stop = def.stops[i]
        if (def.route.linear) return (0 until i).all { state.stops[it].state.done }
        if (!stop.revealAfter.all(::done)) return false
        val first = def.route.firstStopId
        val last = def.route.lastStopId
        if (first.isNotEmpty() && first != stop.id && !done(first)) return false
        return last != stop.id || requiredDone(last) >= required - 1
    }

    private fun reveal() {
        state.stops.forEachIndexed { i, st ->
            if (st.state == StopState.LOCKED && reachable(i)) st.state = StopState.VISIBLE
        }
    }

    /** Whether a `race_finished` event would be accepted now. */
    val finishable: Boolean
        get() {
            if (def.route.linear) return state.stops.all { it.state.done }
            val last = def.route.lastStopId
            return requiredDone("") >= required && (last.isEmpty() || done(last))
        }

    /** The last monotonic offset at which an event still counts. */
    val timeLimitMs: Long get() = def.rules.scoring.timeLimitSeconds * 1000L

    // ---- helpers

    private fun penalty(reason: String, seconds: Int, ev: Event, st: StopProgress) {
        if (seconds <= 0) return
        state.penalties += Penalty(reason, seconds, st.stopId, ev.user, ev.id, ev.monotonicMs)
        st.penaltySeconds += seconds
    }

    private fun active(ev: Event): List<String> = if (ev.active == null) state.users else state.users.filter { it in ev.active }

    /**
     * Unlocks a visible stop when the check-in rule holds. [method] is the check-in method of the
     * event that triggered the check ("" for a refresh).
     */
    private fun teamRule(st: StopProgress, ev: Event, method: String) {
        if (st.state != StopState.VISIBLE) return
        val active = active(ev)
        val checked = active.count { it in st.checkedIn }
        val counted = active.count { it in st.checkedIn || it in ev.nearby }
        val team = def.rules.team
        val ok =
            when (team.checkinRule) {
                "any_member" -> counted >= 1
                "quorum" -> counted >= max(1, ceil((team.quorumFraction ?: 0.5) * active.size - 1e-9).toInt())
                else -> active.isNotEmpty() && counted == active.size
            }
        if (!ok) return
        st.state = StopState.UNLOCKED
        st.unlockedMs = ev.monotonicMs
        val everyone = state.users.all { it in st.checkedIn }
        st.unlockMethod =
            when {
                counted > checked -> "proximity"
                !everyone || method.isEmpty() -> "team_rule"
                else -> method
            }
    }

    private fun complete(i: Int, ms: Long) {
        val st = state.stops[i]
        st.state = StopState.COMPLETED
        st.completedMs = ms
        val stop = def.stops[i]
        if (stop.optional) state.bonusSeconds += stop.bonusSeconds
        reveal()
    }

    private val eachMember: Boolean
        get() = def.rules.team.challengeAnsweredBy == "each_member" && state.users.size > 1

    private fun everyonePassed(st: StopProgress, ev: Event): Boolean = st.passed.isNotEmpty() && active(ev).all { it in st.passed }

    // ---- apply

    /** Folds one event into the race. Returns null when accepted; a rejected event leaves the state untouched. */
    fun apply(ev: Event): Rejection? {
        if (state.finished || ev.monotonicMs > timeLimitMs) return Rejection.AFTER_FINISH
        when (ev.type) {
            Event.MOVEMENT_WARNING_ACK -> return null

            Event.REFRESH -> {
                refresh(ev)
                return null
            }

            Event.RACE_FINISHED -> {
                if (!finishable) return Rejection.OUT_OF_ORDER
                state.finishedMs = ev.monotonicMs
                return null
            }
        }
        val i = index[ev.stopId] ?: return Rejection.UNKNOWN_STOP
        val st = state.stops[i]
        when {
            st.state.done && ev.type == Event.STOP_UNLOCKED -> return null
            st.state.done -> return Rejection.OUT_OF_ORDER
            st.state == StopState.LOCKED && def.route.linear -> return Rejection.OUT_OF_ORDER
            st.state == StopState.LOCKED -> return Rejection.STOP_LOCKED
        }
        return when (ev.type) {
            Event.STOP_UNLOCKED -> stopUnlocked(ev, i)
            Event.CHALLENGE_ATTEMPT -> challengeAttempt(ev, i)
            Event.HINT_USED -> hintUsed(ev, i)
            Event.STOP_SKIPPED -> stopSkipped(ev, i)
            else -> Rejection.INVALID_PAYLOAD
        }
    }

    /** Whether [fix] is inside the geofence of stop [stopId], with the map's accuracy slack. False for an unknown stop. */
    fun insideGeofence(stopId: String, fix: Fix): Boolean {
        val stop = def.stops[index[stopId] ?: return false]
        val v = def.rules.verification
        val factor = v.accuracySlackFactor ?: 0.5
        val slack = v.maxAccuracySlackM ?: 40.0
        if (stop.geofence.shape == "polygon") return Geo.polygon(stop.geofence.polygon, fix.point, fix.accuracyM, factor, slack).inside
        val radius = stop.geofence.radiusM ?: v.geofenceRadiusM ?: 60.0
        return Geo.circle(stop.location, radius, fix.point, fix.accuracyM, factor, slack).inside
    }

    private fun stopUnlocked(ev: Event, i: Int): Rejection? {
        val st = state.stops[i]
        val stop = def.stops[i]
        when (ev.method) {
            Event.METHOD_GEOFENCE -> {
                val fix = ev.fix ?: return Rejection.INVALID_PAYLOAD
                if (!insideGeofence(stop.id, fix)) return Rejection.OUTSIDE_GEOFENCE
            }

            Event.METHOD_MANUAL -> {
                val policy = stop.geofence.manualCheckin?.takeIf { it.isSet } ?: def.rules.verification.manualCheckin ?: ManualPolicy()
                val fix = ev.fix
                val allowed =
                    (policy.enabled ?: true) &&
                        fix != null &&
                        !((policy.requirePhoto ?: false) && ev.evidenceMediaId.isEmpty()) &&
                        Geo.haversine(stop.location, fix.point) <= (policy.maxDistanceM ?: 300.0)
                if (!allowed) return Rejection.MANUAL_NOT_ALLOWED
                if (!st.manual) {
                    st.manual = true
                    penalty("manual_checkin", def.rules.scoring.manualCheckinPenaltySeconds ?: 0, ev, st)
                }
            }

            else -> return Rejection.INVALID_PAYLOAD
        }
        if (ev.user !in st.checkedIn) st.checkedIn += ev.user
        teamRule(st, ev, ev.method)
        return null
    }

    private fun challengeAttempt(ev: Event, i: Int): Rejection? {
        val st = state.stops[i]
        val challenge = def.stops[i].challenge
        if (st.state != StopState.UNLOCKED) return Rejection.STOP_LOCKED
        if (challenge.type == Challenge.PHOTO && ev.mediaId.isEmpty()) return Rejection.INVALID_PAYLOAD
        val each = eachMember
        if (each && ev.user in st.passed) return null
        val used = if (each) st.userAttempts[ev.user] ?: 0 else st.attempts
        if (challenge.maxAttempts > 0 && used >= challenge.maxAttempts) return Rejection.ATTEMPTS_EXHAUSTED
        if (each) st.userAttempts[ev.user] = used + 1
        st.attempts++
        if (!ev.correct) {
            penalty("wrong_answer", def.rules.scoring.wrongAnswerPenaltySeconds ?: 30, ev, st)
            return null
        }
        if (each) {
            st.passed += ev.user
            if (!everyonePassed(st, ev)) return null
        }
        complete(i, ev.monotonicMs)
        return null
    }

    private fun hintUsed(ev: Event, i: Int): Rejection? {
        val st = state.stops[i]
        val hint = def.stops[i].hints.getOrNull(ev.hintIndex) ?: return Rejection.INVALID_PAYLOAD
        if (hint.appliesTo != "navigation" && st.state != StopState.UNLOCKED) return Rejection.STOP_LOCKED
        if (ev.hintIndex !in st.hints) {
            st.hints += ev.hintIndex
            st.hintsUsed++
            penalty("hint", hint.penaltySeconds ?: def.rules.scoring.hintPenaltySeconds ?: 120, ev, st)
        }
        return null
    }

    private fun stopSkipped(ev: Event, i: Int): Rejection? {
        val scoring = def.rules.scoring
        if (!(scoring.allowSkip ?: true) || state.skips >= (scoring.maxSkips ?: 1)) return Rejection.INVALID_PAYLOAD
        val st = state.stops[i]
        state.skips++
        st.state = StopState.SKIPPED
        penalty("skip", scoring.skipPenaltySeconds ?: 600, ev, st)
        reveal()
        return null
    }

    private fun refresh(ev: Event) {
        val tick = ev.copy(nearby = emptyList())
        state.stops.forEachIndexed { i, st ->
            when {
                st.state == StopState.VISIBLE && st.checkedIn.isNotEmpty() -> teamRule(st, tick, "")
                st.state == StopState.UNLOCKED && everyonePassed(st, ev) -> complete(i, ev.monotonicMs)
            }
        }
    }
}
