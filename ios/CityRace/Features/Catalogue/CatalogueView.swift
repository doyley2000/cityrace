import AppFlow
import CityRaceAPI
import SwiftUI

/// The races on offer, and a box for a teammate's invite code.
struct CatalogueView: View {
    let model: AppModel
    let maps: [MapCard]
    let loaded: Bool

    @State private var code = ""

    var body: some View {
        List {
            Section {
                HStack {
                    TextField("Invite code", text: $code)
                        .textInputAutocapitalization(.characters)
                        .autocorrectionDisabled()
                    Button("Join team") {
                        Task { await model.joinTeam(inviteCode: code) }
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(model.state.busy || code.count < 4)
                }
                ErrorLine(state: model.state)
            }
            Section("Races") {
                ForEach(maps, id: \.mapID) { map in
                    Button {
                        model.openMap(map)
                    } label: {
                        VStack(alignment: .leading, spacing: 4) {
                            Text(map.title)
                                .font(.headline)
                            Text(MapFacts.line(map))
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                            if let summary = map.summary {
                                Text(summary)
                                    .font(.footnote)
                                    .lineLimit(3)
                            }
                        }
                    }
                    .foregroundStyle(.primary)
                }
                if loaded && maps.isEmpty {
                    Text("No races are open near you yet.")
                } else if !loaded {
                    ProgressView()
                }
            }
        }
        .refreshable { await model.loadCatalogue() }
        .navigationTitle("Races")
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Menu(model.state.user?.displayName ?? "Account") {
                    Button("Sign out", role: .destructive) {
                        Task { await model.signOut() }
                    }
                }
            }
        }
    }
}

/// One race: what it is, and the two ways into it.
struct MapDetailView: View {
    let model: AppModel
    let map: MapCard

    @State private var teamName = ""

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text(MapFacts.line(map))
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                if let summary = map.summary {
                    Text(summary)
                }
                if map.availabilityOpenNow == false {
                    Text("This race is outside its opening hours right now.")
                        .font(.callout)
                }
                if model.state.busy {
                    ProgressView()
                }
                ErrorLine(state: model.state)

                if map.teamRulesSummary?.allowSolo != false {
                    Button {
                        Task { await model.startSolo() }
                    } label: {
                        Text("Race solo")
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.large)
                }
                TextField("Team name", text: $teamName)
                    .textFieldStyle(.roundedBorder)
                    .padding(.top, 12)
                Button {
                    Task { await model.createTeam(name: teamName) }
                } label: {
                    Text("Start a team")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.bordered)
                .controlSize(.large)
                .disabled(teamName.trimmingCharacters(in: .whitespaces).isEmpty)
                Button("Leaderboard") {
                    Task { await model.openLeaderboard() }
                }
                .padding(.top, 8)
            }
            .padding(24)
            .disabled(model.state.busy)
        }
        .navigationTitle(map.title)
        .navigationBarTitleDisplayMode(.large)
        .toolbar {
            ToolbarItem(placement: .topBarLeading) {
                Button("Races") {
                    Task { await model.backToCatalogue() }
                }
            }
        }
    }
}

enum MapFacts {
    /// "New York City · 4 stops · easy · 90 min · 3.4 km"
    static func line(_ map: MapCard) -> String {
        var facts = [map.city, "\(map.stopCount) stops"]
        if let difficulty = map.difficulty { facts.append(difficulty) }
        if let minutes = map.estimatedDurationMinutes { facts.append("\(minutes) min") }
        if let meters = map.estimatedDistanceM {
            facts.append(String(format: "%.1f km", Double(meters) / 1000))
        }
        return facts.joined(separator: " · ")
    }
}
