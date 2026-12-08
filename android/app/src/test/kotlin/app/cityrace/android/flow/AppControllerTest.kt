package app.cityrace.android.flow

import app.cityrace.api.CityRaceApi
import app.cityrace.api.DeviceInfo
import app.cityrace.api.Fix
import app.cityrace.api.HttpRequest
import app.cityrace.api.MemoryTokenStore
import app.cityrace.api.Problem
import app.cityrace.offline.AssetFetcher
import app.cityrace.offline.BundleStore
import java.io.File
import java.time.Instant
import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir

class AppControllerTest {
    @TempDir
    lateinit var dir: File

    private val server = FakeServer()
    private val tokens = MemoryTokenStore()
    private val records = MemoryBundleRecords()
    private val active = MemoryActiveRaceStore()
    private val here = Fix(40.75236, -73.97744, 8.0, Instant.parse("2026-12-08T12:00:30Z"))

    private fun controller(): AppController {
        val api = CityRaceApi(server, "http://api.test", tokens, now = { Instant.parse("2026-12-08T12:00:00Z") })
        val fetcher = AssetFetcher { url -> server.send(HttpRequest("GET", url)).body }
        return AppController(api, BundleStore(records, dir), fetcher, active) { DeviceInfo("device-1", "android") }
    }

    private suspend fun signedIn(): AppController = controller().also { it.signInDev("me@example.com", "Me") }

    private val AppController.lobby: Screen.Lobby get() = state.value.screen as Screen.Lobby

    @Test
    fun `a cold start without a session shows sign-in`() = runBlocking {
        val app = controller()
        assertEquals(Screen.Loading, app.state.value.screen)
        app.restore()
        assertEquals(Screen.SignIn, app.state.value.screen)
        assertTrue(server.log.isEmpty())
    }

    @Test
    fun `a cold start with a session goes straight to the catalogue`() = runBlocking {
        tokens.save(server.session)
        val app = controller()
        app.restore()
        assertEquals(Screen.Catalogue(listOf(server.map), loaded = true), app.state.value.screen)
        assertEquals("Me", app.state.value.user?.displayName)
    }

    @Test
    fun `signing in loads the catalogue and signing out forgets the session`() = runBlocking {
        val app = signedIn()
        assertEquals(listOf(server.map), (app.state.value.screen as Screen.Catalogue).maps)
        assertFalse(app.state.value.busy)
        app.signOut()
        assertEquals(AppState(screen = Screen.SignIn), app.state.value)
        assertNull(tokens.load())
    }

    @Test
    fun `a solo race downloads, then starts`() = runBlocking {
        val app = signedIn()
        app.openMap(server.map)
        app.startSolo()
        assertEquals("race-1", app.lobby.raceId)
        assertNull(app.lobby.team)
        assertEquals(Download.NotStarted, app.lobby.download)
        assertFalse(app.lobby.canStart)

        app.download()
        assertEquals(Download.Ready(server.bundleSha()), app.lobby.download)
        assertTrue(app.lobby.canStart)
        assertEquals(2, dir.listFiles()!!.size)

        app.start(here)
        val racing = app.state.value.screen as Screen.Racing
        assertEquals("race-1", racing.raceId)
        assertEquals(3, racing.mapVersion)
        assertEquals(Instant.parse("2026-12-08T12:01:00Z"), racing.startedAt)
        assertFalse(server.log.any { it.contains("/ready") })
    }

    @Test
    fun `a captain opens the team race and is marked ready after the download`() = runBlocking {
        val app = signedIn()
        app.openMap(server.map)
        app.createTeam(" The Testers ")
        assertEquals("ABC234", app.lobby.team?.inviteCode)
        assertEquals("race-1", app.lobby.raceId)
        assertTrue(app.lobby.isCaptain)
        assertFalse(app.lobby.canStart)

        app.download()
        assertTrue(app.lobby.team!!.members.single().ready)
        assertTrue(app.lobby.canStart)
        // Ready goes to the server after the race exists, because creating the race clears it.
        assertTrue(server.log.indexOf("POST /v1/races") < server.log.indexOf("PUT /v1/teams/team-1/ready"))

        app.start(here)
        // The teammates' names travel with the race, for the live pins on the race screen.
        assertEquals(mapOf("user-me" to "Me"), (app.state.value.screen as Screen.Racing).names)
    }

    @Test
    fun `a captain cannot start while a teammate is still downloading`() = runBlocking {
        val app = signedIn()
        app.openMap(server.map)
        app.createTeam("The Testers")
        app.download()
        server.team = server.team!!.copy(members = server.team!!.members + server.member("user-2", "Sam"))
        app.refreshLobby()
        assertEquals(2, app.lobby.team!!.members.size)
        assertFalse(app.lobby.canStart)

        // Even if the button were pressed, the server refuses and says who is missing.
        app.start(here)
        assertTrue(app.state.value.screen is Screen.Lobby)
        assertEquals("Sam has not downloaded this version yet", app.state.value.error)

        server.team = server.team!!.copy(members = server.team!!.members.map { it.copy(ready = true) })
        app.refreshLobby()
        assertTrue(app.lobby.canStart)
    }

