package app.cityrace.api

import java.time.Instant
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class CityRaceApiTest {
    private val session: AuthTokens = CityRaceJson.decodeFromString(Fixtures.text("auth"))

    /** A moment at which the recorded access token is still good for ten minutes. */
    private val early: Instant = session.accessTokenExpiresAt.minusSeconds(600)

    private fun api(transport: HttpTransport, store: TokenStore = MemoryTokenStore(session), now: Instant = early) =
        CityRaceApi(transport, "http://api.test/", store, now = { now })

    private fun problem(status: Int, code: String) =
        HttpResponse(status, body = """{"type":"about:blank","title":"x","status":$status,"code":"$code"}""".toByteArray())

    @Test
    fun `signing in saves the session and sends no token`() = runBlocking {
        val store = MemoryTokenStore()
        val transport = ScriptedTransport { ScriptedTransport.ok("auth") }
        val tokens = api(transport, store).signInDev("racer.five@example.com", "Racer One")

        assertEquals(tokens, store.load())
        val request = transport.requests.single()
        assertEquals("POST", request.method)
        assertEquals("http://api.test/v1/auth/dev", request.url)
        assertNull(request.headers["Authorization"])
        assertEquals("""{"email":"racer.five@example.com","display_name":"Racer One"}""", request.bodyText)
    }

    @Test
    fun `sign in with Google and Apple send what the contract names`() = runBlocking {
        val transport = ScriptedTransport { ScriptedTransport.ok("auth") }
        val api = api(transport, MemoryTokenStore())
        val device = DeviceInfo(deviceId = "0193a5b0-0000-7000-8000-00000000d0d0", platform = "android", appVersion = "1.0")
        api.signInWithGoogle("google-id-token", nonce = "n1", device = device)
        api.signInWithApple("apple-identity-token", nonce = "n2", fullName = "Racer One")

        val google = Json.parseToJsonElement(transport.requests[0].bodyText).jsonObject
        assertEquals("/v1/auth/google", transport.requests[0].path)
        assertEquals("google-id-token", google.getValue("id_token").jsonPrimitive.content)
        assertEquals("android", google.getValue("device").jsonObject.getValue("platform").jsonPrimitive.content)
        val apple = Json.parseToJsonElement(transport.requests[1].bodyText).jsonObject
        assertEquals("/v1/auth/apple", transport.requests[1].path)
        assertEquals(setOf("identity_token", "nonce", "full_name"), apple.keys)
    }

    @Test
    fun `requests carry the access token and decode the answer`() = runBlocking {
        val transport = ScriptedTransport { ScriptedTransport.ok("maps") }
        val page = api(transport).maps(near = LatLng(40.7527, -73.9772), city = "New York City", limit = 1)

        assertEquals("fixture-open-all-hours", page.items.single().mapId)
        val request = transport.requests.single()
        assertEquals("Bearer fixture-access-token-1", request.headers["Authorization"])
        assertEquals("http://api.test/v1/maps?near=40.7527%2C-73.9772&city=New+York+City&limit=1", request.url)
    }

    @Test
    fun `a request without a session never reaches the network`() {
        val transport = ScriptedTransport { error("no request expected") }
        assertThrows(SignedOutException::class.java) { runBlocking { api(transport, MemoryTokenStore()).me() } }
        assertTrue(transport.requests.isEmpty())
    }

    @Test
    fun `a problem becomes an ApiException with its code`() {
        val transport = ScriptedTransport { ScriptedTransport.ok("start-409", status = 409) }
        val fix = Fix(40.75236, -73.97744, 8.0, early)
        val error = assertThrows(ApiException::class.java) { runBlocking { api(transport).startRace("race-1", fix) } }
        assertEquals("members_not_ready", error.problem.code)
        assertEquals(409, error.problem.status)
        assertFalse(error.retryable)
        assertTrue(transport.requests.single().bodyText.startsWith("""{"location":{"lat":40.75236,"""))
    }

    @Test
    fun `server trouble and non-JSON answers are retryable problems`() {
        val transport = ScriptedTransport { HttpResponse(503, body = "<html>bad gateway</html>".toByteArray()) }
        val error = assertThrows(ApiException::class.java) { runBlocking { api(transport).me() } }
        assertEquals("http_503", error.problem.code)
        assertTrue(error.retryable)
    }

    @Test
    fun `an expiring token is renewed before the request`() = runBlocking {
        val store = MemoryTokenStore(session)
        val transport =
            ScriptedTransport { request ->
                if (request.path == "/v1/auth/refresh") ScriptedTransport.ok("refresh") else ScriptedTransport.ok("me-patched")
            }
        val almostExpired = session.accessTokenExpiresAt.minusSeconds(10)
        api(transport, store, now = almostExpired).me()

        assertEquals(listOf("/v1/auth/refresh", "/v1/me"), transport.requests.map { it.path })
        assertEquals("""{"refresh_token":"fixture-refresh-token-1"}""", transport.requests[0].bodyText)
        assertEquals("Bearer fixture-access-token-2", transport.requests[1].headers["Authorization"])
        assertEquals("fixture-refresh-token-2", store.load()!!.refreshToken)
    }

    @Test
    fun `a 401 renews the session once and repeats the request`() = runBlocking {
        val transport =
            ScriptedTransport { request ->
                when {
                    request.path == "/v1/auth/refresh" -> ScriptedTransport.ok("refresh")
                    request.headers["Authorization"] == "Bearer fixture-access-token-1" -> ScriptedTransport.ok(
                        "unauthorized-401",
                        status = 401
                    )
                    else -> ScriptedTransport.ok("leaderboard")
                }
            }
        val board = api(transport).leaderboard("fixture-open-all-hours", division = "team", aroundMe = true)

        assertEquals(1, board.me!!.rank)
        assertEquals(
            listOf(
                "/v1/maps/fixture-open-all-hours/leaderboard?division=team&around_me=true",
                "/v1/auth/refresh",
                "/v1/maps/fixture-open-all-hours/leaderboard?division=team&around_me=true"
            ),
            transport.requests.map { it.path }
        )
    }

    @Test
    fun `concurrent requests renew the session only once`() = runBlocking {
        val transport =
            ScriptedTransport { request ->
                if (request.path == "/v1/auth/refresh") {
                    delay(50)
                    ScriptedTransport.ok("refresh")
                } else {
                    ScriptedTransport.ok("me-patched")
                }
            }
        val api = api(transport, now = session.accessTokenExpiresAt)
        List(8) { async { api.me() } }.awaitAll()

        assertEquals(1, transport.requests.count { it.path == "/v1/auth/refresh" })
        assertEquals(8, transport.requests.count { it.headers["Authorization"] == "Bearer fixture-access-token-2" })
    }

    @Test
    fun `a refused refresh signs the player out`() {
        val store = MemoryTokenStore(session)
        val transport = ScriptedTransport { ScriptedTransport.ok("unauthorized-401", status = 401) }
        assertThrows(SignedOutException::class.java) { runBlocking { api(transport, store).me() } }
        assertNull(runBlocking { store.load() })
        assertEquals(listOf("/v1/me", "/v1/auth/refresh"), transport.requests.map { it.path })
    }

    @Test
    fun `a refresh that fails for server trouble keeps the session`() {
        val store = MemoryTokenStore(session)
        val transport = ScriptedTransport { request ->
            if (request.path ==
                "/v1/auth/refresh"
            ) {
                problem(503, "unavailable")
            } else {
                problem(401, "unauthorized")
            }
        }
        val error = assertThrows(ApiException::class.java) { runBlocking { api(transport, store).me() } }
        assertTrue(error.retryable)
        assertEquals(session, runBlocking { store.load() })
    }

    @Test
    fun `bundle download returns the exact body and its etag`() = runBlocking {
        val transport = ScriptedTransport { ScriptedTransport.ok("bundle", headers = mapOf("etag" to "\"abc\"")) }
        val download = api(transport).bundle("fixture-open-all-hours", 1)!!

        assertEquals(Fixtures.text("bundle"), download.body)
        assertEquals("\"abc\"", download.etag)
        assertEquals(1, download.bundle.version)
        assertEquals("/v1/maps/fixture-open-all-hours/versions/1/bundle", transport.requests.single().path)
        assertNull(transport.requests.single().headers["If-None-Match"])
    }

    @Test
    fun `an unchanged bundle is not downloaded again`() = runBlocking {
        val transport = ScriptedTransport { HttpResponse(304) }
        assertNull(api(transport).bundle("fixture-open-all-hours", 1, etag = "\"abc\""))
        assertEquals("\"abc\"", transport.requests.single().headers["If-None-Match"])
    }

    @Test
    fun `sync passes the outbox batch through untouched`() = runBlocking {
        val transport = ScriptedTransport { ScriptedTransport.ok("sync") }
        val body = Fixtures.text("sync-request")
        val answer = api(transport).sync("race-1", body)

        assertEquals(Fixtures.text("sync"), answer)
        assertEquals("POST", transport.requests.single().method)
        assertEquals("/v1/races/race-1/sync", transport.requests.single().path)
        assertEquals(body, transport.requests.single().bodyText)
        assertEquals("application/json", transport.requests.single().headers["Content-Type"])
    }

    @Test
    fun `team and race calls use the contract's paths and bodies`() = runBlocking {
        val transport =
            ScriptedTransport { request ->
                when {
                    request.path.startsWith("/v1/teams") && request.method == "DELETE" -> HttpResponse(204)
                    request.path.startsWith("/v1/teams") -> ScriptedTransport.ok("team-ready")
                    request.path == "/v1/realtime/tickets" -> ScriptedTransport.ok("ticket", status = 201)
                    request.path.endsWith("/result") -> ScriptedTransport.ok("result")
                    request.path.endsWith("/abandon") -> ScriptedTransport.ok("race-abandoned")
                    else -> ScriptedTransport.ok("race-lobby", status = 201)
                }
            }
        val api = api(transport)
        api.createTeam("fixture-open-all-hours", "The Fixtures")
        api.joinTeam("ME7YYN")
        api.setReady("team-1", true, "ab".repeat(32))
        api.rotateInviteCode("team-1")
        api.removeMember("team-1", "user 2")
        api.createRace("fixture-open-all-hours", 1, teamId = "team-1")
        api.createRace("fixture-open-all-hours", 1)
        api.abandonRace("race-1")
        api.result("race-1")
        api.realtimeTicket("race-1")

        assertEquals(
            listOf(
                "POST /v1/teams {\"map_id\":\"fixture-open-all-hours\",\"name\":\"The Fixtures\"}",
                "POST /v1/teams/join {\"invite_code\":\"ME7YYN\"}",
                "PUT /v1/teams/team-1/ready {\"ready\":true,\"bundle_sha256\":\"${"ab".repeat(32)}\"}",
                "POST /v1/teams/team-1/invite-code ",
                "DELETE /v1/teams/team-1/members/user%202 ",
                "POST /v1/races {\"map_id\":\"fixture-open-all-hours\",\"map_version\":1,\"team_id\":\"team-1\"}",
                "POST /v1/races {\"map_id\":\"fixture-open-all-hours\",\"map_version\":1}",
                "POST /v1/races/race-1/abandon ",
                "GET /v1/races/race-1/result ",
                "POST /v1/realtime/tickets {\"race_id\":\"race-1\"}"
            ),
            transport.requests.map { "${it.method} ${it.path} ${it.bodyText}" }
        )
    }

    @Test
    fun `updating the profile refreshes the saved user and signing out forgets the session`() = runBlocking {
        val store = MemoryTokenStore(session)
        val transport = ScriptedTransport { request ->
            if (request.method ==
                "PATCH"
            ) {
                ScriptedTransport.ok("me-patched")
            } else {
                HttpResponse(204)
            }
        }
        val api = api(transport, store)

        assertEquals("Racer 1", api.updateMe(displayName = "Racer 1", avatarColor = "#3366CC").displayName)
        assertEquals("Racer 1", api.session()!!.displayName)
        api.signOut()
        assertNull(store.load())
        assertEquals("""{"refresh_token":"fixture-refresh-token-1"}""", transport.requests.last().bodyText)
    }
}
