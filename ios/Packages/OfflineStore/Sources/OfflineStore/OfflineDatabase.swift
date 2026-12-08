import Foundation
import GRDB

/// The on-device SQLite database: bundles, the outbox, breadcrumbs, motion and race state (ADR-0002).
///
/// Open one per app and share it; every store in this package takes it in its initialiser.
public struct OfflineDatabase: Sendable {
    let writer: any DatabaseWriter

    /// Opens (and migrates) the database file at `path`, in WAL mode so reads never block writes.
    public init(path: String) throws {
        writer = try DatabasePool(path: path)
        try Self.migrator.migrate(writer)
    }

    private init(writer: any DatabaseWriter) throws {
        self.writer = writer
        try Self.migrator.migrate(writer)
    }

    /// A database that lives in memory, for tests and previews.
    public static func inMemory() throws -> OfflineDatabase {
        try OfflineDatabase(writer: DatabaseQueue())
    }

    /// Migrations are append-only: never edit one that has shipped, add the next one.
    private static var migrator: DatabaseMigrator {
        var migrator = DatabaseMigrator()
        migrator.registerMigration("1-offline-store") { db in
            try db.execute(
                sql: """
                    CREATE TABLE bundle (
                        map_id TEXT NOT NULL,
                        version INTEGER NOT NULL,
                        bundle_sha256 TEXT NOT NULL,
                        document BLOB NOT NULL,
                        assets_expire_at TEXT NOT NULL,
                        PRIMARY KEY (map_id, version)
                    );
                    CREATE TABLE bundle_asset (
                        map_id TEXT NOT NULL,
                        version INTEGER NOT NULL,
                        asset_id TEXT NOT NULL,
                        sha256 TEXT NOT NULL,
                        bytes INTEGER NOT NULL,
                        mime_type TEXT,
                        required_offline INTEGER NOT NULL,
                        PRIMARY KEY (map_id, version, asset_id),
                        FOREIGN KEY (map_id, version) REFERENCES bundle (map_id, version) ON DELETE CASCADE
                    );
                    CREATE TABLE outbox (
                        event_id TEXT PRIMARY KEY NOT NULL,
                        race_id TEXT NOT NULL,
                        monotonic_ms INTEGER NOT NULL,
                        payload BLOB NOT NULL,
                        status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'synced', 'rejected')),
                        rejection_code TEXT
                    );
                    CREATE INDEX outbox_by_race ON outbox (race_id, status, monotonic_ms, event_id);
                    CREATE TABLE breadcrumb (
                        id INTEGER PRIMARY KEY AUTOINCREMENT,
                        race_id TEXT NOT NULL,
                        t INTEGER NOT NULL,
                        lat REAL NOT NULL,
                        lng REAL NOT NULL,
                        acc REAL NOT NULL,
                        spd REAL,
                        synced INTEGER NOT NULL DEFAULT 0
                    );
                    CREATE INDEX breadcrumb_by_race ON breadcrumb (race_id, synced, id);
                    CREATE TABLE race_state (
                        race_id TEXT PRIMARY KEY NOT NULL,
                        state BLOB NOT NULL
                    );
                    """)
        }
        migrator.registerMigration("2-motion") { db in
            try db.execute(
                sql: """
                    CREATE TABLE motion (
                        id INTEGER PRIMARY KEY AUTOINCREMENT,
                        race_id TEXT NOT NULL,
                        t_start INTEGER NOT NULL,
                        t_end INTEGER NOT NULL,
                        activity TEXT NOT NULL,
                        confidence TEXT NOT NULL,
                        synced INTEGER NOT NULL DEFAULT 0
                    );
                    CREATE INDEX motion_by_race ON motion (race_id, synced, id);
                    """)
        }
        return migrator
    }
}

/// UUIDs are stored lowercase, as the API writes them.
func key(_ id: UUID) -> String { id.uuidString.lowercased() }

// MARK: - Race state

extension OfflineDatabase {
    /// Saves the engine's state for a race (an encoded `RaceState`), replacing the previous one.
    public func saveRaceState(_ state: Data, raceID: UUID) async throws {
        let race = key(raceID)
        try await writer.write { db in
            try db.execute(
                sql:
                    "INSERT INTO race_state (race_id, state) VALUES (?, ?) ON CONFLICT (race_id) DO UPDATE SET state = excluded.state",
                arguments: [race, state])
        }
    }

    /// The state saved for a race, or nil if there is none.
    public func raceState(raceID: UUID) async throws -> Data? {
        let race = key(raceID)
        return try await writer.read { db in
            try Data.fetchOne(db, sql: "SELECT state FROM race_state WHERE race_id = ?", arguments: [race])
        }
    }

    public func deleteRaceState(raceID: UUID) async throws {
        let race = key(raceID)
        try await writer.write { db in
            try db.execute(sql: "DELETE FROM race_state WHERE race_id = ?", arguments: [race])
        }
    }
}

// MARK: - Breadcrumbs

