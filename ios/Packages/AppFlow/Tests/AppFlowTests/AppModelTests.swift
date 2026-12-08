import CityRaceAPI
import Foundation
import OfflineStore
import Testing

@testable import AppFlow

/// One model wired to a fake server and a real (in-memory) offline store.
@MainActor
struct Harness {
    let server = FakeServer()
    let tokens = InMemoryTokenStore()
    let directory: TempDirectory
    let active = MemoryActiveRaceStore()
    let client: CityRaceClient
    let bundles: BundleStore
    let app: AppModel
    let here = Fix(lat: 40.75236, lng: -73.97744, accuracyM: 8, capturedAt: Date(timeIntervalSince1970: 1_796_731_230))

    init() throws {
        directory = try TempDirectory()
        client = CityRaceClient(
            transport: server,
            baseURL: URL(string: "http://api.test")!,
            tokens: tokens,
            now: { Date(timeIntervalSince1970: 1_796_731_200) }  // 2026-12-08T12:00:00Z
        )
        bundles = try BundleStore(database: try OfflineDatabase.inMemory(), assetsDirectory: directory.url)
        app = Self.model(client, bundles, server, active)
    }

    private static func model(
        _ client: CityRaceClient, _ bundles: BundleStore, _ server: FakeServer, _ active: MemoryActiveRaceStore
    ) -> AppModel {
        AppModel(client: client, bundles: bundles, assets: FakeAssets(server: server), activeRace: active) {
            DeviceInfo(deviceID: "device-1", platform: "ios")
        }
    }

    /// The app after it was killed and opened again: same device, a fresh model.
    func relaunched() -> AppModel { Self.model(client, bundles, server, active) }

    /// Signed in, downloaded and started alone.
    static func racing() async throws -> Harness {
        let harness = try await signedIn()
        harness.app.openMap(try harness.map)
        await harness.app.startSolo()
        await harness.app.download()
        await harness.app.start(location: harness.here)
        guard case .racing = harness.app.state.screen else { throw NotInLobby(screen: harness.app.state.screen) }
        return harness
    }

    static func signedIn() async throws -> Harness {
        let harness = try Harness()
        await harness.app.signInDev(email: "me@example.com", displayName: "Me")
        return harness
    }

    var lobby: Lobby {
        get throws {
            guard case .lobby(let lobby) = app.state.screen else { throw NotInLobby(screen: app.state.screen) }
            return lobby
        }
    }

    var map: MapCard {
        get throws {
            guard case .catalogue(let maps, _) = app.state.screen, let map = maps.first else {
                throw NotInLobby(screen: app.state.screen)
            }
            return map
        }
    }

    struct NotInLobby: Error { let screen: Screen }
}

private let captain = FakeServer.Member(id: "user-cap", name: "Cap", role: "captain", ready: true)

@MainActor @Test func aColdStartWithoutASessionShowsSignIn() async throws {
    let harness = try Harness()
    #expect(harness.app.state.screen == .loading)
    await harness.app.restore()
    #expect(harness.app.state.screen == .signIn)
    #expect(await harness.server.log.isEmpty)
}

@MainActor @Test func aColdStartWithASessionGoesStraightToTheCatalogue() async throws {
    let harness = try Harness()
    let session = try CityRaceJSON.decoder().decode(AuthTokens.self, from: Data(FakeServer.session.utf8))
    await harness.tokens.save(session)
    await harness.app.restore()
    #expect(try harness.map.mapID == "midtown")
    #expect(harness.app.state.user?.displayName == "Me")
}

@MainActor @Test func signingInLoadsTheCatalogueAndSigningOutForgetsTheSession() async throws {
    let harness = try await Harness.signedIn()
    #expect(try harness.map.title == "Midtown to the Park")
    #expect(!harness.app.state.busy)
    await harness.app.signOut()
    #expect(harness.app.state == AppState(screen: .signIn))
    #expect(await harness.tokens.load() == nil)
}

