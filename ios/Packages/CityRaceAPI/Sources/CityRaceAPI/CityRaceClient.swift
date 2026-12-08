import Foundation

/// Client for the player half of `contracts/api.yaml` (`/v1`). It attaches the access token, renews it
/// shortly before it expires or when the server answers 401, and turns every non-2xx answer into
/// `APIError.problem`. Any other error means the request never got an answer.
public actor CityRaceClient {
    private let transport: any HTTPTransport
    private let baseURL: String
    private let tokens: any TokenStore
    private let now: @Sendable () -> Date
    private var refreshTask: Task<AuthTokens, any Error>?

    /// Renew this long before the access token expires, so a request in flight does not race the expiry.
    private static let expiryMargin: TimeInterval = 30

    /// - Parameter baseURL: for example `https://api.cityrace.app`; the `/v1` prefix is added here.
    public init(
        transport: any HTTPTransport,
        baseURL: URL,
        tokens: any TokenStore,
        now: @escaping @Sendable () -> Date = { Date() }
    ) {
        self.transport = transport
        var base = baseURL.absoluteString
        while base.hasSuffix("/") { base.removeLast() }
        self.baseURL = base
        self.tokens = tokens
        self.now = now
    }

    // MARK: Session

    public func signInWithApple(
        identityToken: String,
        nonce: String,
        authorizationCode: String? = nil,
        fullName: String? = nil,
        device: DeviceInfo? = nil
    ) async throws -> AuthTokens {
        struct Body: Encodable {
            let identityToken: String
            let nonce: String
            let authorizationCode: String?
            let fullName: String?
            let device: DeviceInfo?
        }
        return try await signIn(
            "/v1/auth/apple",
            Body(
                identityToken: identityToken,
                nonce: nonce,
                authorizationCode: authorizationCode,
                fullName: fullName,
                device: device
            )
        )
    }

    public func signInWithGoogle(
        idToken: String,
        nonce: String? = nil,
        device: DeviceInfo? = nil
    ) async throws -> AuthTokens {
        struct Body: Encodable {
            let idToken: String
            let nonce: String?
            let device: DeviceInfo?
        }
        return try await signIn("/v1/auth/google", Body(idToken: idToken, nonce: nonce, device: device))
    }

    /// Development servers only (`AUTH_DEV_LOGIN_ENABLED`); production answers 404.
    public func signInDev(email: String, displayName: String? = nil) async throws -> AuthTokens {
        struct Body: Encodable {
            let email: String
            let displayName: String?
        }
        return try await signIn("/v1/auth/dev", Body(email: email, displayName: displayName))
    }

    /// The signed-in user as last saved, without a request. Nil when signed out.
    public func session() async throws -> User? { try await tokens.load()?.user }

    /// Ends the session on the server (best effort) and forgets it here.
    public func signOut() async throws {
        guard let current = try await tokens.load() else { return }
        let body = try encode(RefreshBody(refreshToken: current.refreshToken))
        do {
            _ = try await send("POST", "/v1/auth/logout", body: body, token: current.accessToken)
        } catch APIError.problem {
            // The session is gone either way.
        } catch {
            try await tokens.save(nil)
            throw error
        }
        try await tokens.save(nil)
    }

    public func me() async throws -> User { try await authorized("GET", "/v1/me") }

    public func updateMe(displayName: String? = nil, avatarColor: String? = nil) async throws -> User {
        struct Body: Encodable {
            let displayName: String?
            let avatarColor: String?
        }
        let user: User = try await authorized(
            "PATCH",
            "/v1/me",
            body: Body(displayName: displayName, avatarColor: avatarColor)
        )
        if var saved = try await tokens.load() {
            saved.user = user
            try await tokens.save(saved)
        }
        return user
    }

    /// Asks for the account to be deleted (leaderboard rows are anonymised) and signs out.
    public func deleteAccount() async throws {
        _ = try await authorizedRaw("DELETE", "/v1/me")
        try await tokens.save(nil)
    }

    // MARK: Catalogue and bundles

    public func maps(
        near: LatLng? = nil,
        city: String? = nil,
        cursor: String? = nil,
        limit: Int? = nil
    ) async throws -> MapPage {
        try await authorized(
            "GET",
            "/v1/maps",
            query: [
                ("near", near.map { "\($0.lat),\($0.lng)" }), ("city", city), ("cursor", cursor),
                ("limit", limit.map(String.init)),
            ]
        )
    }

    public func map(_ mapID: String) async throws -> MapCard {
        try await authorized("GET", "/v1/maps/\(seg(mapID))")
    }

    /// Downloads a bundle, or returns nil when the copy named by `etag` is still current (304).
    public func bundle(mapID: String, version: Int, etag: String? = nil) async throws -> BundleDownload? {
        let response = try await authorizedRaw(
            "GET",
            "/v1/maps/\(seg(mapID))/versions/\(version)/bundle",
            headers: etag.map { ["If-None-Match": $0] } ?? [:],
            accept: [304]
        )
        if response.status == 304 { return nil }
        return BundleDownload(body: response.body, etag: response.headers["etag"], info: try decode(response))
    }

    // MARK: Teams

    public func createTeam(mapID: String, name: String) async throws -> Team {
        struct Body: Encodable {
            let mapId: String
            let name: String
        }
        return try await authorized("POST", "/v1/teams", body: Body(mapId: mapID, name: name))
    }

    public func joinTeam(inviteCode: String) async throws -> Team {
        struct Body: Encodable { let inviteCode: String }
        return try await authorized("POST", "/v1/teams/join", body: Body(inviteCode: inviteCode))
    }

    public func team(_ teamID: String) async throws -> Team {
        try await authorized("GET", "/v1/teams/\(seg(teamID))")
    }

    public func rotateInviteCode(teamID: String) async throws -> Team {
        try await authorized("POST", "/v1/teams/\(seg(teamID))/invite-code")
    }

    /// Removes a member (captain only) or leaves the team (yourself).
    public func removeMember(teamID: String, userID: String) async throws {
        _ = try await authorizedRaw("DELETE", "/v1/teams/\(seg(teamID))/members/\(seg(userID))")
    }

    /// Marks this player ready once the bundle is downloaded and verified. Creating a team race clears
    /// everyone's ready flag, so call this after the race exists.
    public func setReady(teamID: String, ready: Bool, bundleSHA256: String) async throws -> Team {
        struct Body: Encodable {
            let ready: Bool
            let bundleSha256: String
        }
        return try await authorized(
            "PUT",
            "/v1/teams/\(seg(teamID))/ready",
            body: Body(ready: ready, bundleSha256: bundleSHA256)
        )
    }

    // MARK: Races

    public func createRace(mapID: String, mapVersion: Int, teamID: String? = nil) async throws -> Race {
        struct Body: Encodable {
            let mapId: String
            let mapVersion: Int
            let teamId: String?
        }
        return try await authorized(
            "POST",
            "/v1/races",
            body: Body(mapId: mapID, mapVersion: mapVersion, teamId: teamID)
        )
    }

    public func race(_ raceID: String) async throws -> Race {
        try await authorized("GET", "/v1/races/\(seg(raceID))")
    }

    /// Starts the clock. The server stamps `started_at` (CLAUDE.md §4) and checks the start area and
    /// team readiness.
    public func startRace(_ raceID: String, location: Fix) async throws -> Race {
        struct Body: Encodable { let location: Fix }
        return try await authorized("POST", "/v1/races/\(seg(raceID))/start", body: Body(location: location))
    }

    /// The race exactly as the server sent it, for the offline engine to reconcile from.
    public func raceSnapshot(_ raceID: String) async throws -> Data {
        try await authorizedRaw("GET", "/v1/races/\(seg(raceID))").body
    }

    public func abandonRace(_ raceID: String) async throws -> Race {
        try await authorized("POST", "/v1/races/\(seg(raceID))/abandon")
    }

    public func result(_ raceID: String) async throws -> RaceResult {
        try await authorized("GET", "/v1/races/\(seg(raceID))/result")
    }

    /// Uploads one outbox batch: `body` is a `SyncRequest` built by the offline store, the return value
    /// is the `SyncResponse` body. Idempotent by `event_id`, so sending a batch twice is safe.
    public func sync(raceID: String, body: Data) async throws -> Data {
        try await authorizedRaw("POST", "/v1/races/\(seg(raceID))/sync", body: body).body
    }

    /// Asks where to upload a photo taken during the race. Idempotent per `mediaID`; asking again after
    /// the upload is how the server notices that the file has landed.
    public func createMediaUpload(
        raceID: String,
        mediaID: String,
        kind: String,
        mimeType: String,
        bytes: Int,
        capturedAt: Date,
        sha256: String? = nil,
        stopID: String? = nil
    ) async throws -> UploadSlot {
        struct Body: Encodable {
            let mediaId: String
            let kind: String
            let mimeType: String
            let bytes: Int
            let capturedAt: Date
            let sha256: String?
            let stopId: String?
        }
        return try await authorized(
            "POST",
            "/v1/races/\(seg(raceID))/media",
            body: Body(
                mediaId: mediaID,
                kind: kind,
                mimeType: mimeType,
                bytes: bytes,
                capturedAt: capturedAt,
                sha256: sha256,
                stopId: stopID
            )
        )
    }

    public func leaderboard(
        mapID: String,
        version: Int? = nil,
        division: String? = nil,
        period: String? = nil,
        aroundMe: Bool? = nil,
        cursor: String? = nil,
        limit: Int? = nil
    ) async throws -> Leaderboard {
        try await authorized(
            "GET",
            "/v1/maps/\(seg(mapID))/leaderboard",
            query: [
                ("version", version.map(String.init)), ("division", division), ("period", period),
                ("around_me", aroundMe.map { $0 ? "true" : "false" }), ("cursor", cursor),
                ("limit", limit.map(String.init)),
            ]
        )
    }

    /// A single-use ticket for the team's live socket. Realtime is best-effort; nothing durable depends on it.
    public func realtimeTicket(raceID: String) async throws -> RealtimeTicket {
        struct Body: Encodable { let raceId: String }
        return try await authorized("POST", "/v1/realtime/tickets", body: Body(raceId: raceID))
    }

    // MARK: Plumbing

    private struct RefreshBody: Encodable { let refreshToken: String }

    private func signIn(_ path: String, _ body: some Encodable) async throws -> AuthTokens {
        let session: AuthTokens = try decode(try await send("POST", path, body: try encode(body)))
        try await tokens.save(session)
        return session
    }

    private func authorized<T: Decodable>(
        _ method: String,
        _ path: String,
        query: [(String, String?)] = []
    ) async throws -> T {
        try decode(try await authorizedRaw(method, path, query: query))
    }

    private func authorized<T: Decodable>(_ method: String, _ path: String, body: some Encodable) async throws -> T {
        try decode(try await authorizedRaw(method, path, body: try encode(body)))
    }

    private func authorizedRaw(
        _ method: String,
        _ path: String,
        query: [(String, String?)] = [],
        body: Data? = nil,
        headers: [String: String] = [:],
        accept: Set<Int> = []
    ) async throws -> HTTPResponse {
        guard var session = try await tokens.load() else { throw APIError.signedOut }
        if session.accessTokenExpiresAt <= now().addingTimeInterval(Self.expiryMargin) {
            session = try await refresh(stale: session)
        }
        do {
            return try await send(
                method, path, query: query, body: body, headers: headers, token: session.accessToken, accept: accept)
        } catch APIError.problem(let problem) where problem.status == 401 {
            // The server knows better than our clock: renew once and try again.
            let renewed = try await refresh(stale: session)
            return try await send(
                method, path, query: query, body: body, headers: headers, token: renewed.accessToken, accept: accept)
        }
    }

    /// Renews the session. Refresh tokens rotate and reuse is treated as theft, so only one renewal runs
    /// at a time and everyone waiting shares its result.
    private func refresh(stale: AuthTokens) async throws -> AuthTokens {
        if let running = refreshTask { return try await running.value }
        let task = Task { try await self.renew(stale: stale) }
        refreshTask = task
        defer { refreshTask = nil }
        return try await task.value
    }

    private func renew(stale: AuthTokens) async throws -> AuthTokens {
        guard let current = try await tokens.load() else { throw APIError.signedOut }
        if current.refreshToken != stale.refreshToken { return current }  // someone else already renewed
        do {
            let body = try encode(RefreshBody(refreshToken: current.refreshToken))
            let renewed: AuthTokens = try decode(try await send("POST", "/v1/auth/refresh", body: body))
            try await tokens.save(renewed)
            return renewed
        } catch APIError.problem(let problem) where !problem.isRetryable {
            try await tokens.save(nil)
            throw APIError.signedOut
        }
    }

    private func send(
        _ method: String,
        _ path: String,
        query: [(String, String?)] = [],
        body: Data? = nil,
        headers: [String: String] = [:],
        token: String? = nil,
        accept: Set<Int> = []
    ) async throws -> HTTPResponse {
        var all = ["Accept": "application/json"]
        if body != nil { all["Content-Type"] = "application/json" }
        if let token { all["Authorization"] = "Bearer \(token)" }
        all.merge(headers) { _, new in new }
        let pairs = query.compactMap { name, value in value.map { "\(name)=\(Self.escape($0))" } }
        let text = baseURL + path + (pairs.isEmpty ? "" : "?" + pairs.joined(separator: "&"))
        guard let url = URL(string: text) else {
            throw APIError.problem(Problem(title: "Bad request URL", status: 0, code: "bad_url", detail: text))
        }
        let response = try await transport.send(HTTPRequest(method: method, url: url, headers: all, body: body))
        if (200...299).contains(response.status) || accept.contains(response.status) { return response }
        if let problem = try? CityRaceJSON.decoder().decode(Problem.self, from: response.body) {
            throw APIError.problem(problem)
        }
        // A proxy or load balancer answered instead of the API.
        throw APIError.problem(
            Problem(title: "HTTP \(response.status)", status: response.status, code: "http_\(response.status)")
        )
    }

    /// Request bodies are small private structs with Swift names; the encoder writes them in snake_case.
    private func encode(_ body: some Encodable) throws -> Data {
        let encoder = CityRaceJSON.encoder()
        encoder.keyEncodingStrategy = .convertToSnakeCase
        return try encoder.encode(body)
    }

    private func decode<T: Decodable>(_ response: HTTPResponse) throws -> T {
        do {
            return try CityRaceJSON.decoder().decode(T.self, from: response.body)
        } catch {
            throw APIError.problem(
                Problem(
                    title: "Unreadable response",
                    status: response.status,
                    code: "unreadable_response",
                    detail: "\(error)"
                )
            )
        }
    }

    private func seg(_ value: String) -> String { Self.escape(value) }

    /// Percent-encodes everything but RFC 3986 unreserved characters.
    private static func escape(_ value: String) -> String {
        let unreserved = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~"
        let allowed = CharacterSet(charactersIn: unreserved)
        return value.addingPercentEncoding(withAllowedCharacters: allowed) ?? value
    }
}
