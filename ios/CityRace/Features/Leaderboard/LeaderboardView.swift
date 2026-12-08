import AppFlow
import CityRaceAPI
import SwiftUI

/// The fastest races of one map version, alone or in teams, over a period the racer picks.
struct LeaderboardView: View {
    let model: AppModel
    let board: Board

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                Text("Leaderboard for version \(board.version)")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                Picker("Division", selection: division) {
                    ForEach(ResultText.divisions, id: \.0) { item in
                        Text(item.1).tag(item.0)
                    }
                }
                .pickerStyle(.segmented)
                Picker("Period", selection: period) {
                    ForEach(ResultText.periods, id: \.0) { item in
                        Text(item.1).tag(item.0)
                    }
                }
                .pickerStyle(.segmented)
                if model.state.busy {
                    ProgressView()
                        .frame(maxWidth: .infinity)
                }
                ErrorLine(state: model.state)

                if let page = board.page {
                    if page.entries.isEmpty {
                        Text("Nobody has finished this race yet. Be the first.")
                    }
                    ForEach(page.entries, id: \.raceID) { entry in
                        EntryRow(entry: entry, mine: entry.raceID == page.me?.raceID)
                    }
                    // The racer's own row, when it is further down than the page shows.
                    if let mine = page.me, !page.entries.contains(where: { $0.raceID == mine.raceID }) {
                        Text("Your best")
                            .font(.headline)
                            .padding(.top, 8)
                        EntryRow(entry: mine, mine: true)
                    }
                }
            }
            .padding(24)
        }
        .navigationTitle(board.mapTitle)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarLeading) {
                Button("Back") {
                    model.closeLeaderboard()
                }
            }
        }
    }

    private var division: Binding<String> {
        Binding(
            get: { board.division },
            set: { value in Task { await model.showLeaderboard(division: value) } }
        )
    }

    private var period: Binding<String> {
        Binding(
            get: { board.period },
            set: { value in Task { await model.showLeaderboard(period: value) } }
        )
    }
}

private struct EntryRow: View {
    let entry: LeaderboardEntry
    let mine: Bool

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            Text("\(entry.rank)")
                .font(.headline)
                .monospacedDigit()
            VStack(alignment: .leading, spacing: 2) {
                Text(mine ? "\(entry.name) (you)" : entry.name)
                    .fontWeight(mine ? .bold : .regular)
                if let detail = ResultText.detail(memberCount: entry.memberCount, penaltySeconds: entry.penaltySeconds)
                {
                    Text(detail)
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Text(ResultText.clock(entry.adjustedElapsedSeconds))
                .font(.headline)
                .monospacedDigit()
        }
        .accessibilityElement(children: .combine)
    }
}
