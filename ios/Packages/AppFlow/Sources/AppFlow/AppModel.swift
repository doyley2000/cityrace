import CityRaceAPI
import Foundation
import Observation
import OfflineStore

/// The path from a cold start to a running race: session, catalogue, lobby, download, ready, start.
/// It owns `state`; the views only draw it and call back in here.
///
/// What the server expects, learned against the real backend:
/// - creating a team race clears every member's ready flag, so ready is (re)sent after the race exists;
/// - only the captain can read a team race before it starts, so members follow the team instead;
/// - a team race starts only when every member is ready with the bundle of the race's version.
@MainActor
@Observable
public final class AppModel {
    public private(set) var state = AppState()

    private let client: CityRaceClient
    private let bundles: BundleStore
    private let assets: any AssetFetcher
    private let activeRace: any ActiveRaceStore
    private let device: @Sendable () -> DeviceInfo

    public init(
        client: CityRaceClient,
        bundles: BundleStore,
        assets: any AssetFetcher,
        activeRace: any ActiveRaceStore = MemoryActiveRaceStore(),
        device: @escaping @Sendable () -> DeviceInfo
    ) {
        self.client = client
        self.bundles = bundles
        self.assets = assets
        self.activeRace = activeRace
        self.device = device
    }

    // MARK: Session

    /// Picks up a saved session, or shows sign-in.
    public func restore() async {
        let user = (try? await client.session()) ?? nil
        guard let user else {
            state = AppState(screen: .signIn)
            return
        }
        // A race in play comes first, and needs no network: its bundle is on the device.
        if let race = activeRace.load(), race.users.contains(user.id),
            (try? await bundles.installed(mapID: race.mapID, version: race.mapVersion)) != nil
        {
            state = AppState(user: user, screen: .racing(race))
            return
        }
        state = AppState(user: user, screen: .catalogue(maps: [], loaded: false))
        await loadCatalogue()
    }

    public func signInWithApple(identityToken: String, nonce: String, fullName: String?) async {
        let device = device()
        await signIn {
            try await self.client.signInWithApple(
                identityToken: identityToken, nonce: nonce, fullName: fullName, device: device
            ).user
        }
    }

    public func signInWithGoogle(idToken: String, nonce: String?) async {
        let device = device()
        await signIn { try await self.client.signInWithGoogle(idToken: idToken, nonce: nonce, device: device).user }
    }

    /// Development servers only.
    public func signInDev(email: String, displayName: String?) async {
        let name = displayName?.trimmingCharacters(in: .whitespaces)
        await signIn {
            try await self.client.signInDev(
                email: email.trimmingCharacters(in: .whitespaces),
                displayName: (name?.isEmpty ?? true) ? nil : name
            ).user
        }
    }

    private func signIn(_ call: @escaping () async throws -> User) async {
        await attempt {
            let user = try await call()
            self.state = AppState(user: user, screen: .catalogue(maps: [], loaded: false), busy: true)
            try await self.fetchCatalogue(near: nil)
        }
    }

    public func signOut() async {
        // Signing out works offline: the session is forgotten on this device either way.
        try? await client.signOut()
        state = AppState(screen: .signIn)
    }

    /// Shows a problem that happened outside this class, such as a failed Apple sign-in.
    public func report(_ message: String?) {
        state.error = message
    }

    // MARK: Catalogue

    public func loadCatalogue(near: LatLng? = nil) async {
        await attempt { try await self.fetchCatalogue(near: near) }
    }

    private func fetchCatalogue(near: LatLng?) async throws {
        let page = try await client.maps(near: near, limit: 50)
        if case .catalogue = state.screen { state.screen = .catalogue(maps: page.items, loaded: true) }
    }

    public func openMap(_ map: MapCard) {
        state.screen = .mapDetail(map)
        state.error = nil
    }

    /// Back from a map's page to the catalogue. Leaving a lobby is `leave()`.
    public func backToCatalogue() async {
        state.screen = .catalogue(maps: [], loaded: false)
        state.error = nil
        await loadCatalogue()
    }

    // MARK: Lobby

