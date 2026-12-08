package app.cityrace.api

/** Where the session lives between launches. The app keeps it in private storage; tests keep it in memory. */
interface TokenStore {
    suspend fun load(): AuthTokens?

    /** Saves the session, or forgets it when [tokens] is null. */
    suspend fun save(tokens: AuthTokens?)
}

class MemoryTokenStore(private var tokens: AuthTokens? = null) : TokenStore {
    override suspend fun load(): AuthTokens? = tokens

    override suspend fun save(tokens: AuthTokens?) {
        this.tokens = tokens
    }
}

/** The server answered with a problem (any non-2xx status). Switch on `problem.code`. */
class ApiException(val problem: Problem) : Exception("${problem.status} ${problem.code}: ${problem.detail ?: problem.title}") {
    /** True when the same request may succeed later (server trouble or rate limiting), so offline sync should back off and retry. */
    val retryable: Boolean get() = problem.status >= 500 || problem.status == 429 || problem.status == 408
}

/** There is no session, or the server no longer accepts it: the player has to sign in again. */
class SignedOutException : Exception("not signed in")
