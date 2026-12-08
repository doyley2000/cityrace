import AppFlow
import SwiftUI

/// Draws whichever screen the flow model is on.
struct RootView: View {
    let model: AppModel
    let location: CurrentLocation

    var body: some View {
        NavigationStack {
            screen
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        }
        .task { await model.restore() }
        .onOpenURL { url in
            guard let code = InviteLink.code(from: url) else { return }
            Task { await model.joinTeam(inviteCode: code) }
        }
    }

    @ViewBuilder private var screen: some View {
        switch model.state.screen {
        case .loading:
            ProgressView()
                .frame(maxHeight: .infinity)
        case .signIn:
            SignInView(model: model)
        case .catalogue(let maps, let loaded):
            CatalogueView(model: model, maps: maps, loaded: loaded)
        case .mapDetail(let map):
            MapDetailView(model: model, map: map)
        case .lobby(let lobby):
            LobbyView(model: model, location: location, lobby: lobby)
        case .racing(let racing):
            RacingPlaceholderView(racing: racing)
        }
    }
}

/// The last thing that went wrong, in the model's own words.
struct ErrorLine: View {
    let state: AppState

    var body: some View {
        if let error = state.error {
            Text(error)
                .font(.callout)
                .foregroundStyle(.red)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityLabel("Problem: \(error)")
        }
    }
}

/// The clock is running. The race screen (I5) replaces this.
struct RacingPlaceholderView: View {
    let racing: Racing

    var body: some View {
        VStack(spacing: 12) {
            Text(racing.mapTitle)
                .font(.title.bold())
            Text("The race is on.")
                .font(.title3)
            if let startedAt = racing.startedAt {
                Text(startedAt, style: .timer)
                    .font(.system(.largeTitle, design: .monospaced))
            }
            Text("The race screen arrives with the next milestone.")
                .font(.footnote)
                .foregroundStyle(.secondary)
        }
        .padding(24)
    }
}
