import AppFlow
import SwiftUI

/// Where the teammates are, on the race screen of a team race. Pins are shared with teammates only,
/// and only while the race is on (CLAUDE.md §4).
struct TeamSection: View {
    let team: TeamDisplay

    var body: some View {
        if !team.teammates.isEmpty || !team.notices.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                Text("Team")
                    .font(.headline)
                // Redrawn now and then, so "2 min ago" keeps moving while nobody does.
                TimelineView(.periodic(from: Date(), by: 15)) { context in
                    VStack(alignment: .leading, spacing: 4) {
                        ForEach(team.teammates) { teammate in
                            Text(TeamText.line(teammate, now: context.date))
                        }
                    }
                }
                if !team.connected && !team.teammates.isEmpty {
                    Text("Live positions are not updating right now. The race goes on.")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
                ForEach(team.notices, id: \.self) { notice in
                    Text(notice)
                        .font(.callout)
                        .foregroundStyle(.red)
                }
            }
            .padding(.top, 8)
        }
    }
}
