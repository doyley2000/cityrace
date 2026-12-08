package app.cityrace.android.flow

import app.cityrace.api.MapCard
import app.cityrace.api.Team
import app.cityrace.api.User
import java.time.Instant

/** Everything the screens draw. Plain data, so the flow is tested without Android. */
data class AppState(
    val user: User? = null,
    val screen: Screen = Screen.Loading,
    /** A request is in flight; buttons are disabled meanwhile. */
    val busy: Boolean = false,
    /** A sentence for the player about the last thing that failed, if anything. */
    val error: String? = null
)

sealed interface Screen {
    /** Looking for a saved session. */
    data object Loading : Screen

    data object SignIn : Screen

    data class Catalogue(val maps: List<MapCard> = emptyList(), val loaded: Boolean = false) : Screen

    data class MapDetail(val map: MapCard) : Screen

    /**
     * Waiting to start: alone ([team] is null) or with a team. Every racer downloads the bundle
     * first; in a team the captain starts once everyone is ready.
     */
    data class Lobby(
        val mapId: String,
        val mapTitle: String,
        val mapVersion: Int,
        val team: Team? = null,
        /** The race to start. A team member only learns it once the captain has opened one. */
        val raceId: String? = null,
        val isCaptain: Boolean = true,
        val download: Download = Download.NotStarted
    ) : Screen {
        val everyoneReady: Boolean get() = team == null || team.members.all { it.ready }

        /** Whether the Start button is enabled for this player. */
        val canStart: Boolean get() = raceId != null && isCaptain && download is Download.Ready && everyoneReady
    }

    /** The clock is running. The race screen (A5) takes over from here. */
    data class Racing(val raceId: String, val mapId: String, val mapVersion: Int, val mapTitle: String, val startedAt: Instant?) : Screen
}

sealed interface Download {
    data object NotStarted : Download

    data class InProgress(val done: Int, val total: Int) : Download

    /** The bundle and every asset the race needs offline are on the device. */
    data class Ready(val bundleSha256: String) : Download
}
