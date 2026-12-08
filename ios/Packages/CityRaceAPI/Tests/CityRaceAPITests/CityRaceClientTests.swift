import Foundation
import Testing

@testable import CityRaceAPI

private func recordedSession() throws -> AuthTokens { try Fixtures.decode(AuthTokens.self, "auth") }

/// A client whose clock stands `beforeExpiry` seconds before the recorded access token runs out.
private func makeClient(
    _ transport: ScriptedTransport,
    store: InMemoryTokenStore,
    beforeExpiry: TimeInterval = 600
) throws -> CityRaceClient {
    let now = try recordedSession().accessTokenExpiresAt.addingTimeInterval(-beforeExpiry)
    return CityRaceClient(
        transport: transport, baseURL: URL(string: "http://api.test/")!, tokens: store, now: { now })
}

private func problem(_ status: Int, _ code: String) -> HTTPResponse {
    HTTPResponse(status: status, body: Data(#"{"title":"x","status":\#(status),"code":"\#(code)"}"#.utf8))
}

@Test func signingInSavesTheSessionAndSendsNoToken() async throws {
    let store = InMemoryTokenStore()
    let transport = ScriptedTransport { _ in Fixtures.response("auth") }
    let tokens = try await makeClient(transport, store: store).signInDev(
        email: "racer.five@example.com", displayName: "Racer One")

    #expect(await store.load() == tokens)
    let requests = await transport.requests
    #expect(requests.count == 1)
    #expect(requests[0].method == "POST")
    #expect(requests[0].url.absoluteString == "http://api.test/v1/auth/dev")
    #expect(requests[0].headers["Authorization"] == nil)
    #expect(requests[0].bodyText == #"{"display_name":"Racer One","email":"racer.five@example.com"}"#)
}

@Test func signInWithAppleAndGoogleSendWhatTheContractNames() async throws {
    let transport = ScriptedTransport { _ in Fixtures.response("auth") }
    let client = try makeClient(transport, store: InMemoryTokenStore())
    let device = DeviceInfo(deviceID: "0193a5b0-0000-7000-8000-00000000d0d0", platform: "ios", appVersion: "1.0")
    _ = try await client.signInWithApple(identityToken: "apple-identity-token", nonce: "n1", device: device)
    _ = try await client.signInWithGoogle(idToken: "google-id-token")

    let requests = await transport.requests
    #expect(requests.map(\.target) == ["/v1/auth/apple", "/v1/auth/google"])
    #expect(
        requests[0].bodyText
            == #"{"device":{"app_version":"1.0","device_id":"0193a5b0-0000-7000-8000-00000000d0d0","platform":"ios"},"#
            + #""identity_token":"apple-identity-token","nonce":"n1"}"#
    )
    #expect(requests[1].bodyText == #"{"id_token":"google-id-token"}"#)
}

@Test func requestsCarryTheAccessTokenAndDecodeTheAnswer() async throws {
    let transport = ScriptedTransport { _ in Fixtures.response("maps") }
    let client = try makeClient(transport, store: InMemoryTokenStore(try recordedSession()))
    let page = try await client.maps(near: LatLng(lat: 40.7527, lng: -73.9772), city: "New York City", limit: 1)

    #expect(page.items.first?.mapID == "fixture-open-all-hours")
    let request = try #require(await transport.requests.first)
    #expect(request.headers["Authorization"] == "Bearer fixture-access-token-1")
    #expect(request.target == "/v1/maps?near=40.7527%2C-73.9772&city=New%20York%20City&limit=1")
}

@Test func aRequestWithoutASessionNeverReachesTheNetwork() async throws {
    let transport = ScriptedTransport { _ in HTTPResponse(status: 500) }
    let client = try makeClient(transport, store: InMemoryTokenStore())
    await #expect(throws: APIError.signedOut) { try await client.me() }
    #expect(await transport.requests.isEmpty)
}

@Test func aProblemIsThrownWithItsCode() async throws {
    let transport = ScriptedTransport { _ in Fixtures.response("start-409", status: 409) }
    let client = try makeClient(transport, store: InMemoryTokenStore(try recordedSession()))
    let fix = Fix(lat: 40.75236, lng: -73.97744, accuracyM: 8, capturedAt: Date(timeIntervalSince1970: 1_796_716_258))
    do {
        _ = try await client.startRace("race-1", location: fix)
        Issue.record("expected a problem")
    } catch APIError.problem(let problem) {
        #expect(problem.code == "members_not_ready")
        #expect(problem.status == 409)
        #expect(!problem.isRetryable)
    }
    let request = try #require(await transport.requests.first)
    #expect(
        request.bodyText
            == #"{"location":{"accuracy_m":8,"captured_at":"2026-12-08T07:50:58Z","lat":40.75236,"lng":-73.97744}}"#
    )
}