@MainActor @Test func aSoloRaceDownloadsThenStarts() async throws {
    let harness = try await Harness.signedIn()
    harness.app.openMap(try harness.map)
    await harness.app.startSolo()
    #expect(try harness.lobby.raceID == "race-1")
    #expect(try harness.lobby.team == nil)
    #expect(try harness.lobby.download == .notStarted)
    #expect(try !harness.lobby.canStart)

    await harness.app.download()
    #expect(try harness.lobby.download == .ready(bundleSHA256: FakeServer.bundleSHA(3)))
    #expect(try harness.lobby.canStart)
    #expect(try FileManager.default.contentsOfDirectory(atPath: harness.directory.url.path).count == 2)

    await harness.app.start(location: harness.here)
    guard case .racing(let racing) = harness.app.state.screen else {
        Issue.record("expected the race to be running, got \(harness.app.state)")
        return
    }
    #expect(racing.raceID == "race-1")
    #expect(racing.mapVersion == 3)
    #expect(racing.startedAt == Date(timeIntervalSince1970: 1_796_731_260))
    #expect(await !harness.server.log.contains { $0.contains("/ready") })
}

@MainActor @Test func aCaptainOpensTheTeamRaceAndIsMarkedReadyAfterTheDownload() async throws {
    let harness = try await Harness.signedIn()
    harness.app.openMap(try harness.map)
    await harness.app.createTeam(name: " The Testers ")
    #expect(try harness.lobby.team?.inviteCode == "ABC234")
    #expect(try harness.lobby.raceID == "race-1")
    #expect(try harness.lobby.isCaptain)
    #expect(try !harness.lobby.canStart)

    await harness.app.download()
    #expect(try harness.lobby.team?.members.first?.ready == true)
    #expect(try harness.lobby.canStart)
    // Ready goes to the server after the race exists, because creating the race clears it.
    let log = await harness.server.log
    let race = try #require(log.firstIndex(of: "POST /v1/races"))
    let ready = try #require(log.firstIndex(of: "PUT /v1/teams/team-1/ready"))
    #expect(race < ready)

    await harness.app.start(location: harness.here)
    guard case .racing(let racing) = harness.app.state.screen else {
        Issue.record("expected the race to be running, got \(harness.app.state)")
        return
    }
    // The teammates' names travel with the race, for the live pins on the race screen.
    #expect(racing.names == ["user-me": "Me"])
}

@MainActor @Test func aCaptainCannotStartWhileATeammateIsStillDownloading() async throws {
    let harness = try await Harness.signedIn()
    harness.app.openMap(try harness.map)
    await harness.app.createTeam(name: "The Testers")
    await harness.app.download()
    await harness.server.set { $0.members?.append(FakeServer.Member(id: "user-2", name: "Sam")) }
    await harness.app.refreshLobby()
    #expect(try harness.lobby.team?.members.count == 2)
    #expect(try !harness.lobby.canStart)

    // Even if the button were pressed, the server refuses and says who is missing.
    await harness.app.start(location: harness.here)
    #expect(try harness.lobby.raceID == "race-1")
    #expect(harness.app.state.error == "Sam has not downloaded this version yet")

    await harness.server.set { $0.members?[1].ready = true }
    await harness.app.refreshLobby()
    #expect(try harness.lobby.canStart)
}

