import AppFlow
import CityRaceAPI
import SwiftUI

/// What the server made of a finished race: the time that counts, the rank, and the time to each stop.
struct ResultsView: View {
    let model: AppModel
    let results: Results

    var body: some View {
        let race = results.result.race
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                VStack(alignment: .leading, spacing: 8) {
                    Text(ResultText.headline(rank: results.result.rank, eligible: race.leaderboardEligible))
                        .font(.largeTitle.bold())
                    if let adjusted = race.adjustedElapsedSeconds {
                        Text("Your time: \(ResultText.clock(adjusted))")
                            .font(.title2)
                    }
                    if let raw = race.rawElapsedSeconds {
                        Text("On the clock: \(ResultText.clock(raw))")
                    }
                    if race.penaltySeconds > 0 {
                        Text("Penalties: +\(race.penaltySeconds) s")
                    }
                    if race.bonusSeconds > 0 {
                        Text("Bonus: -\(race.bonusSeconds) s")
                    }
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color(.secondarySystemBackground), in: RoundedRectangle(cornerRadius: 12))

                if !results.result.splits.isEmpty {
                    Text("Stops")
                        .font(.headline)
                        .padding(.top, 8)
                    ForEach(results.result.splits, id: \.stopID) { split in
                        HStack {
                            Text(results.stopTitles[split.stopID] ?? split.stopID)
                                .frame(maxWidth: .infinity, alignment: .leading)
                            Text(
                                ResultText.split(elapsedSeconds: split.elapsedSeconds, splitSeconds: split.splitSeconds)
                            )
                            .font(.callout)
                            .monospacedDigit()
                            .foregroundStyle(.secondary)
                        }
                    }
                }
                if model.state.busy {
                    ProgressView()
                }
                ErrorLine(state: model.state)

                Button {
                    Task { await model.openLeaderboard() }
                } label: {
                    Text("Leaderboard")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.large)
                .padding(.top, 8)
                Button {
                    Task { await model.closeRace() }
                } label: {
                    Text("Back to the races")
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.bordered)
                .controlSize(.large)
            }
            .padding(24)
            .disabled(model.state.busy)
        }
        .navigationTitle(results.race.mapTitle)
        .navigationBarTitleDisplayMode(.inline)
    }
}