@Test func serverTroubleAndNonJSONAnswersAreRetryableProblems() async throws {
    let transport = ScriptedTransport { _ in HTTPResponse(status: 503, body: Data("<html>bad gateway</html>".utf8)) }
    let client = try makeClient(transport, store: InMemoryTokenStore(try recordedSession()))
    do {
        _ = try await client.me()
        Issue.record("expected a problem")
    } catch APIError.problem(let problem) {
        #expect(problem.code == "http_503")
        #expect(problem.isRetryable)
    }
}

@Test func anExpiringTokenIsRenewedBeforeTheRequest() async throws {
    let store = InMemoryTokenStore(try recordedSession())
    let transport = ScriptedTransport { request in
        Fixtures.response(request.target == "/v1/auth/refresh" ? "refresh" : "me-patched")
    }
    _ = try await makeClient(transport, store: store, beforeExpiry: 10).me()

    let requests = await transport.requests
    #expect(requests.map(\.target) == ["/v1/auth/refresh", "/v1/me"])
    #expect(requests[0].bodyText == #"{"refresh_token":"fixture-refresh-token-1"}"#)
    #expect(requests[1].headers["Authorization"] == "Bearer fixture-access-token-2")
    #expect(await store.load()?.refreshToken == "fixture-refresh-token-2")
}

@Test func a401RenewsTheSessionOnceAndRepeatsTheRequest() async throws {
    let transport = ScriptedTransport { request in
        if request.target == "/v1/auth/refresh" { return Fixtures.response("refresh") }
        if request.headers["Authorization"] == "Bearer fixture-access-token-1" {
            return Fixtures.response("unauthorized-401", status: 401)
        }
        return Fixtures.response("leaderboard")
    }
    let client = try makeClient(transport, store: InMemoryTokenStore(try recordedSession()))
    let board = try await client.leaderboard(mapID: "fixture-open-all-hours", division: "team", aroundMe: true)

    #expect(board.me?.rank == 1)
    let board1 = "/v1/maps/fixture-open-all-hours/leaderboard?division=team&around_me=true"
    #expect(await transport.requests.map(\.target) == [board1, "/v1/auth/refresh", board1])
}

@Test func concurrentRequestsRenewTheSessionOnlyOnce() async throws {
    let transport = ScriptedTransport { request in
        if request.target == "/v1/auth/refresh" {
            try await Task.sleep(nanoseconds: 50_000_000)
            return Fixtures.response("refresh")
        }
        return Fixtures.response("me-patched")
    }
    let client = try makeClient(transport, store: InMemoryTokenStore(try recordedSession()), beforeExpiry: 0)
    try await withThrowingTaskGroup(of: Void.self) { group in
        for _ in 0..<8 {
            group.addTask { _ = try await client.me() }
        }
        try await group.waitForAll()
    }

    let requests = await transport.requests
    #expect(requests.filter { $0.target == "/v1/auth/refresh" }.count == 1)
    #expect(requests.filter { $0.headers["Authorization"] == "Bearer fixture-access-token-2" }.count == 8)
}

