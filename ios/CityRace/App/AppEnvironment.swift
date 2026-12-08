import AppFlow
import CityRaceAPI
import Foundation
import OfflineStore
import UIKit

/// Everything that lives as long as the app: the API client, the offline store and the flow model.
@MainActor
struct AppEnvironment {
    let model: AppModel
    let location = CurrentLocation()

    static func make() -> Result<AppEnvironment, any Error> {
        Result { try AppEnvironment() }
    }

    private init() throws {
        var support = try FileManager.default.url(
            for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true
        ).appendingPathComponent("CityRace", isDirectory: true)
        try FileManager.default.createDirectory(at: support, withIntermediateDirectories: true)
        // Bundles and assets can be downloaded again, so they stay out of device backups.
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? support.setResourceValues(values)

        let database = try OfflineDatabase(path: support.appendingPathComponent("cityrace.sqlite").path)
        let bundles = try BundleStore(
            database: database, assetsDirectory: support.appendingPathComponent("assets", isDirectory: true)
        )
        let client = CityRaceClient(
            transport: URLSessionTransport(), baseURL: AppConfig.apiBaseURL, tokens: KeychainTokenStore()
        )
        let device = DeviceInfo(
            deviceID: Self.deviceID(),
            platform: "ios",
            appVersion: Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String,
            osVersion: UIDevice.current.systemVersion
        )
        model = AppModel(client: client, bundles: bundles, assets: URLSessionAssetFetcher()) { device }
    }

    /// An id for this install, made up once. It is not tied to the hardware or to the person.
    private static func deviceID() -> String {
        let key = "CityRaceDeviceID"
        if let saved = UserDefaults.standard.string(forKey: key) { return saved }
        let fresh = UUID().uuidString.lowercased()
        UserDefaults.standard.set(fresh, forKey: key)
        return fresh
    }
}

/// Downloads bundle assets from their presigned links. `BundleStore` checks size and SHA-256.
struct URLSessionAssetFetcher: AssetFetcher {
    func fetch(_ url: URL) async throws -> Data {
        let (data, response) = try await URLSession.shared.data(from: url)
        guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
            throw URLError(.badServerResponse)
        }
        return data
    }
}
