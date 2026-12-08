import Foundation

/// Sends one sync batch. The app implements this with its API client; tests script it.
public protocol SyncTransport: Sendable {
    /// `POST /v1/races/{raceId}/sync` with `body` (a `SyncRequest`). Returns the body of a 200
    /// response (a `SyncResponse`) and throws for anything else.
    func sync(raceID: UUID, body: Data) async throws -> Data
}

/// What one `SyncEngine.drain` achieved.
public struct SyncSummary: Sendable, Equatable {
    /// Events the server accepted, including ones it already had.
    public var synced = 0
    public var rejected: [RejectedEvent] = []
    public var breadcrumbs = 0
    /// Motion segments sent.
    public var motion = 0
    /// The server's latest `Race` snapshot (JSON), to reconcile the optimistic state from. Nil if nothing was sent.
    public var race: Data?
}

public enum SyncError: Error, Equatable {
    /// The server answered 200 but did not settle any event of the batch; stop instead of looping.
    case noProgress
}

/// How long to wait before retrying a failed sync: exponential, capped, with the jitter left to the caller.
public struct Backoff: Sendable, Equatable {
    public var base: TimeInterval
    public var cap: TimeInterval

    public init(base: TimeInterval = 2, cap: TimeInterval = 300) {
        self.base = base
        self.cap = cap
    }

    /// The delay before attempt number `attempt` (1 is the first retry).
    public func delay(attempt: Int) -> TimeInterval {
        if attempt <= 1 { return min(base, cap) }
        return min(cap, base * pow(2, Double(min(attempt - 1, 30))))
    }
}

/// Drains the outbox to the server: batches of at most 500 events, 2,000 breadcrumbs and 2,000
/// motion segments, oldest first. Sync is idempotent by `event_id`, so a batch that was sent but whose answer was lost is
/// simply sent again (CLAUDE.md §4).
///
/// It is an actor so two triggers (a new event, connectivity coming back) never send the same
/// batch concurrently.
public actor SyncEngine {
    private let database: OfflineDatabase
    private let outbox: GRDBOutbox
    private let transport: any SyncTransport
    private let deviceID: UUID
    private let eventBatch: Int
    private let breadcrumbBatch: Int
    private let motionBatch: Int

    public init(
        database: OfflineDatabase, transport: any SyncTransport, deviceID: UUID, eventBatch: Int = 500,
        breadcrumbBatch: Int = 2000, motionBatch: Int = 2000
    ) {
        self.database = database
        self.outbox = GRDBOutbox(database: database)
        self.transport = transport
        self.deviceID = deviceID
        self.eventBatch = eventBatch
        self.breadcrumbBatch = breadcrumbBatch
        self.motionBatch = motionBatch
    }

    private struct Response: Decodable {
        struct Rejected: Decodable {
            let eventID: UUID
            let code: String

            enum CodingKeys: String, CodingKey {
                case eventID = "event_id"
                case code
            }
        }
        let accepted: [UUID]
        let duplicates: [UUID]
        let rejected: [Rejected]
        let race: JSONValue?

        enum CodingKeys: String, CodingKey {
            case accepted = "accepted_event_ids"
            case duplicates = "duplicate_event_ids"
            case rejected, race
        }
    }

    /// Sends everything that is waiting for a race. Throws what the transport throws; nothing is
    /// lost, the next call picks up where this one stopped.
    public func drain(raceID: UUID) async throws -> SyncSummary {
        var summary = SyncSummary()
        while true {
            let events = try await outbox.pending(raceID: raceID, limit: eventBatch)
            let crumbs = try await database.pendingBreadcrumbs(raceID: raceID, limit: breadcrumbBatch)
            let motion = try await database.pendingMotion(raceID: raceID, limit: motionBatch)
            if events.isEmpty && crumbs.isEmpty && motion.isEmpty { return summary }

            var request: [String: JSONValue] = [
                "device_id": .string(key(deviceID)),
                "batch_id": .string(key(UUID())),
                "events": .array(try events.map { try JSONValue.parse($0.payload) }),
            ]
            if !crumbs.isEmpty {
                request["breadcrumbs"] = .array(
                    crumbs.map { _, crumb in
                        var fields: [String: JSONValue] = [
                            "t": .int(crumb.t), "lat": .double(crumb.lat), "lng": .double(crumb.lng),
                            "acc": .double(crumb.acc),
                        ]
                        if let spd = crumb.spd { fields["spd"] = .double(spd) }
                        return .object(fields)
                    })
            }
            if !motion.isEmpty {
                request["motion"] = .array(
                    motion.map { _, segment in
                        .object([
                            "t_start": .int(segment.tStart), "t_end": .int(segment.tEnd),
                            "activity": .string(segment.activity), "confidence": .string(segment.confidence),
                        ])
                    })
            }
            let body = try await transport.sync(raceID: raceID, body: JSONValue.object(request).data())
            let response = try JSONDecoder().decode(Response.self, from: body)

            let synced = response.accepted + response.duplicates
            let rejected = response.rejected.map { RejectedEvent(id: $0.eventID, code: $0.code) }
            try await outbox.markSynced(synced)
            try await outbox.markRejected(rejected)
            if let last = crumbs.last { try await database.markBreadcrumbsSynced(raceID: raceID, through: last.id) }
            if let last = motion.last { try await database.markMotionSynced(raceID: raceID, through: last.id) }

            summary.synced += synced.count
            summary.rejected += rejected
            summary.breadcrumbs += crumbs.count
            summary.motion += motion.count
            summary.race = try response.race?.data() ?? summary.race

            let sent = Set(events.map(\.id))
            let settled = Set(synced).union(rejected.map(\.id))
            if !events.isEmpty && sent.isDisjoint(with: settled) { throw SyncError.noProgress }
        }
    }
}
