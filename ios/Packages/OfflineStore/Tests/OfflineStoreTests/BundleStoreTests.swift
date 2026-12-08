import Foundation
import RaceEngine
import Testing

@testable import OfflineStore

@Suite struct BundleStoreTests {
    let directory: TempDirectory
    let database: OfflineDatabase
    let store: BundleStore

    let audio = Data("pretend this is an mp3".utf8)
    let image = Data("pretend this is a jpeg".utf8)
    let extra = Data("an optional video".utf8)

    init() throws {
        directory = try TempDirectory()
        database = try OfflineDatabase.inMemory()
        store = try BundleStore(database: database, assetsDirectory: directory.url.appendingPathComponent("assets"))
    }

    /// A `RaceBundle` response whose document is a small but real map.
    private func bundle(version: Int = 1, assets: [(id: String, data: Data, required: Bool)]) -> Data {
        let manifest = assets.map { asset in
            """
            {"id":"\(asset.id)","uri":"https://cdn.example/v\(version)/\(asset.id)","bytes":\(asset.data.count),
             "sha256":"\(sha(asset.data))","mime_type":"application/octet-stream","required_offline":\(asset.required)}
            """
        }.joined(separator: ",")
        let json = """
            {"map_id":"nyc-test","version":\(version),"bundle_sha256":"abc123","generated_at":"2026-12-08T07:00:00Z",
             "assets_expire_at":"2026-12-09T07:00:00.5Z","total_bytes":0,
             "document":{"schema_version":"1.0.0","route":{"mode":"linear"},
               "rules":{"scoring":{"time_limit_seconds":7200}},
               "stops":[{"id":"a","location":{"lat":40.75272,"lng":-73.97722},"challenge":{"type":"question"}}]},
             "assets":[\(manifest)]}
            """
        return Data(json.utf8)
    }

    private var all: [(id: String, data: Data, required: Bool)] {
        [("intro-audio", audio, true), ("lion-photo", image, true), ("bonus-video", extra, false)]
    }

    private func fetcher(version: Int = 1) -> ScriptedFetcher {
        ScriptedFetcher([
            "https://cdn.example/v\(version)/intro-audio": audio,
            "https://cdn.example/v\(version)/lion-photo": image,
            "https://cdn.example/v\(version)/bonus-video": extra,
        ])
    }

    @Test func installDownloadsAndVerifiesTheRequiredAssets() async throws {
        let fetcher = fetcher()
        let installed = try await store.install(bundle(assets: all), fetcher: fetcher)

        #expect(installed.ready)
        #expect(installed.bundleSHA256 == "abc123")
        #expect(installed.assets.map(\.id) == ["bonus-video", "intro-audio", "lion-photo"])
        // Only what the race needs offline is downloaded up front.
        #expect(
            await fetcher.fetched.sorted() == [
                "https://cdn.example/v1/intro-audio", "https://cdn.example/v1/lion-photo",
            ])