    /// Races alone: the race exists at once and starts as soon as the bundle is on the device.
    public func startSolo() async {
        await attempt {
            guard case .mapDetail(let map) = self.state.screen else { return }
            let race = try await self.client.createRace(mapID: map.mapID, mapVersion: map.version)
            try await self.enterLobby(
                Lobby(mapID: map.mapID, mapTitle: map.title, mapVersion: race.mapVersion, raceID: race.id))
        }
    }

    /// Starts a team as its captain and opens the team's race, so members can get ready straight away.
    public func createTeam(name: String) async {
        await attempt {
            guard case .mapDetail(let map) = self.state.screen else { return }
            let team = try await self.client.createTeam(
                mapID: map.mapID, name: name.trimmingCharacters(in: .whitespaces))
            // Show the team even if opening the race fails; refreshLobby retries it.
            try await self.enterLobby(Lobby(mapID: map.mapID, mapTitle: map.title, mapVersion: map.version, team: team))
            try await self.openTeamRace()
        }
    }

    /// Joins a team by its invite code (typed, or from an invite link).
    public func joinTeam(inviteCode: String) async {
        await attempt {
            let code = inviteCode.trimmingCharacters(in: .whitespaces).uppercased()
            let team = try await self.client.joinTeam(inviteCode: code)
            let map = try await self.client.map(team.mapID)
            let me = self.state.user?.id
            let captain = team.members.contains { $0.userID == me && $0.role == "captain" }
            try await self.enterLobby(
                Lobby(
                    mapID: map.mapID,
                    mapTitle: map.title,
                    mapVersion: map.version,
                    team: team,
                    raceID: team.activeRaceID,
                    isCaptain: captain
                )
            )
        }
    }

    private func enterLobby(_ lobby: Lobby) async throws {
        var lobby = lobby
        if let installed = try await bundles.installed(mapID: lobby.mapID, version: lobby.mapVersion), installed.ready {
            lobby.download = .ready(bundleSHA256: installed.bundleSHA256)
        }
        state.screen = .lobby(lobby)
        try await sendReady()
    }

    private func openTeamRace() async throws {
        guard let lobby = lobby, let team = lobby.team, lobby.isCaptain, lobby.raceID == nil else { return }
        let race = try await client.createRace(mapID: lobby.mapID, mapVersion: lobby.mapVersion, teamID: team.id)
        updateLobby {
            $0.raceID = race.id
            $0.mapVersion = race.mapVersion
        }
        try await sendReady()
    }

    /// Downloads the bundle and every asset the race needs offline, verifies them, and (in a team) tells
    /// the server this player is ready. Safe to call again after a failure: finished files are kept.
    public func download() async {
        await attempt {
            guard let lobby = self.lobby, !lobby.isDownloaded else { return }
            self.updateLobby { $0.download = .inProgress(done: 0, total: 0) }
            do {
                guard let bundle = try await self.client.bundle(mapID: lobby.mapID, version: lobby.mapVersion) else {
                    throw BundleError.malformed("a bundle request without an ETag cannot answer 304")
                }
                let installed = try await self.bundles.install(bundle.body, fetcher: self.assets) { done, total in
                    Task { @MainActor in self.noteProgress(done: done, total: total) }
                }
                guard installed.ready else { throw BundleError.malformed("assets are missing after install") }
                self.updateLobby { $0.download = .ready(bundleSHA256: installed.bundleSHA256) }
            } catch {
                self.updateLobby { $0.download = .notStarted }
                throw error
            }
            try await self.sendReady()
        }
    }

    private func noteProgress(done: Int, total: Int) {
        updateLobby { lobby in
            // Progress reports arrive asynchronously; never step back from "ready".
            if case .inProgress = lobby.download { lobby.download = .inProgress(done: done, total: total) }
        }
    }

    /// Tells the server this player has the bundle. Only teams track readiness, and only once the race exists.
    private func sendReady() async throws {
        guard let lobby = lobby, let team = lobby.team, case .ready(let sha) = lobby.download else { return }
        if lobby.raceID == nil && team.activeRaceID == nil { return }
        let me = state.user?.id
        if team.members.contains(where: { $0.userID == me && $0.ready }) { return }
        do {
            let updated = try await client.setReady(teamID: team.id, ready: true, bundleSHA256: sha)
            updateLobby { $0.team = updated }
        } catch APIError.problem(let problem) where problem.code == "bundle_mismatch" {
            // The race pins another version than the one on this device (the map was republished in
            // between). Members cannot read the pinned version yet, so offer the download again.
            updateLobby { $0.download = .notStarted }
            throw APIError.problem(problem)
        }
    }