@MainActor @Test func aMemberJoinsByCodeGetsReadyAndFollowsTheCaptainsStart() async throws {
    let harness = try await Harness.signedIn()
    await harness.server.set {
        $0.members = [captain]
        $0.activeRaceID = "race-1"
        $0.raceStatus = "lobby"
    }
    await harness.app.joinTeam(inviteCode: " abc234 ")
    #expect(try !harness.lobby.isCaptain)
    #expect(try harness.lobby.raceID == "race-1")
    #expect(try harness.lobby.team?.members.count == 2)

    await harness.app.download()
    #expect(try harness.lobby.team?.members.last?.ready == true)
    #expect(try !harness.lobby.canStart)  // only the captain starts

    // Members cannot read the race before it starts, so they watch the team.
    await harness.app.refreshLobby()
    #expect(try harness.lobby.raceID == "race-1")
    #expect(await !harness.server.log.contains("GET /v1/races/race-1"))

    await harness.server.set {
        $0.teamStatus = "racing"
        $0.raceStatus = "in_progress"
        $0.raceStartedAt = "2026-12-08T12:05:00Z"
    }
    await harness.app.refreshLobby()
    guard case .racing(let racing) = harness.app.state.screen else {
        Issue.record("expected the race to be running, got \(harness.app.state)")
        return
    }
    #expect(racing.startedAt == Date(timeIntervalSince1970: 1_796_731_500))
}

@MainActor @Test func aBundleAlreadyOnTheDeviceIsNotDownloadedAgain() async throws {
    let harness = try await Harness.signedIn()
    let map = try harness.map
    harness.app.openMap(map)
    await harness.app.startSolo()
    await harness.app.download()
    await harness.app.leave()
    #expect(await harness.server.log.contains("POST /v1/races/race-1/abandon"))
    #expect(try harness.map == map)

    await harness.server.set { $0.log = [] }
    harness.app.openMap(map)
    await harness.app.createTeam(name: "The Testers")
    #expect(try harness.lobby.download == .ready(bundleSHA256: FakeServer.bundleSHA(3)))
    #expect(try harness.lobby.canStart)
    let log = await harness.server.log
    #expect(!log.contains { $0.contains("/bundle") })
    #expect(log.contains("PUT /v1/teams/team-1/ready"))
}

@MainActor @Test func aDamagedDownloadIsReportedAndTheRetrySucceeds() async throws {
    let harness = try await Harness.signedIn()
    harness.app.openMap(try harness.map)
    await harness.app.startSolo()
    await harness.server.set { $0.corruptOnce = ["intro"] }
    await harness.app.download()
    #expect(try harness.lobby.download == .notStarted)
    #expect(harness.app.state.error == "A download did not arrive intact. Try again.")

    await harness.app.download()
    #expect(try harness.lobby.download == .ready(bundleSHA256: FakeServer.bundleSHA(3)))
    #expect(harness.app.state.error == nil)
}

@MainActor @Test func aBundleThatIsNotTheOneTheTeamRacesIsRefusedAndCanBeFetchedAgain() async throws {
    // The map was republished (version 3) after the captain opened the race on version 2.
    let harness = try await Harness.signedIn()
    await harness.server.set {
        $0.members = [captain]
        $0.activeRaceID = "race-1"
        $0.raceStatus = "lobby"
        $0.raceVersion = 2
    }
    await harness.app.joinTeam(inviteCode: "ABC234")
    await harness.app.download()
    #expect(try harness.lobby.download == .notStarted)
    #expect(harness.app.state.error == "that is not the bundle this team will race; download it again")
    #expect(try harness.lobby.team?.members.last?.ready == false)
}

@MainActor @Test func noConnectionIsSaidPlainlyAndNothingIsLost() async throws {
    let harness = try await Harness.signedIn()
    let map = try harness.map
    harness.app.openMap(map)
    await harness.server.set { $0.offline = true }
    await harness.app.startSolo()
    #expect(harness.app.state.screen == .mapDetail(map))
    #expect(harness.app.state.error == "No connection. Check your signal and try again.")
    #expect(!harness.app.state.busy)

    await harness.server.set { $0.offline = false }
    await harness.app.startSolo()
    #expect(try harness.lobby.raceID == "race-1")
    #expect(harness.app.state.error == nil)
}

