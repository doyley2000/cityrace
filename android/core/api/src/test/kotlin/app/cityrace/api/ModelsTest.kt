package app.cityrace.api

import java.time.Instant
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class ModelsTest {
    private inline fun <reified T> decode(fixture: String): T = CityRaceJson.decodeFromString(Fixtures.text(fixture))

    @Test
    fun `decodes a session`() {
        val session = decode<AuthTokens>("auth")
        assertEquals("fixture-access-token-1", session.accessToken)
        assertEquals("Racer One", session.user.displayName)
        assertEquals(listOf("player"), session.user.roles)
        assertTrue(session.isNewUser)
        assertEquals(15 * 60L, session.accessTokenExpiresAt.epochSecond - session.user.createdAt.epochSecond)
    }

    @Test
    fun `decodes the catalogue`() {
        val page = decode<MapPage>("maps")
        val card = page.items.single()
        assertEquals("fixture-open-all-hours", card.mapId)
        assertEquals("linear", card.routeMode)
        assertEquals(4, card.stopCount)
        assertEquals(40.75235, card.start.lat)
        assertNotNull(card.distanceM)
        assertTrue(card.coverUrl!!.startsWith("http"))
    }

    @Test
    fun `decodes a bundle and keeps the document as it came`() {
        val bundle = decode<RaceBundle>("bundle")
        assertEquals(64, bundle.bundleSha256.length)
        assertEquals(4, bundle.document.getValue("stops").jsonArray.size)
        assertTrue(bundle.assets.isNotEmpty())
        assertTrue(bundle.assets.all { it.sha256.length == 64 && it.bytes > 0 })
        assertTrue(bundle.assetsExpireAt.isAfter(bundle.generatedAt))
        // Answers never ship in plaintext (CLAUDE.md §4).
        val answers = bundle.document.getValue("stops").jsonArray.mapNotNull { it.jsonObject.getValue("challenge").jsonObject["answer"] }
        assertTrue(answers.isNotEmpty())
        assertTrue(answers.none { "accepted_answers" in it.jsonObject })
    }

    @Test
    fun `decodes a team in the lobby`() {
        val team = decode<Team>("team-ready")
        assertEquals("lobby", team.status)
        assertEquals(6, team.inviteCode.length)
        val captain = team.members.single()
        assertEquals("captain", captain.role)
        assertTrue(captain.ready)
        assertEquals("#3366CC", captain.avatarColor)
        // The team was marked ready after its race was created, so the open race is named.
        assertEquals(36, team.activeRaceId!!.length)
    }

    @Test
    fun `decodes a race in the lobby and after the start`() {
        val lobby = decode<Race>("race-lobby")
        assertEquals("lobby", lobby.status)
        assertNull(lobby.startedAt)
        assertEquals(listOf("visible", "locked", "locked", "locked"), lobby.stops.map { it.state })

        val started = decode<Race>("race-started")
        assertEquals("in_progress", started.status)
        assertEquals(4 * 3600L, started.timeLimitAt!!.epochSecond - started.startedAt!!.epochSecond)
        assertTrue(started.penalties.isEmpty())
    }

    @Test
    fun `decodes the finished race with its penalties and splits`() {
        val result = decode<RaceResult>("result")
        val race = result.race
        assertEquals("finished", race.status)
        assertEquals(750, race.penaltySeconds)
        assertEquals(race.rawElapsedSeconds!! + race.penaltySeconds - race.bonusSeconds, race.adjustedElapsedSeconds)
        assertEquals(listOf("completed", "completed", "skipped", "completed"), race.stops.map { it.state })
        assertEquals(listOf("wrong_answer", "hint", "skip"), race.penalties.map { it.reason })
        assertEquals(listOf(30, 120, 600), race.penalties.map { it.seconds })
        assertEquals("geofence", race.stops.first().unlockMethod)
        assertEquals(race.participantUserIds, race.stops.first().checkinSatisfiedUserIds)
        assertEquals(1, result.rank)
        assertEquals("team", result.division)
        assertEquals(listOf("grand-central-clock", "nypl-lions", "bethesda-angel"), result.splits.map { it.stopId })
        assertEquals(result.splits.last().elapsedSeconds, race.rawElapsedSeconds)
    }

    @Test
    fun `decodes an abandoned race as ineligible`() {
        val race = decode<Race>("race-abandoned")
        assertEquals("abandoned", race.status)
        assertFalse(race.leaderboardEligible)
        assertEquals("abandoned", race.ineligibleReason)
        assertNull(race.teamId)
    }

    @Test
    fun `decodes the leaderboard with my own row`() {
        val board = decode<Leaderboard>("leaderboard")
        assertEquals(1, board.totalEntries)
        assertEquals("The Fixtures", board.entries.single().name)
        assertEquals(board.entries.single(), board.me)
        assertEquals(795, board.me!!.adjustedElapsedSeconds)
        assertNull(board.nextCursor)
    }

    @Test
    fun `decodes a realtime ticket`() {
        val ticket = decode<RealtimeTicket>("ticket")
        assertTrue(ticket.url.startsWith("ws"))
        assertTrue(ticket.expiresAt.isAfter(Instant.parse("2026-01-01T00:00:00Z")))
    }

    @Test
    fun `writes a fix the way the API takes it`() {
        val fix = Fix(lat = 40.75, lng = -73.97, accuracyM = 8.0, capturedAt = Instant.parse("2026-12-08T07:50:58Z"))
        assertEquals(
            """{"lat":40.75,"lng":-73.97,"accuracy_m":8.0,"captured_at":"2026-12-08T07:50:58Z"}""",
            CityRaceJson.encodeToString(Fix.serializer(), fix)
        )
    }
}
