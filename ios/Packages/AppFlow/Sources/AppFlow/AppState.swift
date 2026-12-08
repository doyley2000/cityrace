import CityRaceAPI
import Foundation

/// Everything the screens draw. Plain values, so the flow is tested without a simulator.
public struct AppState: Sendable, Equatable {
    public var user: User?
    public var screen: Screen = .loading
    /// A request is in flight; buttons are disabled meanwhile.
    public var busy = false
    /// A sentence for the player about the last thing that failed, if anything.
    public var error: String?

    public init(user: User? = nil, screen: Screen = .loading, busy: Bool = false, error: String? = nil) {
        self.user = user
        self.screen = screen
        self.busy = busy
        self.error = error
    }
}

public enum Screen: Sendable, Equatable {
    /// Looking for a saved session.
    case loading
    case signIn
    case catalogue(maps: [MapCard], loaded: Bool)
    case mapDetail(MapCard)
    case lobby(Lobby)
    /// The clock is running: the race screen plays it with a `RaceRunner`.
    case racing(Racing)
    /// After the finish: what the server made of the race.
    case results(Results)
    case leaderboard(Board)
}

/// Waiting to start: alone (`team` is nil) or with a team. Every racer downloads the bundle first;
/// in a team the captain starts once everyone is ready.
public struct Lobby: Sendable, Equatable {
    public var mapID: String
    public var mapTitle: String
    public var mapVersion: Int
    public var team: Team?
    /// The race to start. A team member only learns it once the captain has opened one.
    public var raceID: String?
    public var isCaptain = true
    public var download: Download = .notStarted

    public init(
        mapID: String,
        mapTitle: String,
        mapVersion: Int,
        team: Team? = nil,
        raceID: String? = nil,
        isCaptain: Bool = true,
        download: Download = .notStarted
    ) {
        self.mapID = mapID
        self.mapTitle = mapTitle
        self.mapVersion = mapVersion
        self.team = team
        self.raceID = raceID
        self.isCaptain = isCaptain
        self.download = download
    }

    public var everyoneReady: Bool { team?.members.allSatisfy(\.ready) ?? true }

    public var isDownloaded: Bool {
        if case .ready = download { return true }
        return false
    }

    /// Whether the Start button is enabled for this player.
    public var canStart: Bool { raceID != nil && isCaptain && isDownloaded && everyoneReady }
}

public enum Download: Sendable, Equatable {
    case notStarted
    case inProgress(done: Int, total: Int)
    /// The bundle and every asset the race needs offline are on the device.
    case ready(bundleSHA256: String)
}

public struct Racing: Sendable, Equatable, Codable {
    public var raceID: String
    public var mapID: String
    public var mapVersion: Int
    public var mapTitle: String
    public var startedAt: Date?
    /// Everyone racing: this player alone, or the whole team.
    public var users: [String]
    /// The racers' display names by user id, for the team's live pins.
    public var names: [String: String]

    public init(
        raceID: String,
        mapID: String,
        mapVersion: Int,
        mapTitle: String,
        startedAt: Date?,
        users: [String] = [],
        names: [String: String] = [:]
    ) {
        self.raceID = raceID
        self.mapID = mapID
        self.mapVersion = mapVersion
        self.mapTitle = mapTitle
        self.startedAt = startedAt
        self.users = users
        self.names = names
    }
}

/// What the server made of a finished race. `stopTitles` names the stops of the splits.
public struct Results: Sendable, Equatable {
    public var race: Racing
    public var result: RaceResult
    public var stopTitles: [String: String]

    public init(race: Racing, result: RaceResult, stopTitles: [String: String] = [:]) {
        self.race = race
        self.result = result
        self.stopTitles = stopTitles
    }
}

/// The fastest races of one map version. `division` is `solo` or `team`, `period` is `all_time`,
/// `month`, `week` or `day`; `page` is nil until it has loaded. Back returns to `origin`.
public struct Board: Sendable, Equatable {
    public var mapID: String
    public var mapTitle: String
    public var version: Int
    public var division = "solo"
    public var period = "all_time"
    public var page: Leaderboard?
    public var origin: BoardOrigin

    public init(
        mapID: String,
        mapTitle: String,
        version: Int,
        division: String = "solo",
        period: String = "all_time",
        page: Leaderboard? = nil,
        origin: BoardOrigin
    ) {
        self.mapID = mapID
        self.mapTitle = mapTitle
        self.version = version
        self.division = division
        self.period = period
        self.page = page
        self.origin = origin
    }
}

/// Where a leaderboard was opened from.
public enum BoardOrigin: Sendable, Equatable {
    case map(MapCard)
    case result(Results)
}

/// Remembers the race in play, so a cold start goes straight back to it without the network.
public protocol ActiveRaceStore: Sendable {
    func load() -> Racing?
    func save(_ race: Racing?)
}

/// An `ActiveRaceStore` that forgets when the process ends, for tests and previews.
public final class MemoryActiveRaceStore: ActiveRaceStore, @unchecked Sendable {
    private let lock = NSLock()
    private var race: Racing?

    public init() {}

    public func load() -> Racing? { lock.withLock { race } }

    public func save(_ race: Racing?) { lock.withLock { self.race = race } }
}
