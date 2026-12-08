import SwiftUI

@main
struct CityRaceApp: App {
    @State private var environment = AppEnvironment.make()

    var body: some Scene {
        WindowGroup {
            switch environment {
            case .success(let environment):
                RootView(model: environment.model, runner: environment.runner, location: environment.location)
            case .failure:
                // The local database could not be opened. Nothing else can work without it.
                ContentUnavailableView(
                    "CityRace could not start",
                    systemImage: "exclamationmark.triangle",
                    description: Text("Free up some storage, then open the app again.")
                )
            }
        }
    }
}
