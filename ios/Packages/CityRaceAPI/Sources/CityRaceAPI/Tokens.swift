import Foundation

/// Where the session lives between launches. The app keeps it in the keychain; tests keep it in memory.
public protocol TokenStore: Sendable {
    func load() async throws -> AuthTokens?
    /// Saves the session, or forgets it when `tokens` is nil.
    func save(_ tokens: AuthTokens?) async throws
}

public actor InMemoryTokenStore: TokenStore {
    private var tokens: AuthTokens?

    public init(_ tokens: AuthTokens? = nil) {
        self.tokens = tokens
    }

    public func load() -> AuthTokens? { tokens }

    public func save(_ tokens: AuthTokens?) {
        self.tokens = tokens
    }
}

public enum APIError: Error, Equatable, Sendable {
    /// The server answered with a problem (any non-2xx status). Switch on `problem.code`.
    case problem(Problem)
    /// There is no session, or the server no longer accepts it: the player has to sign in again.
    case signedOut
}

extension Problem {
    /// True when the same request may succeed later (server trouble or rate limiting), so offline sync
    /// should back off and retry.
    public var isRetryable: Bool { status >= 500 || status == 429 || status == 408 }
}
