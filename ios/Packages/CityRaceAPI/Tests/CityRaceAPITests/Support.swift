import Foundation

@testable import CityRaceAPI

/// Responses recorded from the real backend (`backend/cmd/api` against Postgres and MinIO) while one
/// player ran a whole team race: sign in, catalogue, bundle, team, ready, start, three syncs, result
/// and leaderboard. Tokens and presigned signatures were replaced with placeholders.
enum Fixtures {
    static func data(_ name: String, file: String = #filePath) -> Data {
        let url = URL(fileURLWithPath: file).deletingLastPathComponent()
            .appendingPathComponent("Fixtures").appendingPathComponent("\(name).json")
        guard let data = try? Data(contentsOf: url) else { fatalError("no fixture \(name)") }
        return data
    }

    static func decode<T: Decodable>(_ type: T.Type = T.self, _ name: String) throws -> T {
        try CityRaceJSON.decoder().decode(T.self, from: data(name))
    }

    static func response(_ name: String, status: Int = 200, headers: [String: String] = [:]) -> HTTPResponse {
        HTTPResponse(status: status, headers: headers, body: data(name))
    }
}

/// A transport that answers from a script and remembers what it was sent.
actor ScriptedTransport: HTTPTransport {
    private let answer: @Sendable (HTTPRequest) async throws -> HTTPResponse
    private(set) var requests: [HTTPRequest] = []

    init(_ answer: @escaping @Sendable (HTTPRequest) async throws -> HTTPResponse) {
        self.answer = answer
    }

    func send(_ request: HTTPRequest) async throws -> HTTPResponse {
        requests.append(request)
        return try await answer(request)
    }
}

extension HTTPRequest {
    /// Path and query, without scheme and host.
    var target: String {
        let text = url.absoluteString
        guard let range = text.range(of: "://") else { return text }
        let rest = text[range.upperBound...]
        guard let slash = rest.firstIndex(of: "/") else { return "/" }
        return String(rest[slash...])
    }

    var bodyText: String { body.map { String(decoding: $0, as: UTF8.self) } ?? "" }
}
