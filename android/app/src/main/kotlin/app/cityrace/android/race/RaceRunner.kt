package app.cityrace.android.race

import app.cityrace.android.flow.Screen
import app.cityrace.api.ApiException
import app.cityrace.api.CityRaceApi
import app.cityrace.api.SignedOutException
import app.cityrace.offline.BundleStore
import app.cityrace.offline.RejectedEvent
import app.cityrace.offline.SyncEngine
import app.cityrace.offline.SyncStalledException
import java.io.File
import java.io.IOException
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.SerializationException

/**
 * Runs the race in play: feeds positions to the [RaceSession], shows its view, and keeps the
 * server in step in the background. Player actions never wait for the network (CLAUDE.md §4):
 * they return once they are stored on the device, and the sync follows.
 */
class RaceRunner(
    private val api: CityRaceApi,
    private val bundles: BundleStore,
    private val stores: RaceStores,
    private val sync: SyncEngine,
    private val photos: PhotoUploads,
    /** Asks for a sync as soon as there is a connection again (WorkManager in the app). */
    private val retryLater: (raceId: String) -> Unit,
    private val monotonicMs: () -> Long,
    private val wallMs: () -> Long = System::currentTimeMillis,
    /** Live pins between teammates; null where there is no socket (tests of the race alone). */
    private val teamLink: TeamLink? = null
) {
    private val mutable = MutableStateFlow<RaceView?>(null)

    /** Where the teammates are, while a team race is on screen. Empty for a solo race. */
    val team: StateFlow<TeamView> = teamLink?.state ?: MutableStateFlow(TeamView())

    /** The race on screen; null while none is open. */
    val view: StateFlow<RaceView?> = mutable

    @Volatile
    private var session: RaceSession? = null
    private var map: Pair<String, Int>? = null

    /** Milliseconds on the race clock, for the timer on screen. */
    fun elapsedMs(): Long = session?.elapsedMs() ?: 0

    /** What the phone's activity recognition says the racer is doing (see [RaceSession.onActivity]). */
    suspend fun onActivity(activity: String, confidence: String) {
        session?.onActivity(activity, confidence)
    }

    /** The racer's switch for letting the team see where they are. */
    suspend fun setSharing(on: Boolean) {
        teamLink?.setSharing(on)
    }

    /**
     * Plays [race] for the racer [me] until the caller cancels. Returns false at once when the
     * race's bundle is not on this device or cannot be read.
     */
    suspend fun run(race: Screen.Racing, me: String, positions: Flow<Position>): Boolean {
        val opened =
            try {
                val document = bundles.document(race.mapId, race.mapVersion) ?: return false
                val startedAt = race.startedAt?.toEpochMilli() ?: wallMs()
                RaceSession.open(
                    race.raceId,
                    me,
                    race.users.ifEmpty {
                        listOf(me)
                    },
                    document,
                    stores,
                    AnchoredClock(startedAt, wallMs(), monotonicMs)
                )
            } catch (_: SerializationException) {
                return false
            } catch (_: IllegalArgumentException) {
                return false
            }
        session = opened
        map = race.mapId to race.mapVersion
        try {
            coroutineScope {
                launch { opened.state.collect { mutable.value = it } }
                launch {
                    positions.collect {
                        opened.onPosition(it)
                        teamLink?.onPosition(it)
                    }
                }
                // The socket only carries pins and "something changed": every fact still comes from sync.
                if (teamLink != null && race.users.size > 1) launch { teamLink.run(race.raceId, me, race.names) { syncNow() } }
                // Teammates' progress and a race ended by the server arrive by asking.
                val every = if (race.users.size > 1) TEAM_POLL_MS else SOLO_POLL_MS
                launch {
                    while (true) {
                        syncNow()
                        delay(every)
                    }
                }
                awaitCancellation()
            }
        } finally {
            session = null
            map = null
            mutable.value = null
        }
    }

    suspend fun select(stopId: String) {
        session?.select(stopId)
    }

    /** The racer has read what the completed stop gave them. */
    suspend fun dismissReward() {
        session?.dismissReward()
    }

    /** The file of a picture or an audio of the map in play, or null when it is not on this device. */
    suspend fun assetFile(assetId: String): File? = map?.let { (mapId, version) -> bundles.assetFile(mapId, version, assetId) }

    suspend fun checkInManually() = act { it.checkInManually() }

    suspend fun answer(text: String = "", choiceId: String = "") = act { it.answer(text, choiceId) }

    suspend fun useHint(index: Int) = act { it.useHint(index) }

    suspend fun skip() = act { it.skip() }

    /** Where the camera should write a photo for the stop in play, and the media id that names it. */
    fun newPhoto(): Pair<String, File>? {
        val current = session ?: return null
        val stop = current.state.value.current?.takeIf { it.challenge?.type == "photo" } ?: return null
        val mediaId = RaceSession.uuid7()
        return mediaId to photos.fileFor(current.raceId, stop.id, mediaId)
    }

    /** The camera has written the photo of [mediaId]: it answers the photo challenge. */
    suspend fun photoTaken(mediaId: String) = act { it.answer(mediaId = mediaId) }

    private suspend fun act(action: suspend (RaceSession) -> Unit) {
        val current = session ?: return
        action(current)
        mutable.value = current.state.value
        syncNow()
    }

    /** Sends what is waiting and takes the server's view of the race. Failing is fine: everything stays on the device. */
    suspend fun syncNow() {
        val current = session ?: return
        try {
            exchange(current)
        } finally {
            if (session === current) mutable.value = current.state.value
        }
    }

    private suspend fun exchange(current: RaceSession) {
        var snapshot: String? = null
        var rejected = emptyList<RejectedEvent>()
        try {
            val summary = sync.drain(current.raceId)
            snapshot = summary.race
            rejected = summary.rejected
        } catch (_: IOException) {
            retryLater(current.raceId)
            return
        } catch (_: SignedOutException) {
            return
        } catch (_: SyncStalledException) {
            return
        } catch (_: ApiException) {
            // The server refused the batch as a whole, usually because the race has ended. Its snapshot says.
        }
        try {
            current.reconcile(snapshot ?: api.raceSnapshot(current.raceId), rejected)
            photos.upload(current.raceId)
        } catch (_: IOException) {
            retryLater(current.raceId)
        } catch (_: ApiException) {
            // Nothing to take from the server this time.
        } catch (_: SignedOutException) {
            // The session ended; the race stays on the device.
        }
    }

    private companion object {
        const val TEAM_POLL_MS = 10_000L
        const val SOLO_POLL_MS = 30_000L
    }
}