/// One compact GPS sample (api.yaml `Breadcrumb`).
public struct Breadcrumb: Sendable, Equatable {
    /// Milliseconds on the monotonic clock since the race started.
    public let t: Int64
    public let lat: Double
    public let lng: Double
    /// Horizontal accuracy in meters.
    public let acc: Double
    /// Meters per second, when the device reports it.
    public let spd: Double?

    public init(t: Int64, lat: Double, lng: Double, acc: Double, spd: Double? = nil) {
        self.t = t
        self.lat = lat
        self.lng = lng
        self.acc = acc
        self.spd = spd
    }
}

extension OfflineDatabase {
    public func appendBreadcrumb(_ crumb: Breadcrumb, raceID: UUID) async throws {
        let race = key(raceID)
        try await writer.write { db in
            try db.execute(
                sql: "INSERT INTO breadcrumb (race_id, t, lat, lng, acc, spd) VALUES (?, ?, ?, ?, ?, ?)",
                arguments: [race, crumb.t, crumb.lat, crumb.lng, crumb.acc, crumb.spd])
        }
    }

    /// The oldest unsynced breadcrumbs of a race, each with the row id to pass to `markBreadcrumbsSynced`.
    func pendingBreadcrumbs(raceID: UUID, limit: Int) async throws -> [(id: Int64, crumb: Breadcrumb)] {
        let race = key(raceID)
        return try await writer.read { db in
            try Row.fetchAll(
                db, sql: "SELECT * FROM breadcrumb WHERE race_id = ? AND synced = 0 ORDER BY id LIMIT ?",
                arguments: [race, limit]
            ).map { row in
                (row["id"], Breadcrumb(t: row["t"], lat: row["lat"], lng: row["lng"], acc: row["acc"], spd: row["spd"]))
            }
        }
    }

    func markBreadcrumbsSynced(raceID: UUID, through id: Int64) async throws {
        let race = key(raceID)
        try await writer.write { db in
            try db.execute(
                sql: "UPDATE breadcrumb SET synced = 1 WHERE race_id = ? AND id <= ?", arguments: [race, id])
        }
    }

    /// How many breadcrumbs of a race are still waiting to be synced.
    public func pendingBreadcrumbCount(raceID: UUID) async throws -> Int {
        let race = key(raceID)
        return try await writer.read { db in
            try Int.fetchOne(
                db, sql: "SELECT COUNT(*) FROM breadcrumb WHERE race_id = ? AND synced = 0", arguments: [race]) ?? 0
        }
    }
}

// MARK: - Motion

/// One stretch of a single activity (api.yaml `MotionSegment`). The server judges the map's
/// movement rules from these; it keeps the first segment it sees for a start time, so a segment
/// is stored only once it is finished.
public struct MotionSegment: Sendable, Equatable {
    /// Milliseconds on the monotonic clock since the race started.
    public let tStart: Int64
    public let tEnd: Int64
    /// `stationary`, `walking`, `running`, `cycling`, `automotive` or `unknown`.
    public let activity: String
    /// `low`, `medium` or `high`.
    public let confidence: String

    public init(tStart: Int64, tEnd: Int64, activity: String, confidence: String) {
        self.tStart = tStart
        self.tEnd = tEnd
        self.activity = activity
        self.confidence = confidence
    }
}

extension OfflineDatabase {
    public func appendMotion(_ segment: MotionSegment, raceID: UUID) async throws {
        let race = key(raceID)
        try await writer.write { db in
            try db.execute(
                sql: "INSERT INTO motion (race_id, t_start, t_end, activity, confidence) VALUES (?, ?, ?, ?, ?)",
                arguments: [race, segment.tStart, segment.tEnd, segment.activity, segment.confidence])
        }
    }

    /// The oldest unsynced motion segments of a race, each with the row id to pass to `markMotionSynced`.
    public func pendingMotion(raceID: UUID, limit: Int) async throws -> [(id: Int64, segment: MotionSegment)] {
        let race = key(raceID)
        return try await writer.read { db in
            try Row.fetchAll(
                db, sql: "SELECT * FROM motion WHERE race_id = ? AND synced = 0 ORDER BY id LIMIT ?",
                arguments: [race, limit]
            ).map { row in
                (
                    row["id"],
                    MotionSegment(
                        tStart: row["t_start"], tEnd: row["t_end"], activity: row["activity"],
                        confidence: row["confidence"])
                )
            }
        }
    }

    func markMotionSynced(raceID: UUID, through id: Int64) async throws {
        let race = key(raceID)
        try await writer.write { db in
            try db.execute(sql: "UPDATE motion SET synced = 1 WHERE race_id = ? AND id <= ?", arguments: [race, id])
        }
    }

    /// How many motion segments of a race are still waiting to be synced.
    public func pendingMotionCount(raceID: UUID) async throws -> Int {
        let race = key(raceID)
        return try await writer.read { db in
            try Int.fetchOne(
                db, sql: "SELECT COUNT(*) FROM motion WHERE race_id = ? AND synced = 0", arguments: [race]) ?? 0
        }
    }
}
