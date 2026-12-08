import Foundation
import GRDB
import RaceEngine

/// Downloads the bytes of one asset. The app implements this with URLSession; tests script it.
public protocol AssetFetcher: Sendable {
    func fetch(_ url: URL) async throws -> Data
}

/// One entry of a bundle's download manifest (api.yaml `RaceBundle.assets[]`).
public struct BundleAsset: Sendable, Equatable {
    public let id: String
    public let sha256: String
    public let bytes: Int
    public let mimeType: String?
    public let requiredOffline: Bool
}

/// A bundle on this device.
public struct InstalledBundle: Sendable, Equatable {
    public let mapID: String
    public let version: Int
    /// Sent to the server in `setReady`.
    public let bundleSHA256: String
    public let assets: [BundleAsset]
    /// Ids of `required_offline` assets that are not on disk yet. Empty means the race can start offline.
    public let missingAssetIDs: [String]

    public var ready: Bool { missingAssetIDs.isEmpty }
}

public enum BundleError: Error, Equatable {
    /// The bundle JSON is not a `RaceBundle`.
    case malformed(String)
    /// The downloaded bytes do not have the size or SHA-256 the manifest promises.
    case assetCorrupt(id: String)
}

/// The bundle cache: the map document in SQLite, asset files on disk named by their SHA-256.
///
/// Files are content-addressed, so an asset shared by two map versions is stored once and a
/// half-finished install resumes where it stopped.
public struct BundleStore: Sendable {
    private let database: OfflineDatabase
    private let assetsDirectory: URL

    public init(database: OfflineDatabase, assetsDirectory: URL) throws {
        self.database = database
        self.assetsDirectory = assetsDirectory
        try FileManager.default.createDirectory(at: assetsDirectory, withIntermediateDirectories: true)
    }

    private struct Envelope: Decodable {
        struct Asset: Decodable {
            let id: String
            let uri: String
            let bytes: Int
            let sha256: String
            let mimeType: String?
            let requiredOffline: Bool

            enum CodingKeys: String, CodingKey {
                case id, uri, bytes, sha256
                case mimeType = "mime_type"
                case requiredOffline = "required_offline"
            }
        }
        let mapID: String
        let version: Int
        let bundleSHA256: String
        let assetsExpireAt: String
        let document: JSONValue
        let assets: [Asset]

        enum CodingKeys: String, CodingKey {
            case mapID = "map_id"
            case version
            case bundleSHA256 = "bundle_sha256"
            case assetsExpireAt = "assets_expire_at"
            case document, assets
        }
    }

    /// Stores a `RaceBundle` response and downloads every `required_offline` asset that is not on
    /// disk yet, verifying size and SHA-256 before a file is kept.
    ///
    /// Throws on the first asset that cannot be fetched or fails verification; what was already
    /// downloaded stays, so calling again with a fresh bundle (new presigned URLs) resumes.
    /// `progress` is called with (assets done, assets needed).
    @discardableResult
    public func install(
        _ bundle: Data, fetcher: any AssetFetcher, progress: (@Sendable (Int, Int) -> Void)? = nil
    ) async throws -> InstalledBundle {
        let envelope: Envelope
        do {
            envelope = try JSONDecoder().decode(Envelope.self, from: bundle)
        } catch {
            throw BundleError.malformed(String(describing: error))
        }
        let document = try envelope.document.data()
        let rows = envelope.assets.map { ($0.id, $0.sha256.lowercased(), $0.bytes, $0.mimeType, $0.requiredOffline) }
        let (mapID, version) = (envelope.mapID, envelope.version)
        let (sha, expires) = (envelope.bundleSHA256, envelope.assetsExpireAt)
        try await database.writer.write { db in
            try db.execute(sql: "DELETE FROM bundle WHERE map_id = ? AND version = ?", arguments: [mapID, version])
            try db.execute(
                sql:
                    "INSERT INTO bundle (map_id, version, bundle_sha256, document, assets_expire_at) VALUES (?, ?, ?, ?, ?)",
                arguments: [mapID, version, sha, document, expires])
            for (id, sha256, bytes, mime, required) in rows {
                try db.execute(
                    sql: """
                        INSERT INTO bundle_asset (map_id, version, asset_id, sha256, bytes, mime_type, required_offline)
                        VALUES (?, ?, ?, ?, ?, ?, ?)
                        """,
                    arguments: [mapID, version, id, sha256, bytes, mime, required])
            }
        }

        let needed = envelope.assets.filter { $0.requiredOffline && !has(sha256: $0.sha256) }
        progress?(0, needed.count)
        for (done, asset) in needed.enumerated() {
            guard let url = URL(string: asset.uri) else {
                throw BundleError.malformed("asset \(asset.id) has no usable uri")
            }
            let data = try await fetcher.fetch(url)
            guard data.count == asset.bytes, sha256Hex(Array(data)) == asset.sha256.lowercased() else {
                throw BundleError.assetCorrupt(id: asset.id)
            }
            // Atomic: a file under its final name is always complete and verified.
            try data.write(to: file(sha256: asset.sha256), options: .atomic)
            progress?(done + 1, needed.count)
        }
        guard let installed = try await self.installed(mapID: mapID, version: version) else {
            throw BundleError.malformed("bundle disappeared during install")
        }
        return installed
    }

