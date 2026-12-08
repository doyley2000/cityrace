package app.cityrace.api

import com.sun.net.httpserver.HttpServer
import java.io.IOException
import java.net.InetSocketAddress
import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** Real HTTP over loopback against the JDK's built-in server, so OkHttp itself is exercised. */
class OkHttpTransportTest {
    private lateinit var server: HttpServer
    private val seen = mutableListOf<String>()

    @BeforeEach
    fun start() {
        server = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        server.createContext("/") { exchange ->
            val body = exchange.requestBody.readBytes().toString(Charsets.UTF_8)
            val headers = exchange.requestHeaders
            seen +=
                "${exchange.requestMethod} ${exchange.requestURI} [${headers.getFirst(
                    "Content-Type"
                )}] [${headers.getFirst("Authorization")}] $body"
            if (exchange.requestURI.path == "/empty") {
                exchange.sendResponseHeaders(204, -1)
            } else {
                val answer = """{"echo":${body.length}}""".toByteArray()
                exchange.responseHeaders.add("ETag", "\"v1\"")
                exchange.sendResponseHeaders(if (exchange.requestURI.path == "/teapot") 418 else 200, answer.size.toLong())
                exchange.responseBody.use { it.write(answer) }
            }
            exchange.close()
        }
        server.start()
    }

    @AfterEach
    fun stop() = server.stop(0)

    private fun url(path: String) = "http://127.0.0.1:${server.address.port}$path"

    @Test
    fun `sends method, headers and body and returns status, lower-case headers and body`() = runBlocking {
        val transport = OkHttpTransport()
        val patch =
            transport.send(
                HttpRequest(
                    "PATCH",
                    url("/v1/me?x=1"),
                    mapOf("Content-Type" to "application/json", "Authorization" to "Bearer t"),
                    """{"a":1}""".toByteArray()
                )
            )
        assertEquals(200, patch.status)
        assertEquals("""{"echo":7}""", patch.text)
        assertEquals("\"v1\"", patch.headers["etag"])

        assertEquals(204, transport.send(HttpRequest("POST", url("/empty"))).status)
        assertEquals(418, transport.send(HttpRequest("GET", url("/teapot"))).status)
        assertEquals(204, transport.send(HttpRequest("DELETE", url("/empty"))).status)

        assertEquals(
            listOf(
                """PATCH /v1/me?x=1 [application/json; charset=utf-8] [Bearer t] {"a":1}""",
                "POST /empty [null] [null] ",
                "GET /teapot [null] [null] ",
                "DELETE /empty [null] [null] "
            ),
            seen.map { it.replace("[application/json]", "[application/json; charset=utf-8]") }
        )
    }

    @Test
    fun `no answer is an IOException`() {
        val port = server.address.port
        server.stop(0)
        assertThrows(IOException::class.java) { runBlocking { OkHttpTransport().send(HttpRequest("GET", "http://127.0.0.1:$port/")) } }
    }
}