@Test func aRefusedRefreshSignsThePlayerOut() async throws {
    let store = InMemoryTokenStore(try recordedSession())
    let transport = ScriptedTransport { _ in Fixtures.response("unauthorized-401", status: 401) }
    let client = try makeClient(transport, store: store)
    await #expect(throws: APIError.signedOut) { try await client.me() }
    #expect(await store.load() == nil)
    #expect(await transport.requests.map(\.target) == ["/v1/me", "/v1/auth/refresh"])
}

@Test func aRefreshThatFailsForServerTroubleKeepsTheSession() async throws {
    let session = try recordedSession()
    let store = InMemoryTokenStore(session)
    let transport = ScriptedTransport { request in
        request.target == "/v1/auth/refresh" ? problem(503, "unavailable") : problem(401, "unauthorized")
    }
    let client = try makeClient(transport, store: store)
    do {
        _ = try await client.me()
        Issue.record("expected a problem")
    } catch APIError.problem(let problem) {
        #expect(problem.isRetryable)
    }
    #expect(await store.load() == session)
}

@Test func bundleDownloadReturnsTheExactBodyAndItsEtag() async throws {
    let transport = ScriptedTransport { _ in Fixtures.response("bundle", headers: ["etag": "\"abc\""]) }
    let client = try makeClient(transport, store: InMemoryTokenStore(try recordedSession()))
    let download = try #require(try await client.bundle(mapID: "fixture-open-all-hours", version: 1))

    #expect(download.body == Fixtures.data("bundle"))
    #expect(download.etag == "\"abc\"")
    #expect(download.info.version == 1)
    let request = try #require(await transport.requests.first)
    #expect(request.target == "/v1/maps/fixture-open-all-hours/versions/1/bundle")
    #expect(request.headers["If-None-Match"] == nil)
}

@Test func anUnchangedBundleIsNotDownloadedAgain() async throws {
    let transport = ScriptedTransport { _ in HTTPResponse(status: 304) }
    let client = try makeClient(transport, store: InMemoryTokenStore(try recordedSession()))
    #expect(try await client.bundle(mapID: "fixture-open-all-hours", version: 1, etag: "\"abc\"") == nil)
    #expect(await transport.requests.first?.headers["If-None-Match"] == "\"abc\"")
}

@Test func syncPassesTheOutboxBatchThroughUntouched() async throws {
    let transport = ScriptedTransport { _ in Fixtures.response("sync") }
    let client = try makeClient(transport, store: InMemoryTokenStore(try recordedSession()))
    let body = Fixtures.data("sync-request")
    let answer = try await client.sync(raceID: "race-1", body: body)

    #expect(answer == Fixtures.data("sync"))
    let request = try #require(await transport.requests.first)
    #expect(request.method == "POST")
    #expect(request.target == "/v1/races/race-1/sync")
    #expect(request.body == body)
    #expect(request.headers["Content-Type"] == "application/json")
}

