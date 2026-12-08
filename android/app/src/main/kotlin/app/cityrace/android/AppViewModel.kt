package app.cityrace.android

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import app.cityrace.android.flow.AppController
import app.cityrace.android.flow.AppState
import app.cityrace.android.flow.Screen
import app.cityrace.api.Fix
import app.cityrace.api.MapCard
import app.cityrace.location.LocationSource
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.Instant
import javax.inject.Inject
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch

/** Connects the screens to [AppController]: every tap becomes a coroutine in this view model's scope. */
@HiltViewModel
class AppViewModel @Inject constructor(private val controller: AppController, private val location: LocationSource) : ViewModel() {
    val state: StateFlow<AppState> = controller.state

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
