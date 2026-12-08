package app.cityrace.android.flow

import app.cityrace.android.race.RaceContent
import app.cityrace.api.ApiException
import app.cityrace.api.CityRaceApi
import app.cityrace.api.DeviceInfo
import app.cityrace.api.Fix
import app.cityrace.api.LatLng
import app.cityrace.api.MapCard
import app.cityrace.api.Race
import app.cityrace.api.SignedOutException
import app.cityrace.api.Team
import app.cityrace.offline.AssetCorruptException
import app.cityrace.offline.AssetFetcher
import app.cityrace.offline.BundleMalformedException
import app.cityrace.offline.BundleStore
import java.io.IOException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

/**
 * The path from a cold start to a running race: session, catalogue, lobby, download, ready,
 * start. It owns [state]; the screens only draw it and call back in here.
 *
 * What the server expects, learned against the real backend:
 * - creating a team race clears every member's ready flag, so ready is (re)sent after the race exists;
 * - only the captain can read a team race before it starts, so members follow the team instead;
 * - a team race starts only when every member is ready with the bundle of the race's version.
 */
class AppController(
    private val api: CityRaceApi,
    private val bundles: BundleStore,
    private val assets: AssetFetcher,
    private val activeRace: ActiveRaceStore = MemoryActiveRaceStore(),
    private val device: suspend () -> DeviceInfo
) {
    private val mutable = MutableStateFlow(AppState())
    val state: StateFlow<AppState> = mutable.asStateFlow()

    // --- Session -------------------------------------------------------------------------------

    /** Picks up a saved session, or shows sign-in. */
    suspend fun restore() {
        val user = api.session()
        if (user == null) {
            mutable.value = AppState(screen = Screen.SignIn)
            return
        }
        // A race in play comes first, and needs no network: its bundle is on the device.
        val race = activeRace.load()
        if (race != null && user.id in race.users && bundles.installed(race.mapId, race.mapVersion) != null) {
            mutable.value = AppState(user = user, screen = race)
            return
        }
        mutable.value = AppState(user = user, screen = Screen.Catalogue())
        loadCatalogue()
    }

    suspend fun signInWithGoogle(idToken: String, nonce: String?) = signIn { api.signInWithGoogle(idToken, nonce, device()).user }

    /** Development servers only. */
    suspend fun signInDev(email: String, displayName: String?) =
        signIn { api.signInDev(email.trim(), displayName?.trim()?.ifEmpty { null }).user }

    private suspend fun signIn(call: suspend () -> app.cityrace.api.User) {
        attempt {
            val user = call()
            mutable.value = AppState(user = user, screen = Screen.Catalogue(), busy = true)
            loadCatalogueInner(null)
        }
    }

    suspend fun signOut() {
        try {
            api.signOut()
        } catch (_: IOException) {
            // Signing out works offline: the session is forgotten on this device either way.
        }
        mutable.value = AppState(screen = Screen.SignIn)
    }

    /** Shows a problem that happened outside this class, such as a cancelled Google sign-in. */
    fun report(message: String?) = mutable.update { it.copy(error = message) }

    // --- Catalogue -----------------------------------------------------------------------------

    suspend fun loadCatalogue(near: LatLng? = null) = attempt { loadCatalogueInner(near) }

    private suspend fun loadCatalogueInner(near: LatLng?) {
        val page = api.maps(near = near, limit = 50)
        mutable.update { if (it.screen is Screen.Catalogue) it.copy(screen = Screen.Catalogue(page.items, loaded = true)) else it }
    }

    fun openMap(map: MapCard) = mutable.update { it.copy(screen = Screen.MapDetail(map), error = null) }

    /** Back from a map's page to the catalogue. Leaving a lobby is [leave]. */
    suspend fun backToCatalogue() {
        mutable.update { it.copy(screen = Screen.Catalogue(), error = null) }
        loadCatalogue()
    }

    // --- Lobby ---------------------------------------------------------------------------------

    /** Races alone: the race exists at once and starts as soon as the bundle is on the device. */
    suspend fun startSolo() = attempt {
        val map = (state.value.screen as? Screen.MapDetail)?.map ?: return@attempt
        val race = api.createRace(map.mapId, map.version)
        enterLobby(Screen.Lobby(map.mapId, map.title, race.mapVersion, raceId = race.id))
    }

    /** Starts a team as its captain and opens the team's race, so members can get ready straight away. */
    suspend fun createTeam(name: String) = attempt {
        val map = (state.value.screen as? Screen.MapDetail)?.map ?: return@attempt
        val team = api.createTeam(map.mapId, name.trim())
        // Show the team even if opening the race fails; refreshLobby retries it.
        enterLobby(Screen.Lobby(map.mapId, map.title, map.version, team = team))
        openTeamRace()
    }

    /** Joins a team by its invite code (typed, or from an invite link). */
    suspend fun joinTeam(inviteCode: String) = attempt {
        val team = api.joinTeam(inviteCode.trim().uppercase())
        val map = api.map(team.mapId)
        val me = state.value.user?.id
        val captain = team.members.any { it.userId == me && it.role == "captain" }
        enterLobby(Screen.Lobby(map.mapId, map.title, map.version, team = team, raceId = team.activeRaceId, isCaptain = captain))
    }

    private suspend fun enterLobby(lobby: Screen.Lobby) {
        val installed = bundles.installed(lobby.mapId, lobby.mapVersion)
        val download = if (installed?.ready == true) Download.Ready(installed.bundleSha256) else Download.NotStarted
        mutable.update { it.copy(screen = lobby.copy(download = download)) }
        sendReady()
    }

    private suspend fun openTeamRace() {
        val lobby = state.value.screen as? Screen.Lobby ?: return
        val team = lobby.team ?: return
        if (!lobby.isCaptain || lobby.raceId != null) return
        val race = api.createRace(lobby.mapId, lobby.mapVersion, team.id)
        updateLobby { it.copy(raceId = race.id, mapVersion = race.mapVersion) }
        sendReady()
    }

    /**
     * Downloads the bundle and every asset the race needs offline, verifies them, and (in a team)
     * tells the server this player is ready. Safe to call again after a failure: finished files are kept.
     */
    suspend fun download() = attempt {
        val lobby = state.value.screen as? Screen.Lobby ?: return@attempt
        if (lobby.download is Download.Ready) return@attempt
        updateLobby { it.copy(download = Download.InProgress(0, 0)) }
        try {
            val bundle = api.bundle(lobby.mapId, lobby.mapVersion) ?: error("a bundle request without an ETag cannot answer 304")
            val installed =
                bundles.install(bundle.body, assets) { done, total ->
                    updateLobby { it.copy(download = Download.InProgress(done, total)) }
                }
            check(installed.ready) { "assets are missing after install: ${installed.missingAssetIds}" }
            updateLobby { it.copy(download = Download.Ready(installed.bundleSha256)) }
        } catch (e: Exception) {
            updateLobby { it.copy(download = Download.NotStarted) }
            throw e
        }
        sendReady()
    }

    /** Tells the server this player has the bundle. Only teams track readiness, and only once the race exists. */
    private suspend fun sendReady() {
        val lobby = state.value.screen as? Screen.Lobby ?: return
        val team = lobby.team ?: return
        val ready = lobby.download as? Download.Ready ?: return
        if (lobby.raceId == null && team.activeRaceId == null) return
        val me = state.value.user?.id
        if (team.members.any { it.userId == me && it.ready }) return
        try {
            val updated = api.setReady(team.id, true, ready.bundleSha256)
            updateLobby { it.copy(team = updated) }
        } catch (e: ApiException) {
            // The race pins another version than the one on this device (the map was republished
            // in between). Members cannot read the pinned version yet, so offer the download again.
            if (e.problem.code == "bundle_mismatch") updateLobby { it.copy(download = Download.NotStarted) }
            throw e
        }
    }

    /** Polled while the lobby is on screen: who is ready, and whether the captain has started. */
    suspend fun refreshLobby() = attempt(quiet = true) {
        val lobby = state.value.screen as? Screen.Lobby ?: return@attempt
        val before = lobby.team ?: return@attempt
        val team = api.team(before.id)
        updateLobby { it.copy(team = team, raceId = it.raceId ?: team.activeRaceId) }
        val raceId = team.activeRaceId
        if (team.status == "racing" && raceId != null) {
            racing(api.race(raceId))
            return@attempt
        }
        openTeamRace()
        sendReady()
    }

    /** Starts the clock from where the player stands. The server checks the start area and team readiness. */
    suspend fun start(location: Fix) = attempt {
        val lobby = state.value.screen as? Screen.Lobby ?: return@attempt
        val raceId = lobby.raceId ?: return@attempt
        racing(api.startRace(raceId, location))
    }

    private suspend fun racing(race: Race) {
        val lobby = state.value.screen as? Screen.Lobby ?: return
        if (race.status != "in_progress") return
        val users = race.participantUserIds.ifEmpty { listOfNotNull(state.value.user?.id) }
        val names = lobby.team?.members.orEmpty().associate { it.userId to it.displayName }
        val racing = Screen.Racing(race.id, race.mapId, race.mapVersion, race.mapTitle ?: lobby.mapTitle, race.startedAt, users, names)
        activeRace.save(racing)
        mutable.update { it.copy(screen = racing) }
    }

    // --- After the race ------------------------------------------------------------------------

    /**
     * Shows what the server made of the finished race: rank, times and splits. The server only has a
     * result once the finish has reached it, so until then the race screen stays and keeps sending.
     */
    suspend fun showResult() = attempt {
        val racing = state.value.screen as? Screen.Racing ?: return@attempt
        val result =
            try {
                api.result(racing.raceId)
            } catch (e: ApiException) {
                if (e.problem.code != "race_not_finished") throw e
                mutable.update { it.copy(error = "The server has not confirmed your finish yet. Try again in a moment.") }
                return@attempt
            }
        mutable.update { it.copy(screen = Screen.Results(racing, result, stopTitles(racing))) }
    }

    private suspend fun stopTitles(race: Screen.Racing): Map<String, String> {
        val document = bundles.document(race.mapId, race.mapVersion) ?: return emptyMap()
        return try {
            RaceContent.parse(document).stops.associate { it.id to it.title }
        } catch (_: RuntimeException) {
            emptyMap()
        }
    }

    /** Opens the leaderboard of the map on screen: from its detail page, or from a result (in the division it was raced in). */
    suspend fun openLeaderboard() {
        val board =
            when (val from = state.value.screen) {
                is Screen.MapDetail -> Screen.Leaderboard(from.map.mapId, from.map.title, from.map.version, from = from)
                is Screen.Results -> Screen.Leaderboard(
                    mapId = from.race.mapId,
                    mapTitle = from.race.mapTitle,
                    version = from.race.mapVersion,
                    division = from.result.division ?: "solo",
                    from = from
                )
                else -> return
            }
        mutable.update { it.copy(screen = board, error = null) }
        loadLeaderboard()
    }

    /** Switches the leaderboard on screen to another [division] or [period] and loads it. */
    suspend fun showLeaderboard(division: String? = null, period: String? = null) {
        val board = state.value.screen as? Screen.Leaderboard ?: return
        mutable.update {
            it.copy(screen = board.copy(division = division ?: board.division, period = period ?: board.period, board = null))
        }
        loadLeaderboard()
    }

    private suspend fun loadLeaderboard() = attempt {
        val wanted = state.value.screen as? Screen.Leaderboard ?: return@attempt
        val page = api.leaderboard(wanted.mapId, wanted.version, wanted.division, wanted.period, limit = LEADERBOARD_ROWS)
        // The racer may have switched division or period while this one was loading.
        mutable.update { if (it.screen == wanted) it.copy(screen = wanted.copy(board = page)) else it }
    }

    /** Back from the leaderboard to where it was opened from. */
    fun closeLeaderboard() {
        val board = state.value.screen as? Screen.Leaderboard ?: return
        mutable.update { it.copy(screen = board.from, error = null) }
    }

    /** The race is over (finished, timed out or closed by the server): back to the catalogue. */
    suspend fun closeRace() {
        if (state.value.screen !is Screen.Racing && state.value.screen !is Screen.Results) return
        activeRace.save(null)
        mutable.update { it.copy(screen = Screen.Catalogue(), error = null) }
        loadCatalogue()
    }

    /** Gives up the race in play. This needs the server, so it fails without a connection and the race goes on. */
    suspend fun abandonRace() {
        val racing = state.value.screen as? Screen.Racing ?: return
        var abandoned = false
        attempt {
            api.abandonRace(racing.raceId)
            abandoned = true
        }
        if (abandoned) closeRace()
    }

    /** Leaves the lobby: a solo race is abandoned, a team is left (the server passes the captaincy on). */
    suspend fun leave() = attempt {
        val lobby = state.value.screen as? Screen.Lobby ?: return@attempt
        val me = state.value.user?.id
        val team: Team? = lobby.team
        if (team != null && me != null) {
            api.removeMember(team.id, me)
        } else if (lobby.raceId != null) {
            api.abandonRace(lobby.raceId)
        }
        mutable.update { it.copy(screen = Screen.Catalogue()) }
        loadCatalogueInner(null)
    }

    // --- Plumbing ------------------------------------------------------------------------------

    private fun updateLobby(change: (Screen.Lobby) -> Screen.Lobby) =
        mutable.update { current -> (current.screen as? Screen.Lobby)?.let { current.copy(screen = change(it)) } ?: current }

    /**
     * Runs one user action: marks the state busy, and turns every expected failure into a sentence
     * in [AppState.error]. A [quiet] action (background polling) neither shows busy nor replaces the error.
     */
    private suspend fun attempt(quiet: Boolean = false, action: suspend () -> Unit) {
        if (!quiet) mutable.update { it.copy(busy = true, error = null) }
        try {
            action()
        } catch (_: SignedOutException) {
            mutable.value = AppState(screen = Screen.SignIn, error = "Please sign in again.")
        } catch (e: ApiException) {
            if (!quiet) mutable.update { it.copy(error = e.problem.detail ?: e.problem.title) }
        } catch (e: AssetCorruptException) {
            mutable.update { it.copy(error = "A download did not arrive intact. Try again.") }
        } catch (e: BundleMalformedException) {
            mutable.update { it.copy(error = "This race could not be read. Update the app and try again.") }
        } catch (e: IOException) {
            if (!quiet) mutable.update { it.copy(error = "No connection. Check your signal and try again.") }
        } finally {
            if (!quiet) mutable.update { it.copy(busy = false) }
        }
    }

    private companion object {
        const val LEADERBOARD_ROWS = 50
    }
}
