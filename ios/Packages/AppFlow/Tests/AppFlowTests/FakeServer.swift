import CityRaceAPI
import Foundation
import OfflineStore
import RaceEngine

/// A small stand-in for the backend at the HTTP level, following the behaviour recorded from the real
/// one: a team race clears ready flags, ready needs the right bundle checksum, and a team race starts
/// only when everyone is ready.
actor FakeServer: HTTPTransport {
    struct Member {
        var id: String
        var name: String
        var role = "member"
        var ready = false
    }

    struct Offline: Error {}

    static let assets: [String: Data] = ["cover": Data("cover-bytes".utf8), "intro": Data("intro-audio".utf8)]

    var mapVersion = 3
    var members: [Member]?
    var teamStatus = "lobby"
    var activeRaceID: String?
    var raceStatus: String?
    var raceVersion = 3
    var raceStartedAt: String?
    var log: [String] = []
    /// The query of every leaderboard request, in order.
    var queries: [[String: String]] = []
    /// The division the result of the race is in.
    var division = "solo"
    /// Makes every request fail the way a tunnel does.
    var offline = false
    /// Answers the next request for this "METHOD /path" with this status and problem code instead.
    var refuse: [String: (Int, String)] = [:]
    /// Asset ids to serve with wrong bytes once.
    var corruptOnce: Set<String> = []

    func set(_ change: @Sendable (isolated FakeServer) -> Void) { change(self) }

    static func bundleSHA(_ version: Int) -> String { sha256Hex(Array("bundle-v\(version)".utf8)) }

    static let user = #"{"id":"user-me","display_name":"Me","roles":["player"],"created_at":"2026-12-08T12:00:00Z"}"#
    static let session =
        #"{"access_token":"access","access_token_expires_at":"2026-12-08T12:15:00Z","refresh_token":"refresh","user":\#(user)}"#

    private func mapJSON() -> String {
        #"{"map_id":"midtown","version":\#(mapVersion),"kind":"race","title":"Midtown to the Park","city":"New York City","#
            + #""route_mode":"linear","stop_count":4,"start":{"lat":40.75235,"lng":-73.97745}}"#
    }

    private func teamJSON() -> String {
        let list = (members ?? []).map {
            #"{"user_id":"\#($0.id)","display_name":"\#($0.name)","role":"\#($0.role)","ready":\#($0.ready),"#
                + #""joined_at":"2026-12-08T12:00:00Z"}"#
        }
        let race = activeRaceID.map { "\"\($0)\"" } ?? "null"
        return
            #"{"id":"team-1","map_id":"midtown","name":"The Testers","invite_code":"ABC234","status":"\#(teamStatus)","#
            + #""max_size":6,"members":[\#(list.joined(separator: ","))],"active_race_id":\#(race),"#
            + #""created_at":"2026-12-08T12:00:00Z"}"#
    }

    private func raceJSON(teamID: String?) -> String {
        let team = teamID.map { "\"\($0)\"" } ?? "null"
        let started = raceStartedAt.map { #","started_at":"\#($0)""# } ?? ""
        return #"{"id":"race-1","map_id":"midtown","map_version":\#(raceVersion),"map_title":"Midtown to the Park","#
            + #""team_id":\#(team),"status":"\#(raceStatus ?? "lobby")"\#(started),"participant_user_ids":["user-me"],"#
            + #""penalty_seconds":0,"bonus_seconds":0,"leaderboard_eligible":true,"#
            + #""stops":[{"stop_id":"stop-1","state":"visible"}]}"#
    }

    private func bundleJSON(version: Int) -> String {
        let assets = Self.assets.sorted { $0.key < $1.key }.map { id, bytes in
            #"{"id":"\#(id)","uri":"http://assets.test/\#(id)","bytes":\#(bytes.count),"#
                + #""sha256":"\#(sha256Hex(Array(bytes)))","required_offline":true}"#
        }
        return #"{"map_id":"midtown","version":\#(version),"bundle_sha256":"\#(Self.bundleSHA(version))","#
            + #""generated_at":"2026-12-08T11:00:00Z","assets_expire_at":"2026-12-09T11:00:00Z","#
            + #""document":{"stops":[]},"assets":[\#(assets.joined(separator: ","))]}"#
    }

    private func ok(_ json: String, status: Int = 200) -> HTTPResponse {
        HTTPResponse(status: status, body: Data(json.utf8))
    }

    private func problem(_ status: Int, _ code: String, _ detail: String) -> HTTPResponse {
        ok(#"{"title":"Problem","status":\#(status),"code":"\#(code)","detail":"\#(detail)"}"#, status: status)
    }

    func send(_ request: HTTPRequest) async throws -> HTTPResponse {
        if offline { throw Offline() }
        let path = request.url.path
        let key = "\(request.method) \(path)"
        log.append(key)
        if request.url.host == "assets.test" {
            let id = request.url.lastPathComponent
            if corruptOnce.remove(id) != nil { return HTTPResponse(status: 200, body: Data("garbage".utf8)) }
            return HTTPResponse(status: 200, body: Self.assets[id] ?? Data())
        }
        if let (status, code) = refuse.removeValue(forKey: key) { return problem(status, code, code) }
        let body = request.body.flatMap { try? JSONSerialization.jsonObject(with: $0) as? [String: Any] } ?? [:]
        switch key {
        case "POST /v1/auth/dev", "POST /v1/auth/google", "POST /v1/auth/apple":
            return ok(Self.session)
        case "POST /v1/auth/logout":
            return HTTPResponse(status: 204)
        case "GET /v1/maps":
            return ok(#"{"items":[\#(mapJSON())]}"#)
        case "GET /v1/maps/midtown":
            return ok(mapJSON())
        case "POST /v1/teams":
            members = [Member(id: "user-me", name: "Me", role: "captain")]
            return ok(teamJSON(), status: 201)
        case "POST /v1/teams/join":
            members?.append(Member(id: "user-me", name: "Me"))
            return ok(teamJSON())
        case "GET /v1/teams/team-1":
            return ok(teamJSON())
        case "PUT /v1/teams/team-1/ready":
            let wanted = Self.bundleSHA(raceStatus == nil ? mapVersion : raceVersion)
            guard body["bundle_sha256"] as? String == wanted else {
                return problem(409, "bundle_mismatch", "that is not the bundle this team will race; download it again")
            }
            members = members?.map { member in
                var member = member
                if member.id == "user-me" { member.ready = true }
                return member
            }
            return ok(teamJSON())
        case "DELETE /v1/teams/team-1/members/user-me":
            return HTTPResponse(status: 204)
        case "POST /v1/races":
            let teamID = body["team_id"] as? String
            if teamID != nil {
                // The real server clears every ready flag when a team race is created.
                members = members?.map { Member(id: $0.id, name: $0.name, role: $0.role, ready: false) }
                activeRaceID = "race-1"
            }
            raceStatus = "lobby"
            raceVersion = body["map_version"] as? Int ?? mapVersion
            return ok(raceJSON(teamID: teamID), status: 201)
        case "GET /v1/races/race-1":
            return ok(raceJSON(teamID: members == nil ? nil : "team-1"))
        case "POST /v1/races/race-1/start":
            if let waiting = members?.first(where: { !$0.ready }) {
                return problem(409, "members_not_ready", "\(waiting.name) has not downloaded this version yet")
            }
            raceStatus = "in_progress"
            raceStartedAt = "2026-12-08T12:01:00Z"
            return ok(raceJSON(teamID: members == nil ? nil : "team-1"))
        case "POST /v1/races/race-1/abandon":
            raceStatus = "abandoned"
            return ok(raceJSON(teamID: nil))
        case "GET /v1/races/race-1/result":
            guard raceStatus == "finished" else {
                return problem(409, "race_not_finished", "the race has not finished yet")
            }
            return ok(
                #"{"race":\#(raceJSON(teamID: nil)),"rank":2,"division":"\#(division)","#
                    + #""splits":[{"stop_id":"stop-1","elapsed_seconds":100,"split_seconds":100}]}"#)
        case "GET /v1/maps/midtown/leaderboard":
            var query: [String: String] = [:]
            for item in URLComponents(url: request.url, resolvingAgainstBaseURL: false)?.queryItems ?? [] {
                query[item.name] = item.value
            }
            queries.append(query)
            let row =
                #"{"rank":1,"race_id":"race-9","name":"Fastest","adjusted_elapsed_seconds":900,"#
                + #""finished_at":"2026-12-08T12:00:00Z"}"#
            return ok(
                #"{"map_id":"midtown","version":\#(query["version"] ?? "0"),"division":"\#(query["division"] ?? "")","#
                    + #""period":"\#(query["period"] ?? "")","total_entries":1,"entries":[\#(row)]}"#)
        default:
            if path.hasPrefix("/v1/maps/midtown/versions/"), let version = Int(request.url.pathComponents[5]) {
                return ok(bundleJSON(version: version))
            }
            return problem(404, "not_found", "no such route in the fake: \(key)")
        }
    }
}

/// Fetches assets through the same fake, the way the app fetches presigned URLs.
struct FakeAssets: AssetFetcher {
    let server: FakeServer

    func fetch(_ url: URL) async throws -> Data {
        try await server.send(HTTPRequest(method: "GET", url: url)).body
    }
}

/// A fresh directory under the system temp folder, removed when the test lets go of it.
final class TempDirectory: Sendable {
    let url: URL

    init() throws {
        url = FileManager.default.temporaryDirectory.appendingPathComponent("app-flow-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
    }

    deinit {
        try? FileManager.default.removeItem(at: url)
    }
}
