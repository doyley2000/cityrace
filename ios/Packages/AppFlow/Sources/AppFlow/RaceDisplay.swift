import Foundation
import RaceEngine

/// A position reading, as the race needs it.
public struct Position: Sendable, Equatable {
    public var lat: Double
    public var lng: Double
    public var accuracyM: Double
    public var capturedAt: Date
    public var speedMps: Double?

    public init(lat: Double, lng: Double, accuracyM: Double, capturedAt: Date, speedMps: Double? = nil) {
        self.lat = lat
        self.lng = lng
        self.accuracyM = accuracyM
        self.capturedAt = capturedAt
        self.speedMps = speedMps
    }
}

/// Everything the race screen draws. Plain values, rebuilt after every action.
public struct RaceDisplay: Sendable, Equatable {
    public var title: String
    public var stops: [StopLine]
    /// The stop in play, or nil when there is none (finished, or waiting for the route to open).
    public var current: CurrentStop?
    /// The stops the map shows: every one that is not locked any more, and the locked ones too when
    /// the route reveals them.
    public var pins: [StopPin] = []
    public var penaltySeconds = 0
    public var bonusSeconds = 0
    /// Seconds the skip button would cost, or nil when skipping is not possible.
    public var skipPenaltySeconds: Int?
    public var timeLimitSeconds = 0
    /// Set once the race is finished on this device.
    public var finish: Finish?
    /// The server ended the race (abandoned or out of time).
    public var closed = false
    /// Actions the server has not confirmed yet.
    public var unsynced = 0
    /// A sentence about the last action.
    public var message: String?
    /// Milliseconds on the race clock when this was built; the clock on screen counts on from here.
    public var elapsedMs: Int64 = 0
    /// The map wants to know how the racer moves (walking, running, cycling, driving).
    public var recordsMotion = false
    /// What the stop just completed gives the racer to read, until they put it away.
    public var reward: Reward?
}

/// The completion cards of a stop the racer has just completed.
public struct Reward: Sendable, Equatable {
    public let stopID: String
    public let title: String
    public let cards: [StoryCard]
}

public struct StopLine: Sendable, Equatable, Identifiable {
    public let id: String
    public let title: String
    public let state: StopState
    public let penaltySeconds: Int
    /// A locked stop the map keeps secret until the racer gets to it.
    public let hidden: Bool
}

public struct CurrentStop: Sendable, Equatable {
    public let id: String
    public let title: String
    public let address: String?
    public let clue: String?
    /// The racer is at the stop and the challenge is open.
    public let unlocked: Bool
    /// Meters to the stop from the last position, when there is one.
    public let distanceM: Int?
    /// This racer has checked in but the team rule is not met yet.
    public let waitingForTeam: Bool
    /// Seconds "I'm here" would cost, or nil when it is not on offer from where the racer is.
    public let manualCheckinPenaltySeconds: Int?
    public let challenge: ChallengeDisplay?
    public let hints: [HintDisplay]
    /// The stop's story, shown once the racer is there.
    public let arrival: [StoryCard]
}

public struct ChallengeDisplay: Sendable, Equatable {
    public let type: String
    public let prompt: String
    public let answerFormat: String
    public let choices: [Choice]
    public let clues: [String]
    /// Nil when attempts are unlimited.
    public let attemptsLeft: Int?
    /// This racer has answered correctly; the team rule waits for the others.
    public let passed: Bool
}

public struct HintDisplay: Sendable, Equatable, Identifiable {
    public var id: Int { index }
    public let index: Int
    /// The hint, once paid for.
    public let text: String?
    public let penaltySeconds: Int
    /// A hint for the challenge cannot be bought before the stop is unlocked.
    public let available: Bool
}

public struct Finish: Sendable, Equatable {
    public let rawSeconds: Int
    public let penaltySeconds: Int
    public let bonusSeconds: Int
    public let adjustedSeconds: Int
}
