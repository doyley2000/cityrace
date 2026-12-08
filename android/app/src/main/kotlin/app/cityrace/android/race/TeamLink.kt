package app.cityrace.android.race

import app.cityrace.api.ApiException
import app.cityrace.api.CityRaceApi
import app.cityrace.api.DeviceInfo
import app.cityrace.api.Pin
import app.cityrace.api.RealtimeCodec
import app.cityrace.api.RealtimeConnector
import app.cityrace.api.RealtimeEvent
import app.cityrace.api.RealtimeSocket
import app.cityrace.api.SignedOutException
import app.cityrace.engine.Geo
import app.cityrace.engine.Point
import java.io.IOException
import java.time.Instant
import kotlin.math.roundToInt
import kotlin.random.Random
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** One teammate on the race screen. [pin] is where they last were, when they are sharing it. */
data class Teammate(
    val userId: String,
    val name: String,
    /** `online`, `stale`, `offline`, `paused` or `inactive`. */
    val presence: String,
    val pin: Pin? = null,
    /** Meters from this racer's last position to the teammate's pin, when both are known. */
    val distanceM: Int? = null
)

/** What the race screen shows about the team. */
data class TeamView(
    /** The socket is open; without it teammates' pins are simply old. */
    val connected: Boolean = false,
    val teammates: List<Teammate> = emptyList(),
    /** Movement rules that fired during this race, newest last. */
    val notices: List<String> = emptyList(),
    /** This racer lets the team see where they are. Their own switch. */
    val sharing: Boolean = true
)

/**
 * Remembers that the racer stopped sharing their position in a race, so that restarting the app
 * does not quietly share it again.
 */
interface SharingChoice {
    suspend fun paused(raceId: String): Boolean

    suspend fun set(raceId: String, paused: Boolean)
}

class MemorySharingChoice : SharingChoice {
    private val paused = java.util.concurrent.ConcurrentHashMap.newKeySet<String>()

    override suspend fun paused(raceId: String): Boolean = raceId in paused

    override suspend fun set(raceId: String, paused: Boolean) {
        if (paused) this.paused.add(raceId) else this.paused.remove(raceId)
    }
}

/**
 * Live pins between teammates over the socket of `contracts/realtime.json`. Best-effort by design
 * (CLAUDE.md §4): nothing durable travels here. When the server says the race changed, the caller
 * syncs to read what; when the socket is down, the race goes on and this reconnects on its own.
 */
