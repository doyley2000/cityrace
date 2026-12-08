package app.cityrace.android.race

import app.cityrace.engine.Challenge
import app.cityrace.engine.Event
import app.cityrace.engine.Fix
import app.cityrace.engine.Geo
import app.cityrace.engine.Grade
import app.cityrace.engine.Grading
import app.cityrace.engine.ManualPolicy
import app.cityrace.engine.MapDefinition
import app.cityrace.engine.Penalty
import app.cityrace.engine.Point
import app.cityrace.engine.Race
import app.cityrace.engine.RaceState
import app.cityrace.engine.Rejection
import app.cityrace.engine.StopProgress
import app.cityrace.engine.StopState
import app.cityrace.offline.Breadcrumb
import app.cityrace.offline.BreadcrumbStore
import app.cityrace.offline.MotionSegment
import app.cityrace.offline.MotionStore
import app.cityrace.offline.NoMotion
import app.cityrace.offline.Outbox
import app.cityrace.offline.OutboxEvent
import app.cityrace.offline.RaceStateStore
import app.cityrace.offline.RejectedEvent
import java.security.SecureRandom
import java.time.Instant
import java.time.temporal.ChronoUnit
import java.util.UUID
import kotlin.math.roundToInt
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject

/** Milliseconds since the race started, on a clock that never jumps (ADR-0003). */
fun interface RaceClock {
    fun nowMs(): Long
}

/**
 * The race clock: the time since the server-stamped start is estimated once from the wall clock,
 * and from then on only the device's monotonic clock moves it.
 */
class AnchoredClock(startedAtMs: Long, wallNowMs: Long, private val monotonicMs: () -> Long) : RaceClock {
    private val offset = maxOf(0, wallNowMs - startedAtMs) - monotonicMs()

    override fun nowMs(): Long = offset + monotonicMs()
}

/** Where a race keeps what must survive the app being killed. */
data class RaceStores(val outbox: Outbox, val states: RaceStateStore, val breadcrumbs: BreadcrumbStore, val motion: MotionStore = NoMotion)

/**
 * One race in play on this device, offline-first (CLAUDE.md §4): every action is applied to the
 * local engine, written to the outbox and saved before the screen changes. Nothing here waits
 * for the network. The server grades everything again on sync and [reconcile] takes its word.
 */