@MainActor @Test func backgroundPollingFailuresStaySilent() async throws {
    let harness = try await Harness.signedIn()
    harness.app.openMap(try harness.map)
    await harness.app.createTeam(name: "The Testers")
    await harness.server.set { $0.offline = true }
    await harness.app.refreshLobby()
    #expect(harness.app.state.error == nil)
    #expect(try harness.lobby.team != nil)
}

@MainActor @Test func aSessionTheServerNoLongerAcceptsReturnsToSignIn() async throws {
    let harness = try await Harness.signedIn()
    await harness.server.set {
        $0.refuse["GET /v1/maps"] = (401, "unauthorized")
        $0.refuse["POST /v1/auth/refresh"] = (401, "unauthorized")
    }
    await harness.app.loadCatalogue()
    #expect(harness.app.state == AppState(screen: .signIn, error: "Please sign in again."))
}

@MainActor @Test func leavingATeamRemovesThisPlayerFromIt() async throws {
    let harness = try await Harness.signedIn()
    await harness.server.set { $0.members = [FakeServer.Member(id: "user-cap", name: "Cap", role: "captain")] }
    await harness.app.joinTeam(inviteCode: "ABC234")
    await harness.app.leave()
    #expect(await harness.server.log.contains("DELETE /v1/teams/team-1/members/user-me"))
    #expect(try harness.map.mapID == "midtown")
}

@MainActor @Test func anInviteCodeNobodyIssuedIsExplainedAndTheCatalogueStays() async throws {
    let harness = try await Harness.signedIn()
    await harness.server.set { $0.refuse["POST /v1/teams/join"] = (404, "invite_not_found") }
    await harness.app.joinTeam(inviteCode: "NOPE99")
    #expect(try harness.map.mapID == "midtown")
    #expect(harness.app.state.error != nil)
    #expect(!harness.app.state.busy)
}

@MainActor @Test func aRaceInPlayIsPickedUpAgainWithoutTheNetwork() async throws {
    let harness = try await Harness.racing()
    #expect(harness.active.load()?.users == ["user-me"])
    await harness.server.set { $0.offline = true }

    let again = harness.relaunched()
    await again.restore()
    guard case .racing(let racing) = again.state.screen else {
        Issue.record("expected the race to be picked up, got \(again.state)")
        return
    }
    #expect(racing.raceID == "race-1")
    #expect(racing.users == ["user-me"])
    #expect(again.state.error == nil)
}

@MainActor @Test func closingARaceThatIsOverReturnsToTheCatalogueAndForgetsIt() async throws {
    let harness = try await Harness.racing()
    await harness.app.closeRace()
    #expect(try harness.map.mapID == "midtown")
    #expect(harness.active.load() == nil)

    let again = harness.relaunched()
    await again.restore()
    guard case .catalogue = again.state.screen else {
        Issue.record("expected the catalogue, got \(again.state)")
        return
    }
}

@MainActor @Test func givingUpNeedsTheServerAndTheRaceGoesOnWithoutIt() async throws {
    let harness = try await Harness.racing()
    await harness.server.set { $0.offline = true }
    await harness.app.abandonRace()
    guard case .racing = harness.app.state.screen else {
        Issue.record("expected the race to go on, got \(harness.app.state)")
        return
    }
    #expect(harness.app.state.error == "No connection. Check your signal and try again.")
    #expect(harness.active.load() != nil)

    await harness.server.set { $0.offline = false }
    await harness.app.abandonRace()
    #expect(try harness.map.mapID == "midtown")
    #expect(await harness.server.log.contains("POST /v1/races/race-1/abandon"))
    #expect(harness.active.load() == nil)
}

