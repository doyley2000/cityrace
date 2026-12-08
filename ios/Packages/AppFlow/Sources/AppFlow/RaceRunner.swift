import CityRaceAPI
import Foundation
import Observation
import OfflineStore

/// `SyncEngine`'s way to the server: the signed-in client.
public struct ClientSyncTransport: SyncTransport {
    private let client: CityRaceClient

    public init(client: CityRaceClient) {
        self.client = client
    }

    public func sync(raceID: UUID, body: Data) async throws -> Data {
        try await client.sync(raceID: raceID.uuidString.lowercased(), body: body)
    }
}

/// Runs the race in play: feeds positions to the `RaceSession`, shows its display, and keeps the
/// server in step in the background. Player actions never wait for the network (CLAUDE.md §4):
/// the display changes once they are stored on the device, and the sync follows.
@MainActor
@Observable
public final class RaceRunner {
    /// The race on screen; nil while none is open.
    public private(set) var display: RaceDisplay?

    private let client: CityRaceClient
    private let bundles: BundleStore
    private let database: OfflineDatabase
    private let sync: SyncEngine
    private let photos: PhotoUploads
    private let monotonicMs: @Sendable () -> Int64
    private let wallClock: @Sendable () -> Date
    private let teamLink: TeamLink?

    /// Where the teammates are, while a team race is on screen. Empty for a solo race.
    public var team: TeamDisplay { teamLink?.display ?? TeamDisplay() }

    /// The racer's switch for letting the team see where they are.
    public func setSharing(_ on: Bool) async {
        await teamLink?.setSharing(on)
    }

    /// What Core Motion says the racer is doing (see `MotionActivity`). Ignored when no race is in play.
    public func onActivity(_ activity: String, confidence: String) async {
        try? await session?.onActivity(activity, confidence: confidence)
    }

    private var session: RaceSession?
    private var clock: AnchoredClock?
    private var raceID = ""
    private var map: (id: String, version: Int)?

    public init(
        client: CityRaceClient,
        bundles: BundleStore,
        database: OfflineDatabase,
        sync: SyncEngine,
        photos: PhotoUploads,
        monotonicMs: @escaping @Sendable () -> Int64,
        wallClock: @escaping @Sendable () -> Date = { Date() },
        teamLink: TeamLink? = nil
    ) {
        self.client = client
        self.bundles = bundles
        self.database = database
        self.sync = sync
        self.photos = photos
        self.monotonicMs = monotonicMs
        self.wallClock = wallClock
        self.teamLink = teamLink
    }

    /// Milliseconds on the race clock, for the timer on screen.
    public func elapsedMs() -> Int64 { clock?.nowMs() ?? 0 }

    /// Plays `race` for the racer `me` until the task is cancelled. Returns false at once when the
    /// race's bundle is not on this device or cannot be read.
    public func run(race: Racing, me: String, positions: AsyncStream<Position>) async -> Bool {
        guard let id = UUID(uuidString: race.raceID),
            let document = (try? await bundles.document(mapID: race.mapID, version: race.mapVersion)) ?? nil
        else { return false }
        let now = wallClock()
        let anchored = AnchoredClock(
            startedAtMs: Self.ms(race.startedAt ?? now), wallNowMs: Self.ms(now), monotonicMs: monotonicMs)
        let opened: RaceSession
        do {
            opened = try await RaceSession(
                raceID: id,
                me: me,
                users: race.users.isEmpty ? [me] : race.users,
                document: document,
                database: database,
                clock: { anchored.nowMs() },
                wallClock: wallClock
            )
        } catch {
            return false
        }
        session = opened
        clock = anchored
        raceID = race.raceID
        map = (race.mapID, race.mapVersion)
        display = await opened.display
        defer {
            session = nil
            map = nil
            clock = nil
            display = nil
        }
        // Teammates' progress and a race ended by the server arrive by asking.
        let every: Duration = race.users.count > 1 ? .seconds(10) : .seconds(30)
        let changed: @MainActor @Sendable () async -> Void = { [weak self] in await self?.syncNow() }
        await withTaskGroup(of: Void.self) { group in
            group.addTask { [weak self] in
                for await position in positions {
                    await self?.moved(position, in: opened)
                }
            }
            group.addTask { [weak self] in
                while !Task.isCancelled {
                    await self?.syncNow()
                    try? await Task.sleep(for: every)
                }
            }
            // The socket only carries pins and "something changed": every fact still comes from sync.
            if let link = self.teamLink, race.users.count > 1 {
                group.addTask {
                    await link.run(raceID: race.raceID, me: me, names: race.names, onRaceChanged: changed)
                }
            }
            await group.waitForAll()
        }
        return true
    }

