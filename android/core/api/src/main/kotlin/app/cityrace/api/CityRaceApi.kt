package app.cityrace.api

import java.net.URLEncoder
import java.time.Instant
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put

/**
 * Client for the player half of `contracts/api.yaml` (`/v1`). It attaches the access token, renews
 * it shortly before it expires or when the server answers 401, and turns every non-2xx answer into
 * an [ApiException] carrying the RFC 9457 problem. `IOException` means the request never got an answer.
 */
class CityRaceApi(
    private val transport: HttpTransport,
    /** For example `https://api.cityrace.app`; the `/v1` prefix is added here. */
    baseUrl: String,
    private val tokens: TokenStore,
    private val now: () -> Instant = Instant::now
) {
    private val base = baseUrl.trimEnd('/')
    private val refreshing = Mutex()

    // --- Session -------------------------------------------------------------------------------

    suspend fun signInWithGoogle(idToken: String, nonce: String? = null, device: DeviceInfo? = null): AuthTokens =
        signIn("/v1/auth/google") {
            put("id_token", idToken)
            nonce?.let { put("nonce", it) }
            device(device)
        }

    suspend fun signInWithApple(
        identityToken: String,
        nonce: String,
        authorizationCode: String? = null,
        fullName: String? = null,
        device: DeviceInfo? = null
    ): AuthTokens = signIn("/v1/auth/apple") {
        put("identity_token", identityToken)
        put("nonce", nonce)
        authorizationCode?.let { put("authorization_code", it) }
        fullName?.let { put("full_name", it) }
        device(device)
    }

    /** Development servers only (`AUTH_DEV_LOGIN_ENABLED`); production answers 404. */
    suspend fun signInDev(email: String, displayName: String? = null): AuthTokens = signIn("/v1/auth/dev") {
        put("email", email)
        displayName?.let { put("display_name", it) }
    }

    /** The signed-in user as last saved, without a request. Null when signed out. */
    suspend fun session(): User? = tokens.load()?.user

    /** Ends the session on the server (best effort) and forgets it here. */
    suspend fun signOut() {
        val current = tokens.load() ?: return
        try {
            send(
                "POST",
                "/v1/auth/logout",
                body = buildJsonObject {
                    put("refresh_token", current.refreshToken)
                },
                token = current.accessToken
            )
        } catch (_: ApiException) {
            // The session is gone either way.
        } finally {
            tokens.save(null)
        }
    }

    suspend fun me(): User = authorized("GET", "/v1/me", User.serializer())

    suspend fun updateMe(displayName: String? = null, avatarColor: String? = null): User {
        val body =
            buildJsonObject {
                displayName?.let { put("display_name", it) }
                avatarColor?.let { put("avatar_color", it) }
            }
        val user = authorized("PATCH", "/v1/me", User.serializer(), body = body)
        tokens.load()?.let { tokens.save(it.copy(user = user)) }
        return user
    }

    /** Asks for the account to be deleted (leaderboard rows are anonymised) and signs out. */
    suspend fun deleteAccount() {
        authorizedRaw("DELETE", "/v1/me")
        tokens.save(null)
    }

    // --- Catalogue and bundles -----------------------------------------------------------------

    suspend fun maps(near: LatLng? = null, city: String? = null, cursor: String? = null, limit: Int? = null): MapPage = authorized(
        "GET",
        "/v1/maps",
        MapPage.serializer(),
        query = listOf("near" to near?.let { "${it.lat},${it.lng}" }, "city" to city, "cursor" to cursor, "limit" to limit?.toString())
    )

    suspend fun map(mapId: String): MapCard = authorized("GET", "/v1/maps/${seg(mapId)}", MapCard.serializer())

    /** Downloads a bundle, or returns null when the copy named by [etag] is still current (304). */
    suspend fun bundle(mapId: String, version: Int, etag: String? = null): BundleDownload? {
        val response =
            authorizedRaw(
                "GET",
                "/v1/maps/${seg(mapId)}/versions/$version/bundle",
                headers = if (etag == null) emptyMap() else mapOf("If-None-Match" to etag),
                accept = setOf(304)
            )
        if (response.status == 304) return null
        return BundleDownload(response.text, response.headers["etag"], decode(RaceBundle.serializer(), response))
    }

    // --- Teams ---------------------------------------------------------------------------------

    suspend fun createTeam(mapId: String, name: String): Team = authorized(
        "POST",
        "/v1/teams",
        Team.serializer(),
        body =
        buildJsonObject {
            put("map_id", mapId)
            put("name", name)
        }
    )

    suspend fun joinTeam(inviteCode: String): Team =
        authorized("POST", "/v1/teams/join", Team.serializer(), body = buildJsonObject { put("invite_code", inviteCode) })

    suspend fun team(teamId: String): Team = authorized("GET", "/v1/teams/${seg(teamId)}", Team.serializer())

    suspend fun rotateInviteCode(teamId: String): Team = authorized("POST", "/v1/teams/${seg(teamId)}/invite-code", Team.serializer())

    /** Removes a member (captain only) or leaves the team (yourself). */
    suspend fun removeMember(teamId: String, userId: String) {
        authorizedRaw("DELETE", "/v1/teams/${seg(teamId)}/members/${seg(userId)}")
    }

    /**
     * Marks this player ready once the bundle is downloaded and verified. Creating a team race
     * clears everyone's ready flag, so call this after the race exists.
     */
    suspend fun setReady(teamId: String, ready: Boolean, bundleSha256: String): Team = authorized(
        "PUT",
        "/v1/teams/${seg(teamId)}/ready",
        Team.serializer(),
        body =
        buildJsonObject {
            put("ready", ready)
            put("bundle_sha256", bundleSha256)
        }
    )

    // --- Races ---------------------------------------------------------------------------------

    suspend fun createRace(mapId: String, mapVersion: Int, teamId: String? = null): Race = authorized(
        "POST",
        "/v1/races",
        Race.serializer(),
        body =
        buildJsonObject {
            put("map_id", mapId)
            put("map_version", mapVersion)
            teamId?.let { put("team_id", it) }
        }
    )

    suspend fun race(raceId: String): Race = authorized("GET", "/v1/races/${seg(raceId)}", Race.serializer())

    /** The race exactly as the server sent it (a `Race` JSON object), for the offline engine to reconcile from. */
    suspend fun raceSnapshot(raceId: String): String = authorizedRaw("GET", "/v1/races/${seg(raceId)}").text

    /** Starts the clock. The server stamps `started_at` (CLAUDE.md §4) and checks the start area and team readiness. */
    suspend fun startRace(raceId: String, location: Fix): Race = authorized(
        "POST",
        "/v1/races/${seg(raceId)}/start",
        Race.serializer(),
        body = buildJsonObject { put("location", CityRaceJson.encodeToJsonElement(location)) }
    )

    suspend fun abandonRace(raceId: String): Race = authorized("POST", "/v1/races/${seg(raceId)}/abandon", Race.serializer())

    suspend fun result(raceId: String): RaceResult = authorized("GET", "/v1/races/${seg(raceId)}/result", RaceResult.serializer())

    /**
     * Uploads one outbox batch: [body] is a `SyncRequest` built by the offline store, the return
     * value is the `SyncResponse` body. Idempotent by `event_id`, so sending a batch twice is safe.
     */
    suspend fun sync(raceId: String, body: String): String = authorizedRaw("POST", "/v1/races/${seg(raceId)}/sync", bodyText = body).text

    /**
     * Asks where to upload a photo taken during a race. [mediaId] is made up by the app when the
     * photo is taken, so asking twice for the same photo is safe. PUT the file to the slot's URL
     * with exactly the slot's headers.
     */
    suspend fun createMediaUpload(
        raceId: String,
        mediaId: String,
        kind: String,
        mimeType: String,
        bytes: Long,
        capturedAt: Timestamp,
        sha256: String? = null,
        stopId: String? = null
    ): UploadSlot = authorized(
        "POST",
        "/v1/races/${seg(raceId)}/media",
        UploadSlot.serializer(),
        body =
        buildJsonObject {
            put("media_id", mediaId)
            put("kind", kind)
            put("mime_type", mimeType)
            put("bytes", bytes)
            put("captured_at", CityRaceJson.encodeToJsonElement(InstantSerializer, capturedAt))
            sha256?.let { put("sha256", it) }
            stopId?.let { put("stop_id", it) }
        }
    )

    suspend fun leaderboard(
        mapId: String,
        version: Int? = null,
        division: String? = null,
        period: String? = null,
        aroundMe: Boolean? = null,
        cursor: String? = null,
        limit: Int? = null
    ): Leaderboard = authorized(
        "GET",
        "/v1/maps/${seg(mapId)}/leaderboard",
        Leaderboard.serializer(),
        query =
        listOf(
            "version" to version?.toString(),
            "division" to division,
            "period" to period,
            "around_me" to aroundMe?.toString(),
            "cursor" to cursor,
            "limit" to limit?.toString()
        )
    )

    /** A single-use ticket for the team's live socket. Realtime is best-effort; nothing durable depends on it. */
    suspend fun realtimeTicket(raceId: String): RealtimeTicket =
        authorized("POST", "/v1/realtime/tickets", RealtimeTicket.serializer(), body = buildJsonObject { put("race_id", raceId) })

    // --- Plumbing ------------------------------------------------------------------------------

    private fun JsonObjectBuilder.device(device: DeviceInfo?) {
        device?.let { put("device", CityRaceJson.encodeToJsonElement(it)) }
    }

    private suspend fun signIn(path: String, body: JsonObjectBuilder.() -> Unit): AuthTokens {
        val session = decode(AuthTokens.serializer(), send("POST", path, body = buildJsonObject(body)))
        tokens.save(session)
        return session
    }

    private suspend fun <T> authorized(
        method: String,
        path: String,
        serializer: KSerializer<T>,
        query: List<Pair<String, String?>> = emptyList(),
        body: JsonObject? = null
    ): T = decode(serializer, authorizedRaw(method, path, query, bodyText = body?.toString()))

    private suspend fun authorizedRaw(
        method: String,
        path: String,
        query: List<Pair<String, String?>> = emptyList(),
        bodyText: String? = null,
        headers: Map<String, String> = emptyMap(),
        accept: Set<Int> = emptySet()
    ): HttpResponse {
        var session = tokens.load() ?: throw SignedOutException()
        if (!session.accessTokenExpiresAt.isAfter(now().plusSeconds(EXPIRY_MARGIN_SECONDS))) session = refresh(session)
        return try {
            send(method, path, query, bodyText, headers, session.accessToken, accept)
        } catch (e: ApiException) {
            if (e.problem.status != 401) throw e
            // The server knows better than our clock: renew once and try again.
            send(method, path, query, bodyText, headers, refresh(session).accessToken, accept)
        }
    }

    /** Renews the session. Refresh tokens rotate and reuse is treated as theft, so only one caller renews at a time. */
    private suspend fun refresh(stale: AuthTokens): AuthTokens = refreshing.withLock {
        val current = tokens.load() ?: throw SignedOutException()
        if (current.refreshToken != stale.refreshToken) return@withLock current // someone else already renewed
        try {
            val body = buildJsonObject { put("refresh_token", current.refreshToken) }
            decode(AuthTokens.serializer(), send("POST", "/v1/auth/refresh", body = body)).also { tokens.save(it) }
        } catch (e: ApiException) {
            if (e.retryable) throw e
            tokens.save(null)
            throw SignedOutException()
        }
    }

    private suspend fun send(
        method: String,
        path: String,
        query: List<Pair<String, String?>> = emptyList(),
        body: JsonObject? = null,
        token: String? = null
    ): HttpResponse = send(method, path, query, body?.toString(), emptyMap(), token, emptySet())

    private suspend fun send(
        method: String,
        path: String,
        query: List<Pair<String, String?>>,
        bodyText: String?,
        headers: Map<String, String>,
        token: String?,
        accept: Set<Int>
    ): HttpResponse {
        val all = LinkedHashMap<String, String>()
        all["Accept"] = "application/json"
        if (bodyText != null) all["Content-Type"] = "application/json"
        if (token != null) all["Authorization"] = "Bearer $token"
        all.putAll(headers)
        val pairs = query.filter { it.second != null }
        val url = base + path + if (pairs.isEmpty()) "" else pairs.joinToString("&", "?") { "${it.first}=${enc(it.second!!)}" }
        val response = transport.send(HttpRequest(method, url, all, bodyText?.toByteArray()))
        if (response.status in 200..299 || response.status in accept) return response
        throw ApiException(problem(response))
    }

    private fun problem(response: HttpResponse): Problem = try {
        CityRaceJson.decodeFromString(Problem.serializer(), response.text)
    } catch (_: SerializationException) {
        // A proxy or load balancer answered instead of the API.
        Problem(title = "HTTP ${response.status}", status = response.status, code = "http_${response.status}")
    } catch (_: IllegalArgumentException) {
        Problem(title = "HTTP ${response.status}", status = response.status, code = "http_${response.status}")
    }

    private fun <T> decode(serializer: KSerializer<T>, response: HttpResponse): T = try {
        CityRaceJson.decodeFromString(serializer, response.text)
    } catch (e: SerializationException) {
        throw ApiException(
            Problem(title = "Unreadable response", status = response.status, code = "unreadable_response", detail = e.message)
        )
    }

    private fun seg(value: String): String = enc(value).replace("+", "%20")

    private fun enc(value: String): String = URLEncoder.encode(value, "UTF-8")

    private companion object {
        /** Renew this long before the access token expires, so a request in flight does not race the expiry. */
        const val EXPIRY_MARGIN_SECONDS = 30L
    }
}