    @Test
    fun `a member joins by code, gets ready and follows the captain's start`() = runBlocking {
        server.team = server.newTeam(server.member("user-cap", "Cap", role = "captain", ready = true), activeRaceId = "race-1")
        val app = signedIn()
        app.joinTeam(" abc234 ")
        assertFalse(app.lobby.isCaptain)
        assertEquals("race-1", app.lobby.raceId)
        assertEquals(2, app.lobby.team!!.members.size)

        app.download()
        assertTrue(app.lobby.team!!.members.first { it.userId == "user-me" }.ready)
        assertFalse(app.lobby.canStart) // only the captain starts

        // Members cannot read the race before it starts, so they watch the team.
        app.refreshLobby()
        assertTrue(app.state.value.screen is Screen.Lobby)
        assertFalse(server.log.contains("GET /v1/races/race-1"))
    }

    @Test
    fun `a member is taken into the race when the team starts`() = runBlocking {
        val app = signedIn()
        // The captain's race, as the fake creates it, then this player joins as a member.
        app.openMap(server.map)
        app.createTeam("The Testers")
        val captainsRace = server.race!!
        server.team =
            server.team!!.copy(
                members = listOf(
                    server.member("user-cap", "Cap", role = "captain", ready = true),
                    server.member("user-me", "Me", ready = true)
                ),
                status = "racing"
            )
        server.race = captainsRace.copy(status = "in_progress", startedAt = Instant.parse("2026-12-08T12:05:00Z"))
        app.refreshLobby()
        val racing = app.state.value.screen as Screen.Racing
        assertEquals("race-1", racing.raceId)
        assertEquals(Instant.parse("2026-12-08T12:05:00Z"), racing.startedAt)
    }

    @Test
    fun `a bundle already on the device is not downloaded again`() = runBlocking {
        val app = signedIn()
        app.openMap(server.map)
        app.startSolo()
        app.download()
        app.leave()
        assertTrue(server.log.contains("POST /v1/races/race-1/abandon"))
        assertTrue(app.state.value.screen is Screen.Catalogue)

        server.log.clear()
        app.openMap(server.map)
        app.createTeam("The Testers")
        assertEquals(Download.Ready(server.bundleSha()), app.lobby.download)
        assertTrue(app.lobby.canStart)
        assertFalse(server.log.any { it.contains("/bundle") })
        assertTrue(server.log.contains("PUT /v1/teams/team-1/ready"))
    }

    @Test
    fun `a damaged download is reported and the retry succeeds`() = runBlocking {
        val app = signedIn()
        app.openMap(server.map)
        app.startSolo()
        server.corruptOnce += "intro"
        app.download()
        assertEquals(Download.NotStarted, app.lobby.download)
        assertEquals("A download did not arrive intact. Try again.", app.state.value.error)

        app.download()
        assertEquals(Download.Ready(server.bundleSha()), app.lobby.download)
        assertNull(app.state.value.error)
    }

    @Test
    fun `a bundle that is not the one the team races is refused and can be fetched again`() = runBlocking {
        // The map was republished (version 3) after the captain opened the race on version 2.
        server.team = server.newTeam(server.member("user-cap", "Cap", role = "captain", ready = true), activeRaceId = "race-1")
        server.race = server.newRace("team-1", version = 2)
        val app = signedIn()
        app.joinTeam("ABC234")
        app.download()
        assertEquals(Download.NotStarted, app.lobby.download)
        assertEquals("that is not the bundle this team will race; download it again", app.state.value.error)
        assertFalse(app.lobby.team!!.members.first { it.userId == "user-me" }.ready)
    }

    @Test
    fun `no connection is said plainly and nothing is lost`() = runBlocking {
        val app = signedIn()
        app.openMap(server.map)
        server.offline = true
        app.startSolo()
        assertEquals(Screen.MapDetail(server.map), app.state.value.screen)
        assertEquals("No connection. Check your signal and try again.", app.state.value.error)
        assertFalse(app.state.value.busy)

        server.offline = false
        app.startSolo()
        assertTrue(app.state.value.screen is Screen.Lobby)
        assertNull(app.state.value.error)
    }

    @Test
    fun `background polling failures stay silent`() = runBlocking {
        val app = signedIn()
        app.openMap(server.map)
        app.createTeam("The Testers")
        server.offline = true
        app.refreshLobby()
        assertNull(app.state.value.error)
        assertTrue(app.state.value.screen is Screen.Lobby)
    }