class TeamLink(
    private val api: CityRaceApi,
    private val connector: RealtimeConnector,
    private val device: suspend () -> DeviceInfo,
    private val now: () -> Instant = Instant::now,
    private val newId: () -> String = RaceSession::uuid7,
    private val pause: suspend (Long) -> Unit = { delay(it) },
    private val jitterMs: () -> Long = { Random.nextLong(MAX_JITTER_MS) },
    private val choice: SharingChoice = MemorySharingChoice()
) {
    private val mutable = MutableStateFlow(TeamView())
    val state: StateFlow<TeamView> = mutable

    @Volatile
    private var position: Position? = null

    @Volatile
    private var lastSeq: Long? = null

    /** The race being served, and its socket once the server has welcomed us. */
    @Volatile
    private var race: String? = null

    @Volatile
    private var live: RealtimeSocket? = null

    @Volatile
    private var paused = false

    /** The last position the team was sent. */
    @Volatile
    private var shared: Position? = null

    /**
     * The racer's switch: let the team see where they are, or not. Off, no position leaves this
     * phone for the team and the server forgets the last one. The race itself is not affected:
     * check-ins and the route the map's rules ask for are still recorded.
     */
    suspend fun setSharing(on: Boolean) {
        val raceId = race ?: return
        paused = !on
        choice.set(raceId, !on)
        mutable.update { it.copy(sharing = on) }
        // The server dropped the last pin with the pause, so the next one is sent even if nobody moved.
        if (on) shared = null
        live?.send(RealtimeCodec.pinPause(newId(), now(), !on))
    }

    /** This racer moved: the next pin carries it, and the distances to teammates follow. */
    fun onPosition(latest: Position) {
        position = latest
        mutable.update { view -> view.copy(teammates = view.teammates.map { it.copy(distanceM = distance(it.pin)) }) }
    }

    /**
     * Keeps the team connected for the race [raceId] until the caller cancels, or until the server
     * says there is nothing to connect to (the race is over, or another device took over).
     * [names] are the teammates' display names by user id; [onRaceChanged] is called when a sync is due.
     */
    suspend fun run(raceId: String, me: String, names: Map<String, String>, onRaceChanged: suspend () -> Unit) {
        lastSeq = null
        paused = choice.paused(raceId)
        race = raceId
        mutable.value =
            TeamView(teammates = names.filterKeys { it != me }.map { (id, name) -> Teammate(id, name, "offline") }, sharing = !paused)
        var failures = 0
        try {
            while (true) {
                val socket = open(raceId) ?: return
                if (socket is Opened.Socket) {
                    val welcomed = serve(socket.socket, raceId, me, names, onRaceChanged)
                    mutable.update { it.copy(connected = false) }
                    if (welcomed) failures = 0
                    if (socket.socket.closeCode in FINAL_CLOSE_CODES) return
                }
                failures++
                pause(backoffMs(failures) + jitterMs())
            }
        } finally {
            race = null
            mutable.value = TeamView()
        }
    }

    private sealed interface Opened {
        class Socket(val socket: RealtimeSocket) : Opened

        data object Later : Opened
    }

    /** Null when there is no point in trying again. */
    private suspend fun open(raceId: String): Opened? = try {
        Opened.Socket(connector.connect(api.realtimeTicket(raceId).url))
    } catch (e: ApiException) {
        // 409 race_not_active, 403, 404: the race is over or not ours. Server trouble passes.
        if (e.retryable) Opened.Later else null
    } catch (_: IOException) {
        Opened.Later
    } catch (_: SignedOutException) {
        null
    }

    /** Talks on one open socket until it ends. True when the server welcomed us, so the next failure starts the backoff afresh. */
    private suspend fun serve(
        socket: RealtimeSocket,
        raceId: String,
        me: String,
        names: Map<String, String>,
        onRaceChanged: suspend () -> Unit
    ): Boolean = coroutineScope {
        var welcomed = false
        var timers: Job? = null
        try {
            socket.send(RealtimeCodec.hello(newId(), now(), raceId, lastSeq, device()))
            for (text in socket.incoming) {
                val frame = RealtimeCodec.decode(text) ?: continue
                frame.seq?.let { seq -> lastSeq = maxOf(lastSeq ?: seq, seq) }
                when (val event = frame.event) {
                    is RealtimeEvent.Welcome -> {
                        welcomed = true
                        mutable.update { it.copy(connected = true) }
                        // The server may remember another answer from before; this phone's switch is the truth.
                        socket.send(RealtimeCodec.pinPause(newId(), now(), paused))
                        live = socket
                        timers?.cancel()
                        timers =
                            launch {
                                launch { every(event.heartbeatSeconds) { socket.send(RealtimeCodec.ping(newId(), now())) } }
                                launch { sharePins(socket, event.pinMinIntervalSeconds) }
                            }
                    }
                    is RealtimeEvent.Snapshot -> mutable.update { view ->
                        view.copy(
                            teammates = event.members.filter { it.userId != me }.map {
                                Teammate(it.userId, it.displayName ?: names[it.userId] ?: "Teammate", it.presence, it.pin, distance(it.pin))
                            }
                        )
                    }
                    is RealtimeEvent.PinUpdated -> teammate(event.userId) {
                        it.copy(pin = event.pin, presence = "online", distanceM = distance(event.pin))
                    }
                    is RealtimeEvent.Presence -> teammate(event.userId) {
                        // A racer who stops sharing takes their last pin with them.
                        if (event.presence ==
                            "paused"
                        ) {
                            it.copy(presence = event.presence, pin = null, distanceM = null)
                        } else {
                            it.copy(presence = event.presence)
                        }
                    }
                    is RealtimeEvent.RaceChanged -> launch { onRaceChanged() }
                    is RealtimeEvent.MovementNotice -> {
                        val who = if (event.userId == me) "You" else names[event.userId] ?: "A teammate"
                        mutable.update { it.copy(notices = (it.notices + TeamText.notice(who, event)).takeLast(MAX_NOTICES)) }
                        launch { onRaceChanged() }
                    }
                    is RealtimeEvent.Failure -> Unit // rate_limited and the like: the next pin is simply later
                }
            }
        } finally {
            live = null
            timers?.cancel()
            socket.close()
        }
        welcomed
    }

    private suspend fun every(seconds: Int, action: () -> Unit) {
        while (true) {
            pause(seconds * 1000L)
            action()
        }
    }

    /** Sends this racer's position at most once per [intervalSeconds], only when it is new, and never while sharing is off. */
    private suspend fun sharePins(socket: RealtimeSocket, intervalSeconds: Int) {
        shared = null
        while (true) {
            val latest = position
            if (!paused && latest != null && latest != shared) {
                val pin =
                    Pin(
                        latest.lat,
                        latest.lng,
                        latest.accuracyM.coerceIn(0.0, MAX_ACCURACY_M),
                        speedMps = latest.speedMps?.coerceIn(0.0, MAX_SPEED_MPS),
                        capturedAt = latest.capturedAt
                    )
                socket.send(RealtimeCodec.pinUpdate(newId(), now(), pin))
                shared = latest
            }
            pause(intervalSeconds * 1000L)
        }
    }

    private fun teammate(userId: String, change: (Teammate) -> Teammate) =
        mutable.update { view -> view.copy(teammates = view.teammates.map { if (it.userId == userId) change(it) else it }) }

    private fun distance(pin: Pin?): Int? {
        val mine = position ?: return null
        return pin?.let { Geo.haversine(Point(mine.lat, mine.lng), Point(it.lat, it.lng)).roundToInt() }
    }

    companion object {
        /** 1 s, 2 s, 4 s ... capped at 30 s, as the protocol asks; the caller adds jitter. */
        fun backoffMs(failures: Int): Long = (1000L shl (failures - 1).coerceIn(0, 5)).coerceAtMost(MAX_BACKOFF_MS)

        private const val MAX_BACKOFF_MS = 30_000L
        private const val MAX_JITTER_MS = 500L
        private const val MAX_NOTICES = 5
        private const val MAX_ACCURACY_M = 10_000.0
        private const val MAX_SPEED_MPS = 100.0

        /** Close codes after which connecting again is wrong: not a member, no such race, another device took over. */
        private val FINAL_CLOSE_CODES = setOf(4403, 4404, 4409)
    }
}

