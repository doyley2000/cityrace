package app.cityrace.android

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import app.cityrace.android.flow.AppController
import app.cityrace.android.flow.AppState
import app.cityrace.android.flow.Screen
import app.cityrace.android.race.MotionActivity
import app.cityrace.android.race.Position
import app.cityrace.android.race.RaceRunner
import app.cityrace.android.race.RaceView
import app.cityrace.android.race.TeamView
import app.cityrace.api.Fix
import app.cityrace.api.MapCard
import app.cityrace.location.ActivitySource
import app.cityrace.location.LocationSource
import dagger.hilt.android.lifecycle.HiltViewModel
import java.io.File
import java.time.Instant
import javax.inject.Inject
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch

/** Connects the screens to [AppController]: every tap becomes a coroutine in this view model's scope. */
@HiltViewModel
class AppViewModel @Inject constructor(
    private val controller: AppController,
    private val location: LocationSource,
    private val activity: ActivitySource,
    private val runner: RaceRunner
) : ViewModel() {
    val state: StateFlow<AppState> = controller.state

    /** The race in play, while the flow is on the race screen. */
    val race: StateFlow<RaceView?> = runner.view

    /** Where the teammates are, while a team race is on screen. */
    val team: StateFlow<TeamView> = runner.team

    /** An invite code from a link that arrived before the player was signed in. */
    private var pendingInvite: String? = null

    init {
        viewModelScope.launch {
            controller.restore()
            joinPending()
        }
        // While a team lobby is on screen, poll for teammates getting ready and for the start.
        viewModelScope.launch {
            state
                .map { (it.screen as? Screen.Lobby)?.team != null }
                .distinctUntilChanged()
                .collectLatest { inTeamLobby ->
                    while (inTeamLobby) {
                        delay(LOBBY_POLL_MS)
                        controller.refreshLobby()
                    }
                }
        }
        // While the flow is in a race, the runner plays it: positions in, view out, sync in the background.
        viewModelScope.launch {
            state
                .map { it.screen as? Screen.Racing }
                .distinctUntilChanged()
                .collectLatest { racing ->
                    val me = state.value.user?.id
                    if (racing == null || me == null) return@collectLatest
                    val positions =
                        location.fixes().map {
                            val capturedAt = if (it.timeMs > 0) Instant.ofEpochMilli(it.timeMs) else Instant.now()
                            Position(it.lat, it.lng, it.accuracyM.toDouble(), capturedAt, it.speedMps?.toDouble())
                        }
                    coroutineScope {
                        // What the phone thinks the racer is doing, for the map's movement rules.
                        val motion =
                            launch {
                                activity.results().collect { result ->
                                    val (name, confidence) = MotionActivity.pick(result.candidates.map { it.type to it.confidence })
                                    runner.onActivity(name, confidence)
                                }
                            }
                        val opened = runner.run(racing, me, positions)
                        motion.cancel()
                        if (!opened) {
                            controller.closeRace()
                            controller.report("This race is no longer on this device.")
                        }
                    }
                }
        }
    }

    // --- The race in play. None of these wait for the network. ---

    fun raceElapsedMs(): Long = runner.elapsedMs()

    fun selectStop(stopId: String) = launchRace { runner.select(stopId) }

    fun checkInManually() = launchRace { runner.checkInManually() }

    fun answer(text: String, choiceId: String) = launchRace { runner.answer(text, choiceId) }

    fun useHint(index: Int) = launchRace { runner.useHint(index) }

    fun skipStop() = launchRace { runner.skip() }

    fun setSharing(on: Boolean) = launchRace { runner.setSharing(on) }

    fun dismissReward() = launchRace { runner.dismissReward() }

    /** The file of a picture or an audio of the map in play, or null when it is not on this device. */
    suspend fun assetFile(assetId: String): File? = runner.assetFile(assetId)

    /** Where the camera should write the photo for the stop in play, with the id that names it. */
    fun newPhoto(): Pair<String, File>? = runner.newPhoto()

    fun photoTaken(mediaId: String) = launchRace { runner.photoTaken(mediaId) }

    /** Leaves a race that is over. */
    fun closeRace() = act { controller.closeRace() }

    fun abandonRace() = act { controller.abandonRace() }

    fun showResult() = act { controller.showResult() }

    fun openLeaderboard() = act { controller.openLeaderboard() }

    fun showLeaderboard(division: String?, period: String?) = act { controller.showLeaderboard(division, period) }

    fun closeLeaderboard() = controller.closeLeaderboard()

    private fun launchRace(action: suspend () -> Unit) {
        viewModelScope.launch { action() }
    }

    fun signInDev(email: String, name: String) = act { controller.signInDev(email, name) }

    fun signInWithGoogle(idToken: String, nonce: String) = act { controller.signInWithGoogle(idToken, nonce) }

    fun signOut() = act { controller.signOut() }

    fun report(message: String?) = controller.report(message)

    fun refreshCatalogue() = act { controller.loadCatalogue() }

    fun openMap(map: MapCard) = controller.openMap(map)

    fun backToCatalogue() = act { controller.backToCatalogue() }

    fun startSolo() = act { controller.startSolo() }

    fun createTeam(name: String) = act { controller.createTeam(name) }

    fun joinTeam(code: String) = act { controller.joinTeam(code) }

    fun download() = act { controller.download() }

    fun leaveLobby() = act { controller.leave() }

    /** Starts the race from the player's current position; the server checks the start area. */
    fun start() = act {
        val fix = location.current()
        if (fix == null) {
            controller.report("Your location is needed to start. Allow location access and make sure location is on.")
        } else {
            val capturedAt = if (fix.timeMs > 0) Instant.ofEpochMilli(fix.timeMs) else Instant.now()
            controller.start(Fix(fix.lat, fix.lng, fix.accuracyM.toDouble(), capturedAt, speedMps = fix.speedMps?.toDouble()))
        }
    }

    /** An invite link was opened: join now if signed in, otherwise right after sign-in. */
    fun openInvite(code: String) {
        pendingInvite = code
        act { joinPending() }
    }

    private suspend fun joinPending() {
        val code = pendingInvite ?: return
        val screen = state.value.screen
        if (state.value.user == null || screen is Screen.Lobby || screen is Screen.Racing) return
        pendingInvite = null
        controller.joinTeam(code)
    }

    private fun act(action: suspend () -> Unit) {
        viewModelScope.launch {
            action()
            joinPending()
        }
    }

    private companion object {
        const val LOBBY_POLL_MS = 3_000L
    }
}
