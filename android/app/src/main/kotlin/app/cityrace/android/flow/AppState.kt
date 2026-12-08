package app.cityrace.android.flow

import app.cityrace.api.Leaderboard as LeaderboardPage
import app.cityrace.api.MapCard
import app.cityrace.api.RaceResult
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

    /**
     * The clock is running; the race screen plays it. [users] are the racers of this race (one when
     * solo) and [names] their display names by user id, for the team's live pins.
     */
    data class Racing(
        val raceId: String,
        val mapId: String,
        val mapVersion: Int,
        val mapTitle: String,
        val startedAt: Instant?,
        val users: List<String> = emptyList(),
        val names: Map<String, String> = emptyMap()
    ) : Screen

    /** After the finish: what the server made of [race]. [stopTitles] names the stops of the splits. */
    data class Results(val race: Racing, val result: RaceResult, val stopTitles: Map<String, String> = emptyMap()) : Screen

    /**
     * The fastest races of one map version. [division] is `solo` or `team`, [period] is `all_time`,
     * `month`, `week` or `day`; [board] is null until it has loaded. Back returns to [from].
     */
    data class Leaderboard(
        val mapId: String,
        val mapTitle: String,
        val version: Int,
        val division: String = "solo",
        val period: String = "all_time",
        val board: LeaderboardPage? = null,
        val from: Screen = Catalogue()
    ) : Screen
}

/**
 * Remembers the race in play across app restarts, so a racer whose app was killed in a subway
 * tunnel is back in the race without the network.
 */
interface ActiveRaceStore {
    suspend fun load(): Screen.Racing?

    /** Saves the race in play, or forgets it when [race] is null. */
    suspend fun save(race: Screen.Racing?)
}

class MemoryActiveRaceStore(private var race: Screen.Racing? = null) : ActiveRaceStore {
    override suspend fun load(): Screen.Racing? = race

    override suspend fun save(race: Screen.Racing?) {
        this.race = race
    }
}

sealed interface Download {
    data object NotStarted : Download

    data class InProgress(val done: Int, val total: Int) : Download

    /** The bundle and every asset the race needs offline are on the device. */
    data class Ready(val bundleSha256: String) : Download
}
