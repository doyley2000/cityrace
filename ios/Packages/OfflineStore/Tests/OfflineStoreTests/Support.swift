import Foundation
import RaceEngine

@testable import OfflineStore

/// A fresh directory under the system temp folder, removed when the test lets go of it.
final class TempDirectory: Sendable {
    let url: URL

    init() throws {
        url = FileManager.default.temporaryDirectory.appendingPathComponent("offline-store-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
    }

    deinit {
        try? FileManager.default.removeItem(at: url)
    }
}

func event(_ race: UUID, ms: Int64, id: UUID = UUID(), type: String = "hint_used") -> OutboxEvent {
    let payload =
        #"{"event_id":"\#(id.uuidString.lowercased())","type":"\#(type)","monotonic_ms":\#(ms),"stop_id":"a","hint_index":0}"#
    return OutboxEvent(id: id, raceID: race, monotonicMs: ms, payload: Data(payload.utf8))
}

/// Serves asset bytes by URL and counts the downloads.
actor ScriptedFetcher: AssetFetcher {
    struct Missing: Error {}

    private var files: [String: Data]
    private(set) var fetched: [String] = []

    init(_ files: [String: Data]) {
        self.files = files
    }

    func serve(_ data: Data, at url: String) {
        files[url] = data
    }

    func fetch(_ url: URL) async throws -> Data {
        fetched.append(url.absoluteString)
        guard let data = files[url.absoluteString] else { throw Missing() }
        return data
    }
}

/// Answers sync requests with a scripted handler and records what was sent.
actor ScriptedTransport: SyncTransport {
    struct Offline: Error {}

    private(set) var requests: [JSONValue] = []
    private var handler: @Sendable (JSONValue) throws -> String

    init(_ handler: @escaping @Sendable (JSONValue) throws -> String) {
        self.handler = handler
    }

    func respond(_ handler: @escaping @Sendable (JSONValue) throws -> String) {
        self.handler = handler
    }

    func sync(raceID: UUID, body: Data) async throws -> Data {
        let request = try JSONValue.parse(body)
        requests.append(request)
        return Data(try handler(request).utf8)
    }
}

extension JSONValue {
    subscript(key: String) -> JSONValue {
        if case .object(let fields) = self { return fields[key] ?? .null }
        return .null
    }

    var items: [JSONValue] {
        if case .array(let items) = self { return items }
        return []
    }

    var string: String {
        if case .string(let v) = self { return v }
        return ""
    }
}

/// The ids of the events in a sync request, in the order they were sent.
func eventIDs(_ request: JSONValue) -> [String] {
    request["events"].items.map { $0["event_id"].string }
}

/// A server that accepts every event it is sent.
let acceptEverything: @Sendable (JSONValue) throws -> String = { request in
    let ids = eventIDs(request).map { "\"\($0)\"" }.joined(separator: ",")
    return #"{"accepted_event_ids":[\#(ids)],"duplicate_event_ids":[],"rejected":[],"race":{"status":"in_progress"}}"#
}

func sha(_ data: Data) -> String { sha256Hex(Array(data)) }