    /// Polled while the lobby is on screen: who is ready, and whether the captain has started.
    public func refreshLobby() async {
        await attempt(quiet: true) {
            guard let before = self.lobby?.team else { return }
            let team = try await self.client.team(before.id)
            self.updateLobby {
                $0.team = team
                $0.raceID = $0.raceID ?? team.activeRaceID
            }
            if team.status == "racing", let raceID = team.activeRaceID {
                self.racing(try await self.client.race(raceID))
                return
            }
            try await self.openTeamRace()
            try await self.sendReady()
        }
    }

    /// Starts the clock from where the player stands. The server checks the start area and team readiness.
    public func start(location: Fix) async {
        await attempt {
            guard let raceID = self.lobby?.raceID else { return }
            self.racing(try await self.client.startRace(raceID, location: location))
        }
    }

    private func racing(_ race: Race) {
        guard let lobby = lobby, race.status == "in_progress" else { return }
        var users = race.participantUserIDs
        if users.isEmpty, let me = state.user?.id { users = [me] }
        let racing = Racing(
            raceID: race.id,
            mapID: race.mapID,
            mapVersion: race.mapVersion,
            mapTitle: race.mapTitle ?? lobby.mapTitle,
            startedAt: race.startedAt,
            users: users
        )
        activeRace.save(racing)
        state.screen = .racing(racing)
    }

    /// The race is over (finished, timed out or closed by the server): back to the catalogue.
    public func closeRace() async {
        guard case .racing = state.screen else { return }
        activeRace.save(nil)
        state.screen = .catalogue(maps: [], loaded: false)
        state.error = nil
        await loadCatalogue()
    }

    /// Gives up the race in play. This needs the server, so it fails without a connection and the race goes on.
    public func abandonRace() async {
        guard case .racing(let racing) = state.screen else { return }
        var abandoned = false
        await attempt {
            _ = try await self.client.abandonRace(racing.raceID)
            abandoned = true
        }
        if abandoned { await closeRace() }
    }

    /// Leaves the lobby: a solo race is abandoned, a team is left (the server passes the captaincy on).
    public func leave() async {
        await attempt {
            guard let lobby = self.lobby else { return }
            if let team = lobby.team, let me = self.state.user?.id {
                try await self.client.removeMember(teamID: team.id, userID: me)
            } else if let raceID = lobby.raceID {
                _ = try await self.client.abandonRace(raceID)
            }
            self.state.screen = .catalogue(maps: [], loaded: false)
            try await self.fetchCatalogue(near: nil)
        }
    }

    // MARK: Plumbing

    private var lobby: Lobby? {
        if case .lobby(let lobby) = state.screen { return lobby }
        return nil
    }

    private func updateLobby(_ change: (inout Lobby) -> Void) {
        guard case .lobby(var lobby) = state.screen else { return }
        change(&lobby)
        state.screen = .lobby(lobby)
    }

    /// Runs one user action: marks the state busy, and turns every expected failure into a sentence in
    /// `state.error`. A quiet action (background polling) neither shows busy nor replaces the error.
    private func attempt(quiet: Bool = false, _ action: () async throws -> Void) async {
        if !quiet {
            state.busy = true
            state.error = nil
        }
        do {
            try await action()
        } catch APIError.signedOut {
            state = AppState(screen: .signIn, error: "Please sign in again.")
            return
        } catch APIError.problem(let problem) {
            if !quiet { state.error = problem.detail ?? problem.title }
        } catch BundleError.assetCorrupt {
            state.error = "A download did not arrive intact. Try again."
        } catch BundleError.malformed {
            state.error = "This race could not be read. Update the app and try again."
        } catch is CancellationError {
            // The screen went away; nothing to say.
        } catch {
            if !quiet { state.error = "No connection. Check your signal and try again." }
        }
        if !quiet { state.busy = false }
    }
}
