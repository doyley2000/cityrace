package app.cityrace.android.flow

import app.cityrace.api.AuthTokens
import app.cityrace.api.CityRaceJson
import app.cityrace.api.HttpRequest
import app.cityrace.api.HttpResponse
import app.cityrace.api.HttpTransport
import app.cityrace.api.LatLng
import app.cityrace.api.Leaderboard
import app.cityrace.api.LeaderboardEntry
import app.cityrace.api.MapCard
import app.cityrace.api.MapPage
import app.cityrace.api.Problem
import app.cityrace.api.Race
import app.cityrace.api.RaceResult
import app.cityrace.api.Split
import app.cityrace.api.StopProgress
import app.cityrace.api.Team
import app.cityrace.api.TeamMember
import app.cityrace.api.User
import app.cityrace.offline.BundleAsset
import app.cityrace.offline.BundleRecord
import app.cityrace.offline.BundleRecords
import app.cityrace.offline.sha256Hex
import java.io.IOException
import java.time.Instant
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

private val T0: Instant = Instant.parse("2026-12-08T12:00:00Z")

/**
 * A small stand-in for the backend at the HTTP level, following the behaviour recorded from the
 * real one: a team race clears ready flags, ready needs the right bundle checksum, and a team
 * race starts only when everyone is ready.
 */
class FakeServer : HttpTransport {
    val me = User(id = "user-me", displayName = "Me", roles = listOf("player"), createdAt = T0)
    val map =
        MapCard(
            mapId = "midtown",
            version = 3,
            kind = "race",
            title = "Midtown to the Park",
            city = "New York City",
            routeMode = "linear",
            stopCount = 4,
            start = LatLng(40.75235, -73.97745)
        )
    val assetBytes = mapOf("cover" to "cover-bytes".toByteArray(), "intro" to "intro-audio".toByteArray())
    var team: Team? = null
    var race: Race? = null
    val log = mutableListOf<String>()

    /** The query of every leaderboard request, in order. */
    val queries = mutableListOf<Map<String, String>>()

    /** The division the result of the race is in. */
    var division = "solo"

    /** Set to make every request fail the way a tunnel does. */
    var offline = false

    /** Answers the next request for this "METHOD /path" with a problem instead. */
    val refuse = mutableMapOf<String, Problem>()

    /** Asset ids to serve with wrong bytes once. */
    val corruptOnce = mutableSetOf<String>()

    val session: AuthTokens
        get() = AuthTokens("access", T0.plusSeconds(900), "refresh", me)

    fun bundleSha(version: Int = map.version) = sha256Hex("bundle-v$version".toByteArray())

    private fun bundleBody(version: Int): String {
        val assets =
            assetBytes.entries.joinToString(",") { (id, bytes) ->
                """{"id":"$id","uri":"http://assets.test/$id","bytes":${bytes.size},"sha256":"${sha256Hex(
                    bytes
                )}","required_offline":true}"""
            }
        return """{"map_id":"${map.mapId}","version":$version,"bundle_sha256":"${bundleSha(version)}",""" +
            """"generated_at":"2026-12-08T11:00:00Z","assets_expire_at":"2026-12-09T11:00:00Z",""" +
            """"document":{"stops":[]},"assets":[$assets]}"""
    }

    fun member(id: String, name: String, role: String = "member", ready: Boolean = false) =
        TeamMember(id, name, role = role, ready = ready, joinedAt = T0)

    fun newTeam(vararg members: TeamMember, activeRaceId: String? = null) = Team(
        id = "team-1",
        mapId = map.mapId,
        name = "The Testers",
        inviteCode = "ABC234",
        status = "lobby",
        maxSize = 6,
        members = members.toList(),
        activeRaceId = activeRaceId,
        createdAt = T0
    )

    fun newRace(teamId: String?, version: Int) = Race(
        id = "race-1",
        mapId = map.mapId,
        mapVersion = version,
        mapTitle = map.title,
        teamId = teamId,
        status = "lobby",
        participantUserIds = listOf(me.id),
        stops = listOf(StopProgress("stop-1", "visible"))
    )

    private inline fun <reified T> json(value: T, status: Int = 200) =
        HttpResponse(status, body = CityRaceJson.encodeToString(value).toByteArray())

    private fun problem(status: Int, code: String, detail: String) =
        json(Problem(title = "Problem", status = status, code = code, detail = detail), status)