/** The words of the team section, apart from Compose so they are tested. */
object TeamText {
    fun notice(who: String, event: RealtimeEvent.MovementNotice): String {
        val seen = if (who == "You") "You were seen ${event.activity}" else "$who was seen ${event.activity}"
        return when (event.action) {
            "time_penalty" -> "$seen: +${event.penaltySeconds ?: 0} s."
            "disqualify_leaderboard" -> "$seen. This race will not be on the leaderboard."
            else -> "$seen. Stay on foot."
        }
    }

    /** "Sam: 120 m from you, 2 min ago" or "Sam: offline". */
    fun line(teammate: Teammate, now: Instant): String {
        val pin = teammate.pin
        val where =
            when {
                teammate.presence == "paused" -> "not sharing location"
                pin == null -> if (teammate.presence == "online") "no position yet" else "offline"
                else -> listOfNotNull(
                    teammate.distanceM?.let { if (it >= 1000) "%.1f km from you".format(it / 1000.0) else "$it m from you" },
                    age(pin.capturedAt, now),
                    "offline".takeIf { teammate.presence == "offline" || teammate.presence == "inactive" }
                ).joinToString(", ")
            }
        return "${teammate.name}: $where"
    }

    private fun age(at: Instant, now: Instant): String {
        val seconds = (now.epochSecond - at.epochSecond).coerceAtLeast(0)
        return when {
            seconds < 60 -> "just now"
            seconds < 3600 -> "${seconds / 60} min ago"
            else -> "${seconds / 3600} h ago"
        }
    }
}
