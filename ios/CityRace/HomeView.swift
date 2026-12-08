import RaceEngine
import SwiftUI

/// Placeholder home screen. Sign-in, the catalogue and the team lobby arrive in I4.
struct HomeView: View {
    var body: some View {
        VStack(spacing: 12) {
            Text("CityRace")
                .font(.largeTitle.bold())
            Text("Race the city. Learn its stories.")
                .font(.body)
                .foregroundStyle(.secondary)
            Text("Map schema v\(RaceEngineInfo.schemaMajorVersion)")
                .font(.footnote)
                .foregroundStyle(.tertiary)
        }
        .padding(24)
    }
}

#Preview {
    HomeView()
}