        let file = try #require(try await store.assetFile(mapID: "nyc-test", version: 1, assetID: "intro-audio"))
        #expect(try Data(contentsOf: file) == audio)
        #expect(try await store.assetFile(mapID: "nyc-test", version: 1, assetID: "bonus-video") == nil)
        #expect(try await store.assetFile(mapID: "nyc-test", version: 1, assetID: "no-such-asset") == nil)
        #expect(try await store.installed(mapID: "nyc-test", version: 1) == installed)
        #expect(try await store.installed(mapID: "nyc-test", version: 2) == nil)
    }

    @Test func theStoredDocumentIsTheMapTheEngineReads() async throws {
        try await store.install(bundle(assets: []), fetcher: fetcher())
        let document = try #require(try await store.document(mapID: "nyc-test", version: 1))
        let definition = try MapDefinition.parse(document)
        #expect(definition.stops.map(\.id) == ["a"])
        #expect(definition.rules.scoring.timeLimitSeconds == 7200)
        #expect(try await store.document(mapID: "nyc-test", version: 9) == nil)
    }

    @Test func installReportsProgress() async throws {
        let seen = Progress()
        try await store.install(bundle(assets: all), fetcher: fetcher()) { done, total in seen.record(done, total) }
        #expect(seen.steps == ["0/2", "1/2", "2/2"])
    }

    @Test func aCorruptDownloadIsRejectedAndTheInstallResumes() async throws {
        let fetcher = fetcher()
        await fetcher.serve(Data("truncated".utf8), at: "https://cdn.example/v1/lion-photo")
        await #expect(throws: BundleError.assetCorrupt(id: "lion-photo")) {
            try await store.install(bundle(assets: all), fetcher: fetcher)
        }
        let partial = try #require(try await store.installed(mapID: "nyc-test", version: 1))
        #expect(!partial.ready)
        #expect(partial.missingAssetIDs == ["lion-photo"])

        // Same size, different bytes: the checksum catches it.
        await fetcher.serve(Data("pretend this is a jpeX".utf8), at: "https://cdn.example/v1/lion-photo")
        await #expect(throws: BundleError.assetCorrupt(id: "lion-photo")) {
            try await store.install(bundle(assets: all), fetcher: fetcher)
        }

        await fetcher.serve(image, at: "https://cdn.example/v1/lion-photo")
        let installed = try await store.install(bundle(assets: all), fetcher: fetcher)
        #expect(installed.ready)
        // The audio was fetched once: the retries only fetched what was missing.
        #expect(await fetcher.fetched.filter { $0.hasSuffix("intro-audio") }.count == 1)
    }

    @Test func aFailedDownloadLeavesTheBundleNotReady() async throws {
        let empty = ScriptedFetcher([:])
        await #expect(throws: ScriptedFetcher.Missing.self) {
            try await store.install(bundle(assets: all), fetcher: empty)
        }
        let partial = try #require(try await store.installed(mapID: "nyc-test", version: 1))
        #expect(partial.missingAssetIDs == ["intro-audio", "lion-photo"])
    }

    @Test func anAssetSharedByTwoVersionsIsStoredOnce() async throws {
        try await store.install(bundle(version: 1, assets: all), fetcher: fetcher(version: 1))
        let second = fetcher(version: 2)
        let newPhoto = Data("a better photo".utf8)
        await second.serve(newPhoto, at: "https://cdn.example/v2/lion-photo")
        let v2: [(id: String, data: Data, required: Bool)] = [
            ("intro-audio", audio, true), ("lion-photo", newPhoto, true),
        ]
        let installed = try await store.install(bundle(version: 2, assets: v2), fetcher: second)
        #expect(installed.ready)
        // The audio is already on disk under its checksum, so only the new photo is downloaded.
        #expect(await second.fetched == ["https://cdn.example/v2/lion-photo"])

        let oldPhoto = try #require(try await store.assetFile(mapID: "nyc-test", version: 1, assetID: "lion-photo"))
        try await store.remove(mapID: "nyc-test", version: 1)
        #expect(try await store.installed(mapID: "nyc-test", version: 1) == nil)
        #expect(!FileManager.default.fileExists(atPath: oldPhoto.path))
        // The shared audio and the new photo are still there for version 2.
        #expect(try #require(try await store.installed(mapID: "nyc-test", version: 2)).ready)
    }

    @Test func anOptionalAssetCanBeStoredLater() async throws {
        try await store.install(bundle(assets: all), fetcher: fetcher())
        await #expect(throws: BundleError.assetCorrupt(id: "bonus-video")) {
            try await store.store(Data("wrong".utf8), mapID: "nyc-test", version: 1, assetID: "bonus-video")
        }
        await #expect(throws: BundleError.assetCorrupt(id: "nope")) {
            try await store.store(extra, mapID: "nyc-test", version: 1, assetID: "nope")
        }
        try await store.store(extra, mapID: "nyc-test", version: 1, assetID: "bonus-video")
        let file = try #require(try await store.assetFile(mapID: "nyc-test", version: 1, assetID: "bonus-video"))
        #expect(try Data(contentsOf: file) == extra)
    }

    @Test func somethingThatIsNotABundleIsRefused() async throws {
        await #expect(throws: BundleError.self) {
            try await store.install(Data(#"{"map_id":"x"}"#.utf8), fetcher: fetcher())
        }
    }

    @Test func assetExpiryIsParsedWithOrWithoutFractions() async throws {
        try await store.install(bundle(assets: []), fetcher: fetcher())
        let expires = try #require(try await store.assetsExpireAt(mapID: "nyc-test", version: 1))
        #expect(abs(expires.timeIntervalSince1970 - 1_796_799_600.5) < 0.01)
        #expect(BundleStore.date("2026-12-09T07:00:00Z")?.timeIntervalSince1970 == 1_796_799_600)
        #expect(BundleStore.date("tomorrow") == nil)
        #expect(try await store.assetsExpireAt(mapID: "nyc-test", version: 5) == nil)
    }
}

/// Collects progress callbacks, which arrive on the store's executor.
final class Progress: @unchecked Sendable {
    private let lock = NSLock()
    private var recorded: [String] = []

    func record(_ done: Int, _ total: Int) {
        lock.lock()
        defer { lock.unlock() }
        recorded.append("\(done)/\(total)")
    }

    var steps: [String] {
        lock.lock()
        defer { lock.unlock() }
        return recorded
    }
}