@MainActor @Test func theResultOpensOnceTheServerHasTheFinish() async throws {
    let harness = try await Harness.racing()
    await harness.app.showResult()
    guard case .racing = harness.app.state.screen else {
        Issue.record("expected the race to stay, got \(harness.app.state)")
        return
    }
    #expect(harness.app.state.error == "The server has not confirmed your finish yet. Try again in a moment.")

    await harness.server.set { $0.raceStatus = "finished" }
    await harness.app.showResult()
    guard case .results(let results) = harness.app.state.screen else {
        Issue.record("expected the result, got \(harness.app.state)")
        return
    }
    #expect(results.result.rank == 2)
    #expect(results.result.splits.first?.elapsedSeconds == 100)
    #expect(harness.app.state.error == nil)
    // The race stays remembered until the racer leaves the result, so a killed app comes back to it.
    #expect(harness.active.load() != nil)

    await harness.app.closeRace()
    #expect(try harness.map.mapID == "midtown")
    #expect(harness.active.load() == nil)
}

@MainActor @Test func theLeaderboardOpensFromAResultInTheDivisionItWasRacedIn() async throws {
    let harness = try await Harness.racing()
    await harness.server.set {
        $0.raceStatus = "finished"
        $0.division = "team"
    }
    await harness.app.showResult()
    let results = harness.app.state.screen

    await harness.app.openLeaderboard()
    guard case .leaderboard(let board) = harness.app.state.screen else {
        Issue.record("expected the leaderboard, got \(harness.app.state)")
        return
    }
    #expect(board.division == "team")
    #expect(board.period == "all_time")
    #expect(board.page?.entries.map(\.name) == ["Fastest"])
    #expect(
        await harness.server.queries.last == ["version": "3", "division": "team", "period": "all_time", "limit": "50"])

    await harness.app.showLeaderboard(period: "week")
    guard case .leaderboard(let week) = harness.app.state.screen else {
        Issue.record("expected the leaderboard, got \(harness.app.state)")
        return
    }
    #expect(week.page?.period == "week")
    #expect(await harness.server.queries.last?["division"] == "team")

    harness.app.closeLeaderboard()
    #expect(harness.app.state.screen == results)
}

@MainActor @Test func theLeaderboardOpensFromAMapSaysWhenItCannotLoadAndGoesBack() async throws {
    let harness = try await Harness.signedIn()
    let map = try harness.map
    harness.app.openMap(map)
    await harness.server.set { $0.offline = true }
    await harness.app.openLeaderboard()
    guard case .leaderboard(let empty) = harness.app.state.screen else {
        Issue.record("expected the leaderboard, got \(harness.app.state)")
        return
    }
    #expect(empty.division == "solo")
    #expect(empty.page == nil)
    #expect(harness.app.state.error == "No connection. Check your signal and try again.")

    await harness.server.set { $0.offline = false }
    await harness.app.showLeaderboard(division: "team")
    guard case .leaderboard(let teams) = harness.app.state.screen else {
        Issue.record("expected the leaderboard, got \(harness.app.state)")
        return
    }
    #expect(teams.page?.division == "team")
    #expect(harness.app.state.error == nil)

    harness.app.closeLeaderboard()
    #expect(harness.app.state.screen == .mapDetail(map))
}

@Test func resultTextReadsTheWayTheScreensShowIt() {
    #expect(ResultText.clock(3725) == "1:02:05")
    #expect(ResultText.clock(-4) == "0:00:00")
    #expect(ResultText.split(elapsedSeconds: 760, splitSeconds: 250) == "0:12:40 (+0:04:10)")
    #expect(ResultText.split(elapsedSeconds: 760, splitSeconds: nil) == "0:12:40")
    #expect(ResultText.headline(rank: 3, eligible: true) == "Finished, rank 3")
    #expect(ResultText.headline(rank: nil, eligible: true) == "Finished")
    #expect(ResultText.headline(rank: nil, eligible: false) == "Finished, not ranked")
    #expect(ResultText.detail(memberCount: 4, penaltySeconds: 90) == "4 racers, +90 s penalties")
    #expect(ResultText.detail(memberCount: 1, penaltySeconds: 90) == "+90 s penalties")
    #expect(ResultText.detail(memberCount: nil, penaltySeconds: 0) == nil)
}
