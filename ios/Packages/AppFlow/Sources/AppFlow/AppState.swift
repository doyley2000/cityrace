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
    /// The clock is running. The race screen (I5) takes over from here.
    case racing(Racing)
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

public struct Racing: Sendable, Equatable {
    public var raceID: String
    public var mapID: String
    public var mapVersion: Int
    public var mapTitle: String
    public var startedAt: Date?

    public init(raceID: String, mapID: String, mapVersion: Int, mapTitle: String, startedAt: Date?) {
        self.raceID = raceID
        self.mapID = mapID
        self.mapVersion = mapVersion
        self.mapTitle = mapTitle
        self.startedAt = startedAt
    }
}