class RaceSession private constructor(
    val raceId: String,
    private val me: String,
    private val def: MapDefinition,
    private val content: RaceContent,
    private val race: Race,
    private val stores: RaceStores,
    private val clock: RaceClock,
    private val wallClock: () -> Instant,
    private val newId: () -> String
) {
    private val lock = Mutex()
    private val mutable = MutableStateFlow(RaceView(title = content.title, stops = emptyList()))
    val state: StateFlow<RaceView> = mutable

    private var selected: String? = null
    private var message: String? = null
    private var closed = false
    private var last: Position? = null
    private val recent = ArrayDeque<Pair<Position, Long>>()
    private val insideSince = mutableMapOf<String, Long>()
    private var lastCrumb: Pair<Point, Long>? = null
    private var lastEventMs = -1L
    private var finishRetries = 0
    private val motion = MotionTracker()

    // Stops seen completed so far; null until the first look, so a race picked up again shows no old reward.
    private var completed: Set<String>? = null
    private var reward: Reward? = null

    /** Milliseconds since the start, for the clock on screen. */
    fun elapsedMs(): Long = race.state.finishedMs ?: clock.nowMs()

    // ---- positions

    /** A new position: leaves a breadcrumb and unlocks a stop the racer has stayed at long enough. */
    suspend fun onPosition(position: Position) = lock.withLock {
        val now = clock.nowMs()
        last = position
        recent.addLast(position to now)
        while (recent.isNotEmpty() && now - recent.first().second > RECENT_MS) recent.removeFirst()
        if (over(now)) {
            keep(motion.close(raceEnd(now)))
            return@withLock
        }
        keep(motion.tick(now))
        breadcrumb(position, now)
        val fix = Fix(position.lat, position.lng, position.accuracyM)
        for (st in race.state.stops.filter { it.state == StopState.VISIBLE && me !in it.checkedIn }) {
            if (!race.insideGeofence(st.stopId, fix)) {
                insideSince.remove(st.stopId)
                continue
            }
            val since = insideSince.getOrPut(st.stopId) { now }
            if (now - since >= (content.stop(st.stopId)?.dwellSeconds ?: 0) * 1000L) unlock(st.stopId, Event.METHOD_GEOFENCE, position, now)
        }
        publish()
    }

    /**
     * What the phone's activity recognition says the racer is doing: one of the contract's
     * `Activity` values, with `low`, `medium` or `high` confidence. Kept as motion segments for the
     * server, which judges the map's movement rules; nothing is judged on the phone.
     */
    suspend fun onActivity(activity: String, confidence: String) = lock.withLock {
        if (!content.recordMotion) return@withLock
        val now = clock.nowMs()
        keep(if (over(now)) motion.close(raceEnd(now)) else motion.onActivity(activity, confidence, now))
    }

    /** No motion is recorded past the end of the race. */
    private fun raceEnd(now: Long): Long {
        val finished = race.state.finishedMs ?: now
        return if (race.timeLimitMs > 0) minOf(now, finished, race.timeLimitMs) else minOf(now, finished)
    }

    private suspend fun keep(segments: List<MotionSegment>) {
        for (segment in segments) stores.motion.append(raceId, segment)
    }

    private suspend fun breadcrumb(position: Position, now: Long) {
        val point = Point(position.lat, position.lng)
        val previous = lastCrumb
        if (previous != null) {
            if (now - previous.second < content.breadcrumbIntervalSeconds * 1000L) return
            if (Geo.haversine(previous.first, point) < content.breadcrumbMinDistanceM) return
        }
        lastCrumb = point to now
        stores.breadcrumbs.append(
            raceId,
            Breadcrumb(
                now,
                position.lat,
                position.lng,
                position.accuracyM,
                position.speedMps?.takeIf {
                    it >=
                        0
                }
            )
        )
    }

    private suspend fun unlock(stopId: String, method: String, position: Position, now: Long): Rejection? {
        val stop = def.stops.first { it.id == stopId }
        val event = Event(newId(), Event.STOP_UNLOCKED, me, now, stopId, method, Fix(position.lat, position.lng, position.accuracyM))
        val rejection =
            record(event) {
                put("stop_id", stopId)
                put("method", method)
                put("distance_m", Geo.haversine(stop.location, Point(position.lat, position.lng)).roundToInt())
                putJsonObject("location") {
                    put("lat", position.lat)
                    put("lng", position.lng)
                    put("accuracy_m", position.accuracyM)
                    put("captured_at", position.capturedAt.truncatedTo(ChronoUnit.SECONDS).toString())
                }
            }
        if (rejection == null) {
            insideSince.remove(stopId)
            selected = stopId
            reward = null // the next stop's story takes the place of the last one's
            message =
                if (progress(stopId)?.state ==
                    StopState.UNLOCKED
                ) {
                    "You are here. The challenge is open."
                } else {
                    "Checked in. Waiting for your team."
                }
        }
        return rejection
    }

    // ---- actions

    /** The racer has read what the completed stop gave them. */
    suspend fun dismissReward() = lock.withLock {
        reward = null
        publish()
    }

    /** Looks at another open stop (non-linear routes). */
    suspend fun select(stopId: String) = lock.withLock {
        selected = stopId
        message = null
        publish()
    }

    /** "I'm here": checks in from the closest recent position, when the map allows it from there. */
    suspend fun checkInManually() = act { now ->
        val stop = current() ?: return@act
        val from = manualPosition(stop.stopId, now)
        if (from == null) {
            message = "You are too far from this stop to check in by hand."
        } else if (unlock(stop.stopId, Event.METHOD_MANUAL, from, now) != null) {
            message = "You cannot check in by hand here."
        }
    }

    /** Answers the open challenge: free text or a number in [text], a choice in [choiceId], a photo in [mediaId]. */
    suspend fun answer(text: String = "", choiceId: String = "", mediaId: String = "") = act { now ->
        val st = current()?.takeIf { it.state == StopState.UNLOCKED } ?: return@act
        val challenge = def.stops.first { it.id == st.stopId }.challenge
        if (challenge.type == Challenge.PHOTO && mediaId.isEmpty()) return@act
        val grade = Grading.grade(challenge, text.trim(), choiceId)
        val event = Event(newId(), Event.CHALLENGE_ATTEMPT, me, now, st.stopId, correct = grade == Grade.CORRECT, mediaId = mediaId)
        val attempt = st.attempts + 1
        // An answer the device cannot grade is sent as it is; the stop moves when the server has graded it.
        val rejection =
            record(event, applyLocally = grade != Grade.PENDING) {
                put("stop_id", st.stopId)
                put("attempt", attempt)
                if (text.isNotBlank()) put("answer_text", text.trim().take(MAX_ANSWER))
                if (choiceId.isNotEmpty()) put("choice_id", choiceId)
                if (mediaId.isNotEmpty()) put("media_id", mediaId)
                put(
                    "client_verdict",
                    if (grade == Grade.CORRECT) {
                        "correct"
                    } else if (grade == Grade.WRONG) {
                        "incorrect"
                    } else {
                        "pending"
                    }
                )
            }
        val cost = def.rules.scoring.wrongAnswerPenaltySeconds ?: DEFAULT_WRONG_ANSWER
        message =
            when {
                rejection == Rejection.ATTEMPTS_EXHAUSTED -> "No attempts left on this stop."
                rejection != null -> "That is not possible right now."
                grade == Grade.PENDING -> "Your answer will be checked as soon as you are online."
                grade == Grade.WRONG && cost > 0 -> "Not quite. $cost seconds added."
                grade == Grade.WRONG -> "Not quite. Try again."
                race.state.finished -> "Correct. You have finished!"
                st.state != StopState.COMPLETED -> "Correct. Waiting for your teammates to answer."
                else -> "Correct!"
            }
    }

    /** Buys a hint. Buying it again costs nothing. */
    suspend fun useHint(index: Int) = act { now ->
        val st = current() ?: return@act
        message = null
        if (index in st.hints) return@act // already bought: nothing to record
        val rejection =
            record(Event(newId(), Event.HINT_USED, me, now, st.stopId, hintIndex = index)) {
                put("stop_id", st.stopId)
                put("hint_index", index)
            }
        if (rejection != null) message = "That hint is for the challenge. Reach the stop first."
    }

    /** Gives up on the stop in play, at the map's price. */
    suspend fun skip() = act { now ->
        val st = current() ?: return@act
        val rejection = record(Event(newId(), Event.STOP_SKIPPED, me, now, st.stopId)) { put("stop_id", st.stopId) }
        message = if (rejection == null) "Stop skipped." else "This stop cannot be skipped."
    }

    /**
     * Takes the server's word after a sync: [serverRace] is a `Race` as the server sees it. While
     * actions are still waiting in the outbox the server has not seen everything, so a snapshot of
     * a race that is still running waits too.
     */
    suspend fun reconcile(serverRace: String, rejected: List<RejectedEvent> = emptyList()) = lock.withLock {
        if (rejected.isNotEmpty()) message = "The server did not accept everything you did offline. The race now shows what counts."
        val snapshot = Json.parseToJsonElement(serverRace) as JsonObject
        // A race the server has ended is over, whatever is still waiting here.
        if (snapshot.string("status") != "in_progress" || stores.outbox.pendingCount(raceId) == 0) adopt(snapshot)
        publish()
    }

    private suspend fun adopt(snapshot: JsonObject) {
        val state = race.state
        val startedAt = snapshot.instant("started_at") ?: return
        for (entry in (snapshot["stops"] as? JsonArray).orEmpty().filterIsInstance<JsonObject>()) {
            val st = progress(entry.string("stop_id") ?: continue) ?: continue
            st.state = StopState.entries.firstOrNull { it.name.equals(entry.string("state"), ignoreCase = true) } ?: st.state
            st.unlockMethod = entry.string("unlock_method")
            st.unlockedMs = entry.instant("unlocked_at")?.let { ChronoUnit.MILLIS.between(startedAt, it) }
            st.completedMs = entry.instant("completed_at")?.let { ChronoUnit.MILLIS.between(startedAt, it) }
            st.attempts = entry.int("attempts") ?: st.attempts
            st.hintsUsed = entry.int("hints_used") ?: st.hintsUsed
            st.penaltySeconds = entry.int("penalty_seconds") ?: st.penaltySeconds
            (entry["checkin_satisfied_user_ids"] as? JsonArray)?.let { ids ->
                st.checkedIn.clear()
                st.checkedIn += ids.filterIsInstance<JsonPrimitive>().map { it.content }
            }
        }
        (snapshot["penalties"] as? JsonArray)?.let { list ->
            state.penalties.clear()
            for (p in list.filterIsInstance<JsonObject>()) {
                state.penalties +=
                    Penalty(
                        reason = p.string("reason") ?: "",
                        seconds = p.int("seconds") ?: 0,
                        stopId = p.string("stop_id") ?: "",
                        user = p.string("user_id") ?: "",
                        sourceEventId = p.string("source_event_id") ?: ""
                    )
            }
        }
        state.bonusSeconds = snapshot.int("bonus_seconds") ?: state.bonusSeconds
        state.skips = state.stops.count { it.state == StopState.SKIPPED }
        when (snapshot.string("status")) {
            "finished" -> state.finishedMs = snapshot.int("raw_elapsed_seconds")?.let { it * 1000L } ?: state.finishedMs ?: clock.nowMs()
            "abandoned", "timed_out" -> closed = true
            // The server has every event and still runs the clock: it refused the finish, so finish again.
            else -> state.finishedMs = null
        }
        stores.states.save(raceId, state.toJson())
        if (!over(clock.nowMs()) && race.finishable && finishRetries < MAX_FINISH_RETRIES) {
            finishRetries++
            record(Event(newId(), Event.RACE_FINISHED, me, clock.nowMs())) {}
        }
    }

    // ---- plumbing

    private suspend fun act(action: suspend (now: Long) -> Unit) = lock.withLock {
        val now = clock.nowMs()
        if (over(now)) {
            message = if (race.state.finished) null else "Time is up."
        } else {
            action(now)
        }
        publish()
    }

    private fun over(now: Long): Boolean = closed || race.state.finished || (race.timeLimitMs > 0 && now > race.timeLimitMs)

    /** Applies an event to the engine and, if it stands, makes it durable. Finishes the race when that was the last step. */
    private suspend fun record(action: Event, applyLocally: Boolean = true, wire: JsonObjectBuilder.() -> Unit): Rejection? {
        // The server applies events in (monotonic_ms, event_id) order, so no two events share a millisecond.
        val event = action.copy(monotonicMs = maxOf(action.monotonicMs, lastEventMs + 1))
        if (applyLocally) race.apply(event)?.let { return it }
        lastEventMs = event.monotonicMs
        val payload =
            buildJsonObject {
                put("event_id", event.id)
                put("type", event.type)
                put("occurred_at", wallClock().truncatedTo(ChronoUnit.SECONDS).toString())
                put("monotonic_ms", event.monotonicMs)
                wire()
            }
        stores.outbox.append(OutboxEvent(event.id, raceId, event.monotonicMs, payload.toString()))
        stores.states.save(raceId, race.state.toJson())
        if (event.type != Event.RACE_FINISHED && !race.state.finished && race.finishable) {
            record(Event(newId(), Event.RACE_FINISHED, me, event.monotonicMs)) { put("final_stop_id", event.stopId) }
        }
        return null
    }

    private fun progress(stopId: String): StopProgress? = race.state.stops.firstOrNull { it.stopId == stopId }

    /** The stop in play: the one the racer picked while it is open, else an unlocked one, else the first visible. */
    private fun current(): StopProgress? {
        val open = race.state.stops.filter { it.state == StopState.VISIBLE || it.state == StopState.UNLOCKED }
        return open.firstOrNull { it.stopId == selected } ?: open.firstOrNull { it.state == StopState.UNLOCKED } ?: open.firstOrNull()
    }

    private fun manualPolicy(stopId: String): ManualPolicy {
        val own = def.stops.first { it.id == stopId }.geofence.manualCheckin
        val set = own != null && (own.enabled != null || own.maxDistanceM != null || own.requirePhoto != null)
        return (if (set) own else def.rules.verification.manualCheckin) ?: ManualPolicy()
    }

    /** The closest recent position that the "I'm here" rule accepts for [stopId], if any. Photo evidence is not supported yet. */
    private fun manualPosition(stopId: String, now: Long): Position? {
        val policy = manualPolicy(stopId)
        if (policy.enabled == false || policy.requirePhoto == true) return null
        val stop = def.stops.first { it.id == stopId }.location
        val lookback = (content.stop(stopId)?.manualLookbackSeconds ?: DEFAULT_LOOKBACK) * 1000L
        return recent
            .filter { now - it.second <= lookback }
            .minByOrNull { Geo.haversine(stop, Point(it.first.lat, it.first.lng)) }
            ?.first
            ?.takeIf { Geo.haversine(stop, Point(it.lat, it.lng)) <= (policy.maxDistanceM ?: DEFAULT_MANUAL_DISTANCE) }
    }

    private suspend fun publish() {
        val state = race.state
        val scoring = def.rules.scoring
        val canSkip = (scoring.allowSkip ?: true) && state.skips < (scoring.maxSkips ?: 1)
        val current = if (over(clock.nowMs())) null else current()?.let(::currentStop)
        val done = state.stops.filter { it.state == StopState.COMPLETED }.map { it.stopId }
        // The newest completion with something to read replaces what was showing.
        completed?.let { before ->
            done.lastOrNull { it !in before && content.stop(it)?.completion?.isNotEmpty() == true }?.let { id ->
                content.stop(id)?.let { reward = Reward(id, it.title, it.completion) }
            }
        }
        completed = done.toSet()
        mutable.value =
            RaceView(
                title = content.title,
                stops = state.stops.map {
                    StopLine(
                        it.stopId,
                        content.stop(it.stopId)?.title ?: it.stopId,
                        it.state,
                        it.penaltySeconds,
                        hidden = it.state == StopState.LOCKED && !content.showsUpcoming
                    )
                },
                current = current,
                penaltySeconds = state.penaltySeconds,
                bonusSeconds = state.bonusSeconds,
                skipPenaltySeconds = if (canSkip) scoring.skipPenaltySeconds ?: DEFAULT_SKIP else null,
                timeLimitSeconds = scoring.timeLimitSeconds,
                finish = if (state.finished) {
                    Finish(
                        state.rawSeconds,
                        state.penaltySeconds,
                        state.bonusSeconds,
                        state.adjustedSeconds
                    )
                } else {
                    null
                },
                closed = closed,
                unsynced = stores.outbox.pendingCount(raceId),
                message = message,
                pins = pins(current?.id),
                position = last,
                recordsMotion = content.recordMotion,
                reward = reward
            )
    }

    private fun pins(current: String?): List<StopPin> {
        val defaultRadius = def.rules.verification.geofenceRadiusM ?: DEFAULT_RADIUS
        return race.state.stops.filter { it.state != StopState.LOCKED || content.showsUpcoming }.mapNotNull { st ->
            val stop = def.stops.firstOrNull { it.id == st.stopId } ?: return@mapNotNull null
            StopPin(
                id = st.stopId,
                title = content.stop(st.stopId)?.title ?: st.stopId,
                lat = stop.location.lat,
                lng = stop.location.lng,
                state = st.state,
                current = st.stopId == current,
                radiusM = if (stop.geofence.shape == "polygon") 0.0 else stop.geofence.radiusM ?: defaultRadius
            )
        }
    }

    private fun currentStop(st: StopProgress): CurrentStop {
        val words = content.stop(st.stopId)
        val stop = def.stops.first { it.id == st.stopId }
        val unlocked = st.state == StopState.UNLOCKED
        val now = clock.nowMs()
        val each = def.rules.team.challengeAnsweredBy == "each_member" && race.state.users.size > 1
        val used = if (each) st.userAttempts[me] ?: 0 else st.attempts
        return CurrentStop(
            id = st.stopId,
            title = words?.title ?: st.stopId,
            address = words?.address,
            clue = words?.approachClue,
            unlocked = unlocked,
            distanceM = last?.let { Geo.haversine(stop.location, Point(it.lat, it.lng)).roundToInt() },
            waitingForTeam = !unlocked && me in st.checkedIn,
            manualCheckinPenaltySeconds =
            if (unlocked || me in st.checkedIn || manualPosition(st.stopId, now) == null) {
                null
            } else {
                def.rules.scoring.manualCheckinPenaltySeconds ?: 0
            },
            challenge =
            if (!unlocked || words == null) {
                null
            } else {
                ChallengeView(
                    type = words.challengeType,
                    prompt = words.prompt,
                    answerFormat = words.answerFormat,
                    choices = words.choices,
                    clues = words.clues,
                    attemptsLeft = stop.challenge.maxAttempts.takeIf { it > 0 }?.let { maxOf(0, it - used) },
                    passed = me in st.passed
                )
            },
            hints =
            stop.hints.mapIndexed { i, hint ->
                val forNavigation = hint.appliesTo == "navigation"
                HintView(
                    index = i,
                    text = words?.hints?.getOrNull(i)?.text?.takeIf { i in st.hints },
                    penaltySeconds = hint.penaltySeconds ?: def.rules.scoring.hintPenaltySeconds ?: DEFAULT_HINT,
                    available = forNavigation || unlocked
                )
            },
            arrival = if (unlocked) words?.arrival.orEmpty() else emptyList()
        )
    }

    private fun JsonObject.string(key: String): String? = (get(key) as? JsonPrimitive)?.takeIf { it.isString }?.content

    private fun JsonObject.int(key: String): Int? = (get(key) as? JsonPrimitive)?.intOrNull

    private fun JsonObject.instant(key: String): Instant? = string(key)?.let { runCatching { Instant.parse(it) }.getOrNull() }

    companion object {
        private const val RECENT_MS = 10 * 60 * 1000L
        private const val MAX_ANSWER = 200
        private const val DEFAULT_WRONG_ANSWER = 30
        private const val DEFAULT_HINT = 120
        private const val DEFAULT_SKIP = 600
        private const val DEFAULT_LOOKBACK = 120
        private const val DEFAULT_MANUAL_DISTANCE = 300.0
        private const val DEFAULT_RADIUS = 60.0
        private const val MAX_FINISH_RETRIES = 3

        /**
         * Opens the race [raceId] for the racer [me]: picks up where a killed app left off, or starts
         * fresh for [users]. [document] is the bundle's map document.
         * Throws `SerializationException` or `IllegalArgumentException` when the document cannot be read.
         */
        suspend fun open(
            raceId: String,
            me: String,
            users: List<String>,
            document: String,
            stores: RaceStores,
            clock: RaceClock,
            wallClock: () -> Instant = Instant::now,
            newId: () -> String = ::uuid7
        ): RaceSession {
            val def = MapDefinition.parse(document)
            val saved = stores.states.load(raceId)?.let { runCatching { Race.resume(def, RaceState.fromJson(it)) }.getOrNull() }
            val session =
                RaceSession(raceId, me, def, RaceContent.parse(document), saved ?: Race.start(def, users), stores, clock, wallClock, newId)
            session.lock.withLock { session.publish() }
            return session
        }

        private val random = SecureRandom()
        private var lastStamp = 0L

        /**
         * A UUIDv7 (CLAUDE.md §3.6). Ids made by this process always increase: the 48-bit millisecond
         * time and the 12 bits after it work as one counter that never goes back.
         */
        @Synchronized
        fun uuid7(): String {
            lastStamp = maxOf(System.currentTimeMillis() shl 12, lastStamp + 1)
            val high = ((lastStamp ushr 12) shl 16) or 0x7000L or (lastStamp and 0xFFF)
            val low = (random.nextLong() and 0x3FFFFFFFFFFFFFFFL) or Long.MIN_VALUE
            return UUID(high, low).toString()
        }
    }
}