@Test func teamAndRaceCallsUseTheContractsPathsAndBodies() async throws {
    let transport = ScriptedTransport { request in
        if request.target.hasPrefix("/v1/teams") {
            return request.method == "DELETE" ? HTTPResponse(status: 204) : Fixtures.response("team-ready")
        }
        if request.target == "/v1/realtime/tickets" { return Fixtures.response("ticket", status: 201) }
        if request.target.hasSuffix("/result") { return Fixtures.response("result") }
        if request.target.hasSuffix("/abandon") { return Fixtures.response("race-abandoned") }
        return Fixtures.response("race-lobby", status: 201)
    }
    let client = try makeClient(transport, store: InMemoryTokenStore(try recordedSession()))
    let sha = String(repeating: "ab", count: 32)
    _ = try await client.createTeam(mapID: "fixture-open-all-hours", name: "The Fixtures")
    _ = try await client.joinTeam(inviteCode: "ME7YYN")
    _ = try await client.setReady(teamID: "team-1", ready: true, bundleSHA256: sha)
    _ = try await client.rotateInviteCode(teamID: "team-1")
    try await client.removeMember(teamID: "team-1", userID: "user 2")
    _ = try await client.createRace(mapID: "fixture-open-all-hours", mapVersion: 1, teamID: "team-1")
    _ = try await client.createRace(mapID: "fixture-open-all-hours", mapVersion: 1)
    _ = try await client.abandonRace("race-1")
    _ = try await client.result("race-1")
    _ = try await client.realtimeTicket(raceID: "race-1")

    let sent = await transport.requests.map { "\($0.method) \($0.target) \($0.bodyText)" }
    #expect(
        sent == [
            #"POST /v1/teams {"map_id":"fixture-open-all-hours","name":"The Fixtures"}"#,
            #"POST /v1/teams/join {"invite_code":"ME7YYN"}"#,
            #"PUT /v1/teams/team-1/ready {"bundle_sha256":"\#(sha)","ready":true}"#,
            "POST /v1/teams/team-1/invite-code ",
            "DELETE /v1/teams/team-1/members/user%202 ",
            #"POST /v1/races {"map_id":"fixture-open-all-hours","map_version":1,"team_id":"team-1"}"#,
            #"POST /v1/races {"map_id":"fixture-open-all-hours","map_version":1}"#,
            "POST /v1/races/race-1/abandon ",
            "GET /v1/races/race-1/result ",
            #"POST /v1/realtime/tickets {"race_id":"race-1"}"#,
        ]
    )
}

@Test func updatingTheProfileRefreshesTheSavedUserAndSigningOutForgetsTheSession() async throws {
    let store = InMemoryTokenStore(try recordedSession())
    let transport = ScriptedTransport { request in
        request.method == "PATCH" ? Fixtures.response("me-patched") : HTTPResponse(status: 204)
    }
    let client = try makeClient(transport, store: store)

    #expect(try await client.updateMe(displayName: "Racer 1", avatarColor: "#3366CC").displayName == "Racer 1")
    #expect(try await client.session()?.displayName == "Racer 1")
    try await client.signOut()
    #expect(await store.load() == nil)
    #expect(await transport.requests.last?.bodyText == #"{"refresh_token":"fixture-refresh-token-1"}"#)
}

@Test func aPhotoUploadIsAskedForTheWayTheContractNamesIt() async throws {
    let slot = #"""
        {"upload_id":"0193a5b0-0000-7000-8000-0000000000aa","method":"PUT","url":"http://storage.test/media/p1",
         "headers":{"Content-Type":"image/jpeg"},"expires_at":"2026-12-08T09:00:00Z","storage_key":"media/p1"}
        """#
    let transport = ScriptedTransport { request in
        request.method == "POST" ? HTTPResponse(status: 201, body: Data(slot.utf8)) : Fixtures.response("race-started")
    }
    let client = try makeClient(transport, store: InMemoryTokenStore(try recordedSession()))

    let answer = try await client.createMediaUpload(
        raceID: "race-1",
        mediaID: "0193a5b0-0000-7000-8000-0000000000bb",
        kind: "challenge_photo",
        mimeType: "image/jpeg",
        bytes: 3,
        capturedAt: Date(timeIntervalSince1970: 1_796_716_258),
        sha256: String(repeating: "ab", count: 32),
        stopID: "atlas-rockefeller"
    )
    #expect(answer.method == "PUT")
    #expect(answer.url == "http://storage.test/media/p1")
    #expect(answer.headers == ["Content-Type": "image/jpeg"])
    #expect(try await client.raceSnapshot("race-1") == Fixtures.response("race-started").body)

    let requests = await transport.requests
    #expect(requests.map(\.target) == ["/v1/races/race-1/media", "/v1/races/race-1"])
    #expect(
        requests[0].bodyText
            == #"{"bytes":3,"captured_at":"2026-12-08T07:50:58Z","kind":"challenge_photo","#
            + #""media_id":"0193a5b0-0000-7000-8000-0000000000bb","mime_type":"image\/jpeg","#
            + #""sha256":"\#(String(repeating: "ab", count: 32))","stop_id":"atlas-rockefeller"}"#
    )
}
