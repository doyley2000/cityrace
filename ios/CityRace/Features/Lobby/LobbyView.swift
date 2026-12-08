import AppFlow
import CityRaceAPI
import SwiftUI

/// Waiting to start: download the race, see who is ready, and (the captain) start it.
struct LobbyView: View {
    let model: AppModel
    let location: CurrentLocation
    let lobby: Lobby

    @State private var locating = false

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                if let team = lobby.team {
                    teamSection(team)
                }
                downloadSection
                ErrorLine(state: model.state)
                startSection
                Button(role: .destructive) {
                    Task { await model.leave() }
                } label: {
                    Text(lobby.team == nil ? "Cancel this race" : "Leave team")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.bordered)
                .controlSize(.large)
                .disabled(model.state.busy)
            }
            .padding(24)
        }
        .navigationTitle(lobby.mapTitle)
        // Teammates joining, getting ready, and the captain starting all arrive by asking again.
        .task(id: lobby.team?.id) {
            guard lobby.team != nil else { return }
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(3))
                await model.refreshLobby()
            }
        }
    }

    @ViewBuilder
    private func teamSection(_ team: Team) -> some View {
        Text(team.name)
            .font(.title2.bold())
        HStack {
            Text("Invite code  \(team.inviteCode)")
                .font(.headline)
                .textSelection(.enabled)
            Spacer()
            ShareLink(
                "Share",
                item: "Join my CityRace team \"\(team.name)\": \(team.inviteURL ?? team.inviteCode)"
            )
        }
        if let link = team.inviteURL {
            DisclosureGroup("Show a QR code to scan") {
                InviteQRCode(link: link)
            }
        }
        ForEach(team.members, id: \.userID) { member in
            HStack {
                Text(member.displayName + (member.role == "captain" ? " (captain)" : ""))
                Spacer()
                Text(member.ready ? "ready" : "getting ready")
                    .foregroundStyle(member.ready ? Color.green : Color.secondary)
            }
        }
    }

    @ViewBuilder private var downloadSection: some View {
        switch lobby.download {
        case .notStarted:
            Button {
                Task { await model.download() }
            } label: {
                Text("Download the race")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .disabled(model.state.busy)
        case .inProgress(let done, let total):
            if total > 0 {
                ProgressView("Downloading \(done) of \(total) files", value: Double(done), total: Double(total))
            } else {
                ProgressView("Downloading")
            }
        case .ready:
            Label("Downloaded. You can play the whole race offline.", systemImage: "checkmark.circle")
                .font(.callout)
        }
    }

    @ViewBuilder private var startSection: some View {
        if lobby.isCaptain {
            Button {
                Task { await start() }
            } label: {
                Text(lobby.team == nil ? "Start" : "Start for everyone")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            .disabled(model.state.busy || locating || !lobby.canStart)
            if lobby.isDownloaded && !lobby.everyoneReady {
                Text("Waiting for teammates to finish downloading.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        } else {
            Text("The captain starts the race once everyone is ready.")
                .font(.callout)
        }
    }

    /// The server checks that the race starts at the start area, so a position comes first.
    private func start() async {
        locating = true
        defer { locating = false }
        guard let fix = await location.request() else {
            model.report("CityRace could not find where you are. Allow location access in Settings and try again.")
            return
        }
        await model.start(location: fix)
    }
}