    /// The bundle of a map version on this device, or nil if it was never installed.
    public func installed(mapID: String, version: Int) async throws -> InstalledBundle? {
        let found = try await database.writer.read { db -> (String, [BundleAsset])? in
            guard
                let sha = try String.fetchOne(
                    db, sql: "SELECT bundle_sha256 FROM bundle WHERE map_id = ? AND version = ?",
                    arguments: [mapID, version])
            else { return nil }
            let assets = try Row.fetchAll(
                db, sql: "SELECT * FROM bundle_asset WHERE map_id = ? AND version = ? ORDER BY asset_id",
                arguments: [mapID, version]
            ).map { row in
                BundleAsset(
                    id: row["asset_id"], sha256: row["sha256"], bytes: row["bytes"], mimeType: row["mime_type"],
                    requiredOffline: row["required_offline"])
            }
            return (sha, assets)
        }
        guard let (sha, assets) = found else { return nil }
        let missing = assets.filter { $0.requiredOffline && !has(sha256: $0.sha256) }.map(\.id)
        return InstalledBundle(
            mapID: mapID, version: version, bundleSHA256: sha, assets: assets, missingAssetIDs: missing)
    }

    /// The bundle-form map document, as JSON for `MapDefinition.parse` and the content screens.
    public func document(mapID: String, version: Int) async throws -> Data? {
        try await database.writer.read { db in
            try Data.fetchOne(
                db, sql: "SELECT document FROM bundle WHERE map_id = ? AND version = ?", arguments: [mapID, version])
        }
    }

    /// When the presigned URLs of the stored bundle expire (RFC 3339), or nil if it is not installed.
    public func assetsExpireAt(mapID: String, version: Int) async throws -> Date? {
        let text = try await database.writer.read { db in
            try String.fetchOne(
                db, sql: "SELECT assets_expire_at FROM bundle WHERE map_id = ? AND version = ?",
                arguments: [mapID, version])
        }
        return text.flatMap(Self.date)
    }

    static func date(_ text: String) -> Date? {
        let formatter = ISO8601DateFormatter()
        if let date = formatter.date(from: text) { return date }
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return formatter.date(from: text)
    }

    /// The local file of an asset of an installed bundle, or nil if it is unknown or not downloaded.
    public func assetFile(mapID: String, version: Int, assetID: String) async throws -> URL? {
        let sha = try await database.writer.read { db in
            try String.fetchOne(
                db, sql: "SELECT sha256 FROM bundle_asset WHERE map_id = ? AND version = ? AND asset_id = ?",
                arguments: [mapID, version, assetID])
        }
        guard let sha, has(sha256: sha) else { return nil }
        return file(sha256: sha)
    }

    /// Stores an asset that was fetched on demand (one that is not `required_offline`), after the same verification.
    public func store(_ data: Data, mapID: String, version: Int, assetID: String) async throws {
        let row = try await database.writer.read { db in
            try Row.fetchOne(
                db, sql: "SELECT sha256, bytes FROM bundle_asset WHERE map_id = ? AND version = ? AND asset_id = ?",
                arguments: [mapID, version, assetID]
            ).map { row -> (String, Int) in (row["sha256"], row["bytes"]) }
        }
        guard let (sha, bytes) = row, data.count == bytes, sha256Hex(Array(data)) == sha else {
            throw BundleError.assetCorrupt(id: assetID)
        }
        try data.write(to: file(sha256: sha), options: .atomic)
    }

    /// Forgets a bundle and deletes the asset files no other installed bundle uses.
    public func remove(mapID: String, version: Int) async throws {
        let orphans = try await database.writer.write { db -> [String] in
            let own = try String.fetchAll(
                db, sql: "SELECT DISTINCT sha256 FROM bundle_asset WHERE map_id = ? AND version = ?",
                arguments: [mapID, version])
            try db.execute(sql: "DELETE FROM bundle WHERE map_id = ? AND version = ?", arguments: [mapID, version])
            let used = Set(try String.fetchAll(db, sql: "SELECT DISTINCT sha256 FROM bundle_asset"))
            return own.filter { !used.contains($0) }
        }
        for sha in orphans { try? FileManager.default.removeItem(at: file(sha256: sha)) }
    }

    private func file(sha256: String) -> URL { assetsDirectory.appendingPathComponent(sha256.lowercased()) }

    private func has(sha256: String) -> Bool { FileManager.default.fileExists(atPath: file(sha256: sha256).path) }
}
