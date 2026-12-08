package app.cityrace.api

import java.io.IOException
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.suspendCancellableCoroutine
import okhttp3.Call
import okhttp3.Callback
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response

/** One HTTP exchange, small enough to script in tests. Header names of a response are lower-case. */
class HttpRequest(val method: String, val url: String, val headers: Map<String, String> = emptyMap(), val body: ByteArray? = null)

class HttpResponse(val status: Int, val headers: Map<String, String> = emptyMap(), val body: ByteArray = ByteArray(0)) {
    val text: String get() = body.toString(Charsets.UTF_8)
}

/** Sends a request. Throws `IOException` when no answer arrived; any answer, whatever its status, is returned. */
fun interface HttpTransport {
    suspend fun send(request: HttpRequest): HttpResponse
}

/** [HttpTransport] over OkHttp. Cancelling the coroutine cancels the call. */
class OkHttpTransport(private val client: OkHttpClient = OkHttpClient()) : HttpTransport {
    override suspend fun send(request: HttpRequest): HttpResponse {
        val builder = Request.Builder().url(request.url)
        var contentType: String? = null
        for ((name, value) in request.headers) {
            if (name.equals("content-type", ignoreCase = true)) contentType = value else builder.header(name, value)
        }
        val body = request.body?.toRequestBody(contentType?.toMediaType())
        // OkHttp insists on a body for POST, PUT and PATCH even when the API takes none.
        val needsBody = request.method in setOf("POST", "PUT", "PATCH")
        builder.method(request.method, body ?: if (needsBody) ByteArray(0).toRequestBody(null) else null)
        val call = client.newCall(builder.build())
        return suspendCancellableCoroutine { continuation ->
            continuation.invokeOnCancellation { call.cancel() }
            call.enqueue(
                object : Callback {
                    override fun onFailure(call: Call, e: IOException) {
                        if (continuation.isActive) continuation.resumeWithException(e)
                    }

                    override fun onResponse(call: Call, response: Response) {
                        try {
                            val answer =
                                response.use {
                                    HttpResponse(
                                        it.code,
                                        it.headers.names().associate { name -> name.lowercase() to it.headers[name].orEmpty() },
                                        it.body.bytes()
                                    )
                                }
                            if (continuation.isActive) continuation.resume(answer)
                        } catch (e: IOException) {
                            if (continuation.isActive) continuation.resumeWithException(e)
                        }
                    }
                }
            )
        }
    }
}
