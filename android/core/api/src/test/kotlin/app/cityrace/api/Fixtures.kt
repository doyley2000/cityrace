package app.cityrace.api

/**
 * Responses recorded from the real backend (`backend/cmd/api` against Postgres and MinIO) while
 * one player ran a whole team race: sign in, catalogue, bundle, team, ready, start, three syncs,
 * result and leaderboard. Tokens and presigned signatures were replaced with placeholders.
 */
object Fixtures {
    fun text(name: String): String =
        checkNotNull(Fixtures::class.java.getResource("/fixtures/$name.json")) { "no fixture $name" }.readText()

    fun bytes(name: String): ByteArray = text(name).toByteArray()
}

/** A transport that answers from a script and remembers what it was sent. */
class ScriptedTransport(private val answer: suspend (HttpRequest) -> HttpResponse) : HttpTransport {
    val requests = mutableListOf<HttpRequest>()

    override suspend fun send(request: HttpRequest): HttpResponse {
        synchronized(requests) { requests += request }
        return answer(request)
    }

    companion object {
        fun ok(fixture: String, status: Int = 200, headers: Map<String, String> = emptyMap()) =
            HttpResponse(status, headers, Fixtures.bytes(fixture))
    }
}

val HttpRequest.path: String get() = url.substringAfter("://").substringAfter('/', "").let { "/$it" }
val HttpRequest.bodyText: String get() = body?.toString(Charsets.UTF_8).orEmpty()