    @Test
    fun `a session the server no longer accepts returns to sign-in`() = runBlocking {
        val app = signedIn()
        val gone = Problem(title = "Unauthorized", status = 401, code = "unauthorized")
        server.refuse["GET /v1/maps"] = gone
        server.refuse["POST /v1/auth/refresh"] = gone
        app.loadCatalogue()
        assertEquals(Screen.SignIn, app.state.value.screen)
        assertEquals("Please sign in again.", app.state.value.error)
        assertNull(app.state.value.user)
    }

    @Test
    fun `leaving a team removes this player from it`() = runBlocking {
        server.team = server.newTeam(server.member("user-cap", "Cap", role = "captain"))
        val app = signedIn()
        app.joinTeam("ABC234")
        app.leave()
        assertTrue(server.log.contains("DELETE /v1/teams/team-1/members/user-me"))
        assertTrue(app.state.value.screen is Screen.Catalogue)
    }

    private suspend fun racing(): AppController {
        val app = signedIn()
        app.openMap(server.map)
        app.startSolo()
        app.download()
        app.start(here)
        return app
    }

    @Test
    fun `a race in play is picked up after a restart without the network`() = runBlocking {
        val before = racing().state.value.screen as Screen.Racing
        assertEquals(listOf("user-me"), before.users)

        server.offline = true
        server.log.clear()
        val app = controller()
        app.restore()
        assertEquals(before, app.state.value.screen)
        assertEquals("Me", app.state.value.user?.displayName)
        assertTrue(server.log.isEmpty())
    }

    @Test
    fun `closing a race that is over returns to the catalogue and forgets it`() = runBlocking {
        val app = racing()
        app.closeRace()
        assertEquals(Screen.Catalogue(listOf(server.map), loaded = true), app.state.value.screen)
        assertEquals(null, active.load())
        val again = controller()
        again.restore()
        assertTrue(again.state.value.screen is Screen.Catalogue)
    }

    @Test
    fun `giving up needs the server, and the race goes on without it`() = runBlocking {
        val app = racing()
        server.offline = true
        app.abandonRace()
        assertTrue(app.state.value.screen is Screen.Racing)
        assertEquals("No connection. Check your signal and try again.", app.state.value.error)
        assertNotNull(active.load())

        server.offline = false
        app.abandonRace()
        assertTrue(app.state.value.screen is Screen.Catalogue)
        assertTrue("POST /v1/races/race-1/abandon" in server.log)
        assertEquals(null, active.load())
    }

    @Test
    fun `the result opens once the server has the finish`() = runBlocking {
        val app = racing()
        app.showResult()
        assertTrue(app.state.value.screen is Screen.Racing)
        assertEquals("The server has not confirmed your finish yet. Try again in a moment.", app.state.value.error)

        server.race = server.race!!.copy(status = "finished", adjustedElapsedSeconds = 795)
        app.showResult()
        val results = app.state.value.screen as Screen.Results
        assertEquals(2, results.result.rank)
        assertEquals(795, results.result.race.adjustedElapsedSeconds)
        assertNull(app.state.value.error)
        // The race stays remembered until the racer leaves the result, so a killed app comes back to it.
        assertNotNull(active.load())

        app.closeRace()
        assertTrue(app.state.value.screen is Screen.Catalogue)
        assertNull(active.load())
    }

    @Test
    fun `the leaderboard opens from a result in the division it was raced in`() = runBlocking {
        val app = racing()
        server.race = server.race!!.copy(status = "finished")
        server.division = "team"
        app.showResult()
        val results = app.state.value.screen

        app.openLeaderboard()
        val board = app.state.value.screen as Screen.Leaderboard
        assertEquals("team", board.division)
        assertEquals("all_time", board.period)
        assertEquals("Fastest", board.board?.entries?.single()?.name)
        assertEquals(mapOf("version" to "3", "division" to "team", "period" to "all_time", "limit" to "50"), server.queries.last())

        app.showLeaderboard(period = "week")
        assertEquals("week", (app.state.value.screen as Screen.Leaderboard).board?.period)
        assertEquals("team", server.queries.last()["division"])

        app.closeLeaderboard()
        assertEquals(results, app.state.value.screen)
    }

    @Test
    fun `the leaderboard opens from a map, says when it cannot load, and goes back`() = runBlocking {
        val app = signedIn()
        app.openMap(server.map)
        server.offline = true
        app.openLeaderboard()
        val empty = app.state.value.screen as Screen.Leaderboard
        assertEquals("solo", empty.division)
        assertNull(empty.board)
        assertEquals("No connection. Check your signal and try again.", app.state.value.error)

        server.offline = false
        app.showLeaderboard(division = "team")
        assertEquals("team", (app.state.value.screen as Screen.Leaderboard).board?.division)
        assertNull(app.state.value.error)

        app.closeLeaderboard()
        assertEquals(Screen.MapDetail(server.map), app.state.value.screen)
    }
}