    override suspend fun send(request: HttpRequest): HttpResponse {
        if (offline) throw IOException("no route to host")
        val path = request.url.substringAfter("://").substringAfter('/').substringBefore('?').let { "/$it" }
        val key = "${request.method} $path"
        log += key
        if (request.url.startsWith("http://assets.test/")) {
            val id = request.url.substringAfterLast('/')
            return HttpResponse(200, body = if (corruptOnce.remove(id)) "garbage".toByteArray() else assetBytes.getValue(id))
        }
        refuse.remove(key)?.let { return json(it, it.status) }
        val body = request.body?.toString(Charsets.UTF_8)?.takeIf { it.isNotEmpty() }?.let { Json.parseToJsonElement(it).jsonObject }
        return when {
            key == "POST /v1/auth/dev" || key == "POST /v1/auth/google" -> json(session)
            key == "POST /v1/auth/logout" -> HttpResponse(204)
            key == "GET /v1/maps" -> json(MapPage(listOf(map)))
            key == "GET /v1/maps/${map.mapId}" -> json(map)
            key.startsWith(
                "GET /v1/maps/${map.mapId}/versions/"
            ) -> HttpResponse(200, body = bundleBody(path.split('/')[5].toInt()).toByteArray())
            key == "POST /v1/teams" -> json(newTeam(member(me.id, me.displayName, role = "captain")).also { team = it }, 201)
            key == "POST /v1/teams/join" -> json(team!!.copy(members = team!!.members + member(me.id, me.displayName)).also { team = it })
            key == "GET /v1/teams/team-1" -> json(team!!)
            key == "PUT /v1/teams/team-1/ready" -> {
                val wanted = bundleSha(race?.mapVersion ?: map.version)
                if (body!!.getValue("bundle_sha256").jsonPrimitive.content != wanted) {
                    problem(409, "bundle_mismatch", "that is not the bundle this team will race; download it again")
                } else {
                    json(
                        team!!.copy(
                            members = team!!.members.map {
                                if (it.userId ==
                                    me.id
                                ) {
                                    it.copy(ready = true)
                                } else {
                                    it
                                }
                            }
                        ).also { team = it }
                    )
                }
            }
            key == "DELETE /v1/teams/team-1/members/${me.id}" -> HttpResponse(204)
            key == "POST /v1/races" -> {
                val teamId = body!!["team_id"]?.jsonPrimitive?.content
                // The real server clears every ready flag when a team race is created.
                if (teamId != null) team = team!!.copy(members = team!!.members.map { it.copy(ready = false) }, activeRaceId = "race-1")
                json(newRace(teamId, body.getValue("map_version").jsonPrimitive.content.toInt()).also { race = it }, 201)
            }
            key == "GET /v1/races/race-1" -> json(race!!)
            key == "POST /v1/races/race-1/start" ->
                if (team?.members?.all { it.ready } == false) {
                    problem(
                        409,
                        "members_not_ready",
                        "${team!!.members.first {
                            !it.ready
                        }.displayName} has not downloaded this version yet"
                    )
                } else {
                    json(race!!.copy(status = "in_progress", startedAt = T0.plusSeconds(60)).also { race = it })
                }
            key == "POST /v1/races/race-1/abandon" -> json(race!!.copy(status = "abandoned").also { race = it })
            key == "GET /v1/races/race-1/result" ->
                if (race?.status == "finished") {
                    json(RaceResult(race!!, rank = 2, division = division, splits = listOf(Split("stop-1", 100, 100))))
                } else {
                    problem(409, "race_not_finished", "the race has not finished yet")
                }
            key == "GET /v1/maps/${map.mapId}/leaderboard" -> {
                val query = request.url.substringAfter('?', "").split('&').filter { it.isNotEmpty() }.associate {
                    it.substringBefore('=') to it.substringAfter('=')
                }
                queries += query
                val row = LeaderboardEntry(1, "race-9", "Fastest", adjustedElapsedSeconds = 900, finishedAt = T0)
                json(
                    Leaderboard(
                        mapId = map.mapId,
                        version = query.getValue("version").toInt(),
                        division = query.getValue("division"),
                        period = query.getValue("period"),
                        totalEntries = 1,
                        entries = listOf(row)
                    )
                )
            }
            else -> problem(404, "not_found", "no such route in the fake: $key")
        }
    }
}

/** [BundleRecords] in memory, as the Room one behaves. */
class MemoryBundleRecords : BundleRecords {
    private val records = mutableMapOf<Pair<String, Int>, Pair<BundleRecord, List<BundleAsset>>>()

    override suspend fun replace(record: BundleRecord, assets: List<BundleAsset>) {
        records[record.mapId to record.version] = record to assets
    }

    override suspend fun find(mapId: String, version: Int): BundleRecord? = records[mapId to version]?.first

    override suspend fun assets(mapId: String, version: Int): List<BundleAsset> = records[mapId to version]?.second.orEmpty()

    override suspend fun delete(mapId: String, version: Int) {
        records.remove(mapId to version)
    }

    override suspend fun allSha256(): Set<String> = records.values.flatMap { it.second }.map { it.sha256 }.toSet()
}
