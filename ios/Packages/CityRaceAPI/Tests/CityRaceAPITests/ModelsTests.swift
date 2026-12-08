import Foundation
import Testing

@testable import CityRaceAPI

@Test func decodesASession() throws {
    let session = try Fixtures.decode(AuthTokens.self, "auth")
    #expect(session.accessToken == "fixture-access-token-1")
    #expect(session.user.displayName == "Racer One")
    #expect(session.user.roles == ["player"])
    #expect(session.isNewUser == true)
    #expect(session.accessTokenExpiresAt.timeIntervalSince(session.user.createdAt) == 15 * 60)
}

@Test func decodesTheCatalogue() throws {
    let page = try Fixtures.decode(MapPage.self, "maps")
    #expect(page.items.count == 1)
    let card = try #require(page.items.first)
    #expect(card.mapID == "fixture-open-all-hours")
    #expect(card.routeMode == "linear")
    #expect(card.stopCount == 4)
    #expect(card.start == LatLng(lat: 40.75235, lng: -73.97745))
    #expect(card.distanceM != nil)
    #expect(card.coverURL?.hasPrefix("http") == true)
}

@Test func decodesABundleEnvelope() throws {
    let info = try Fixtures.decode(BundleInfo.self, "bundle")
    #expect(info.bundleSHA256.count == 64)
    #expect(!info.assets.isEmpty)
    #expect(info.assets.allSatisfy { $0.sha256.count == 64 && $0.bytes > 0 })
    #expect(info.assetsExpireAt > info.generatedAt)
}

@Test func decodesATeamInTheLobby() throws {
    let team = try Fixtures.decode(Team.self, "team-ready")
    #expect(team.status == "lobby")
    #expect(team.inviteCode.count == 6)
    #expect(team.members.count == 1)
    let captain = try #require(team.members.first)
    #expect(captain.role == "captain")
    #expect(captain.ready)
    #expect(captain.avatarColor == "#3366CC")
    // The team was marked ready after its race was created, so the open race is named.
    #expect(team.activeRaceID?.count == 36)
}

@Test func decodesARaceInTheLobbyAndAfterTheStart() throws {
    let lobby = try Fixtures.decode(Race.self, "race-lobby")
    #expect(lobby.status == "lobby")
    #expect(lobby.startedAt == nil)
    #expect(lobby.stops.map(\.state) == ["visible", "locked", "locked", "locked"])

    let started = try Fixtures.decode(Race.self, "race-started")
    #expect(started.status == "in_progress")
    let start = try #require(started.startedAt)
    let limit = try #require(started.timeLimitAt)
    #expect(limit.timeIntervalSince(start) == 4 * 3600)
    #expect(started.penalties == nil)
}

@Test func decodesTheFinishedRaceWithItsPenaltiesAndSplits() throws {
    let result = try Fixtures.decode(RaceResult.self, "result")
    let race = result.race
    #expect(race.status == "finished")
    #expect(race.penaltySeconds == 750)
    #expect(race.adjustedElapsedSeconds == (race.rawElapsedSeconds ?? 0) + race.penaltySeconds - race.bonusSeconds)
    #expect(race.stops.map(\.state) == ["completed", "completed", "skipped", "completed"])
    #expect(race.penalties?.map(\.reason) == ["wrong_answer", "hint", "skip"])
    #expect(race.penalties?.map(\.seconds) == [30, 120, 600])
    #expect(race.stops.first?.unlockMethod == "geofence")
    #expect(race.stops.first?.checkinSatisfiedUserIDs == race.participantUserIDs)
    #expect(result.rank == 1)
    #expect(result.division == "team")
    #expect(result.splits.map(\.stopID) == ["grand-central-clock", "nypl-lions", "bethesda-angel"])
    #expect(result.splits.last?.elapsedSeconds == race.rawElapsedSeconds)
}

@Test func decodesAnAbandonedRaceAsIneligible() throws {
    let race = try Fixtures.decode(Race.self, "race-abandoned")
    #expect(race.status == "abandoned")
    #expect(!race.leaderboardEligible)
    #expect(race.ineligibleReason == "abandoned")
    #expect(race.teamID == nil)
}

@Test func decodesTheLeaderboardWithMyOwnRow() throws {
    let board = try Fixtures.decode(Leaderboard.self, "leaderboard")
    #expect(board.totalEntries == 1)
    #expect(board.entries.first?.name == "The Fixtures")
    #expect(board.me == board.entries.first)
    #expect(board.me?.adjustedElapsedSeconds == 795)
    #expect(board.nextCursor == nil)
}

@Test func decodesARealtimeTicket() throws {
    let ticket = try Fixtures.decode(RealtimeTicket.self, "ticket")
    #expect(ticket.url.hasPrefix("ws"))
    #expect(ticket.expiresAt > Date(timeIntervalSince1970: 1_767_225_600))
}

@Test func readsTimestampsWithAndWithoutFractionalSeconds() throws {
    struct Stamp: Decodable { let at: Date }
    let whole = try CityRaceJSON.decoder().decode(Stamp.self, from: Data(#"{"at":"2026-12-08T07:50:58Z"}"#.utf8))
    let fraction = try CityRaceJSON.decoder().decode(Stamp.self, from: Data(#"{"at":"2026-12-08T07:50:58.250Z"}"#.utf8))
    #expect(fraction.at.timeIntervalSince(whole.at) == 0.25)
    #expect(throws: DecodingError.self) {
        try CityRaceJSON.decoder().decode(Stamp.self, from: Data(#"{"at":"yesterday"}"#.utf8))
    }
}

@Test func writesAFixTheWayTheAPITakesIt() throws {
    let fix = Fix(lat: 40.75, lng: -73.97, accuracyM: 8, capturedAt: Date(timeIntervalSince1970: 1_796_716_258))
    let json = String(decoding: try CityRaceJSON.encoder().encode(fix), as: UTF8.self)
    #expect(json == #"{"accuracy_m":8,"captured_at":"2026-12-08T07:50:58Z","lat":40.75,"lng":-73.97}"#)
}
