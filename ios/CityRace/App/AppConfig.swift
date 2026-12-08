import Foundation

/// Build-time and launch-time settings. Nothing secret lives here (CLAUDE.md §9).
enum AppConfig {
    /// Where the API lives. A debug build talks to `make backend-run` on the same Mac; any build can be
    /// pointed elsewhere with the launch argument `-CityRaceAPIBaseURL https://...`.
    static var apiBaseURL: URL {
        if let override = UserDefaults.standard.string(forKey: "CityRaceAPIBaseURL"), let url = URL(string: override) {
            return url
        }
        return URL(string: isDebug ? "http://localhost:8080" : "https://api.cityrace.app") ?? URL(fileURLWithPath: "/")
    }

    /// Sign-in by email only exists on development servers (`AUTH_DEV_LOGIN_ENABLED`), so only debug
    /// builds offer it.
    static var devSignInEnabled: Bool { isDebug }

    private static var isDebug: Bool {
        #if DEBUG
            true
        #else
            false
        #endif
    }
}

/// `https://cityrace.app/join/ABC234`, as `Team.invite_url` gives it.
enum InviteLink {
    static func code(from url: URL) -> String? {
        let parts = url.pathComponents.filter { $0 != "/" }
        guard parts.count == 2, parts[0] == "join", !parts[1].isEmpty else { return nil }
        return parts[1]
    }
}