    private func moved(_ position: Position, in opened: RaceSession) async {
        teamLink?.onPosition(position)
        let shown = try? await opened.onPosition(position)
        show(shown, from: opened)
    }

    public func select(_ stopID: String) async {
        await act(thenSync: false) { try await $0.select(stopID) }
    }

    /// The racer has read what the completed stop gave them.
    public func dismissReward() async {
        await act(thenSync: false) { try await $0.dismissReward() }
    }

    /// The file of a picture or an audio of the map in play, or nil when it is not on this device.
    public func assetFile(_ assetID: String) async -> URL? {
        guard let map else { return nil }
        return (try? await bundles.assetFile(mapID: map.id, version: map.version, assetID: assetID)) ?? nil
    }

    public func checkInManually() async {
        await act { try await $0.checkInManually() }
    }

    public func answer(text: String = "", choiceID: String = "") async {
        await act { try await $0.answer(text: text, choiceID: choiceID) }
    }

    public func useHint(_ index: Int) async {
        await act { try await $0.useHint(index) }
    }

    public func skip() async {
        await act { try await $0.skip() }
    }

    /// Where the camera should write a photo for the stop in play, and the media id that names it.
    public func newPhoto() -> (mediaID: String, file: URL)? {
        guard session != nil, let stop = display?.current, stop.challenge?.type == "photo" else { return nil }
        let mediaID = UUIDv7.next().uuidString.lowercased()
        guard let file = try? photos.file(raceID: raceID, stopID: stop.id, mediaID: mediaID) else { return nil }
        return (mediaID, file)
    }

    /// The camera has written the photo of `mediaID`: it answers the photo challenge.
    public func photoTaken(mediaID: String) async {
        await act { try await $0.answer(mediaID: mediaID) }
    }

    private func act(
        thenSync: Bool = true, _ action: @Sendable (RaceSession) async throws -> RaceDisplay
    ) async {
        guard let current = session else { return }
        show(try? await action(current), from: current)
        if thenSync { await syncNow() }
    }

    private func show(_ shown: RaceDisplay?, from source: RaceSession) {
        if let shown, session === source { display = shown }
    }

    /// Sends what is waiting and takes the server's view of the race. Failing is fine: everything
    /// stays on the device and goes with the next sync.
    public func syncNow() async {
        guard let current = session else { return }
        let id = raceID
        var snapshot: Data?
        var rejected: [RejectedEvent] = []
        var reachable = true
        do {
            let summary = try await sync.drain(raceID: current.raceID)
            snapshot = summary.race
            rejected = summary.rejected
        } catch APIError.problem {
            // The server refused the batch as a whole, usually because the race has ended. Its snapshot says.
        } catch {
            reachable = false
        }
        if reachable, snapshot == nil { snapshot = try? await client.raceSnapshot(id) }
        if reachable, let snapshot {
            show(try? await current.reconcile(snapshot, rejected: rejected), from: current)
            await photos.upload(raceID: id)
        }
        show(try? await current.refreshed(), from: current)
    }

    private static func ms(_ date: Date) -> Int64 { Int64((date.timeIntervalSince1970 * 1000).rounded()) }
}
