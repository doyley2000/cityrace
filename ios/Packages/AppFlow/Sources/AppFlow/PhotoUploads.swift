import CityRaceAPI
import Foundation
import RaceEngine

/// Photos taken during a race, waiting to be uploaded. The files themselves are the queue: a photo
/// stays in `directory` until the server has it, so uploads survive a killed app and a dead zone.
/// The `challenge_attempt` that names the photo syncs on its own, before the upload (api.yaml).
public struct PhotoUploads: Sendable {
    private let directory: URL
    private let client: CityRaceClient
    private let transport: any HTTPTransport

    public init(directory: URL, client: CityRaceClient, transport: any HTTPTransport) {
        self.directory = directory
        self.client = client
        self.transport = transport
    }

    /// The file a new photo for `stopID` should be written to. Its media id is `mediaID`.
    public func file(raceID: String, stopID: String, mediaID: String) throws -> URL {
        let folder = directory.appendingPathComponent(raceID, isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        // Stop ids are slugs without dots, so the name splits back into its parts.
        return folder.appendingPathComponent("\(mediaID).\(stopID).jpg")
    }

    /// The photos of a race that still have to be uploaded.
    public func waiting(raceID: String) -> [URL] {
        let folder = directory.appendingPathComponent(raceID, isDirectory: true)
        let names = (try? FileManager.default.contentsOfDirectory(atPath: folder.path)) ?? []
        return names.filter { $0.hasSuffix(".jpg") }.sorted().map { folder.appendingPathComponent($0) }.filter {
            ((try? FileManager.default.attributesOfItem(atPath: $0.path)[.size] as? Int) ?? 0) > 0
        }
    }

    /// Uploads what is waiting and returns how many photos are left for another time. A photo that
    /// fails stays; one the server refuses for good (too large, wrong race) is dropped.
    @discardableResult
    public func upload(raceID: String) async -> Int {
        for file in waiting(raceID: raceID) where !Task.isCancelled {
            guard let bytes = try? Data(contentsOf: file) else { continue }
            let parts = file.deletingPathExtension().lastPathComponent.split(separator: ".", maxSplits: 1).map(
                String.init)
            let request = Request(
                raceID: raceID,
                mediaID: parts[0],
                stopID: parts.count > 1 ? parts[1] : nil,
                capturedAt: modified(file),
                bytes: bytes
            )
            do {
                let slot = try await self.slot(request)
                guard let url = URL(string: slot.url) else { continue }
                let response = try await transport.send(
                    HTTPRequest(method: slot.method, url: url, headers: slot.headers, body: bytes))
                if (200..<300).contains(response.status) {
                    // Asking again is how the server notices that the file has landed.
                    _ = try await self.slot(request)
                    try? FileManager.default.removeItem(at: file)
                }
            } catch APIError.problem(let problem) {
                if !problem.isRetryable, Self.permanent.contains(problem.status) {
                    try? FileManager.default.removeItem(at: file)
                }
            } catch {
                // No connection or no session: the photo waits.
            }
        }
        return waiting(raceID: raceID).count
    }

    private struct Request {
        let raceID: String
        let mediaID: String
        let stopID: String?
        let capturedAt: Date
        let bytes: Data
    }

    private func slot(_ request: Request) async throws -> UploadSlot {
        try await client.createMediaUpload(
            raceID: request.raceID,
            mediaID: request.mediaID,
            kind: "challenge_photo",
            mimeType: "image/jpeg",
            bytes: request.bytes.count,
            capturedAt: request.capturedAt,
            sha256: sha256Hex([UInt8](request.bytes)),
            stopID: request.stopID
        )
    }

    private func modified(_ file: URL) -> Date {
        let attributes = try? FileManager.default.attributesOfItem(atPath: file.path)
        return (attributes?[.modificationDate] as? Date) ?? Date()
    }

    /// Refusals that sending the same photo again cannot change.
    private static let permanent: Set<Int> = [403, 404, 409, 413, 415]
}
