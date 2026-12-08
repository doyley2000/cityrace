package app.cityrace.api

import java.io.IOException
import java.util.concurrent.atomic.AtomicInteger
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.ReceiveChannel
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener

/** A racer's live position (realtime.json `Pin`). Shared with teammates only, never stored by the server. */
@Serializable
data class Pin(
    val lat: Double,
    val lng: Double,
    @SerialName("accuracy_m") val accuracyM: Double,
    @SerialName("heading_deg") val headingDeg: Double? = null,
    @SerialName("speed_mps") val speedMps: Double? = null,
    val activity: String? = null,
    @SerialName("battery_pct") val batteryPct: Int? = null,
    @SerialName("captured_at") val capturedAt: Timestamp
)

/** One racer of the team as the socket sees them (realtime.json `MemberPin`). */
@Serializable
data class MemberPin(
    @SerialName("user_id") val userId: String,
    @SerialName("display_name") val displayName: String? = null,
    /** `online`, `stale`, `offline`, `paused` or `inactive`. */
    val presence: String,
    val pin: Pin? = null
)

/** What the server said, reduced to what the app acts on. */
sealed interface RealtimeEvent {
    data class Welcome(val heartbeatSeconds: Int, val pinMinIntervalSeconds: Int) : RealtimeEvent

    data class Snapshot(val members: List<MemberPin>) : RealtimeEvent

    data class PinUpdated(val userId: String, val pin: Pin) : RealtimeEvent

    data class Presence(val userId: String, val presence: String) : RealtimeEvent

    /**
     * A fact that sync already committed has changed (a stop unlocked or completed, check-in
     * progress, the race's state). The socket is never the source of truth: sync to read it.
     */
    data class RaceChanged(val type: String) : RealtimeEvent

    /** A movement rule fired for [userId]. [action] is `warn`, `time_penalty` or `disqualify_leaderboard`. */
    data class MovementNotice(val userId: String, val activity: String, val action: String, val penaltySeconds: Int?) : RealtimeEvent

    data class Failure(val code: String, val message: String) : RealtimeEvent
}

/** A decoded server frame: its team sequence number, when it carries one, and what it means. */
data class RealtimeFrame(val seq: Long?, val event: RealtimeEvent)

/** Reads and writes the frames of `contracts/realtime.json` (subprotocol `cityrace.v1`). */
object RealtimeCodec {
    const val SUBPROTOCOL = "cityrace.v1"

    /** Null for anything that is not a frame this build knows: unknown types are ignored (CLAUDE.md §3.3). */
    fun decode(text: String): RealtimeFrame? {
        val frame =
            try {
                CityRaceJson.parseToJsonElement(text) as? JsonObject
            } catch (_: SerializationException) {
                null
            } ?: return null
        val payload = frame["payload"] as? JsonObject ?: return null
        val event =
            try {
                when (val type = (frame["type"] as? JsonPrimitive)?.content) {
                    "session.welcome" -> RealtimeEvent.Welcome(
                        heartbeatSeconds = payload.int("heartbeat_interval_seconds") ?: return null,
                        pinMinIntervalSeconds = payload.int("pin_min_interval_seconds") ?: return null
                    )
                    "pin.snapshot" -> RealtimeEvent.Snapshot(CityRaceJson.decodeFromJsonElement(payload.getValue("members")))
                    "pin.updated" -> RealtimeEvent.PinUpdated(
                        payload.string("user_id") ?: return null,
                        CityRaceJson.decodeFromJsonElement(payload.getValue("pin"))
                    )
                    "member.presence" -> RealtimeEvent.Presence(
                        payload.string("user_id") ?: return null,
                        payload.string("presence") ?: return null
                    )
                    "team.checkin_progress", "team.stop_unlocked", "team.stop_completed", "race.state" -> RealtimeEvent.RaceChanged(type)
                    "movement.notice" -> RealtimeEvent.MovementNotice(
                        userId = payload.string("user_id") ?: return null,
                        activity = payload.string("activity") ?: return null,
                        action = payload.string("action") ?: return null,
                        penaltySeconds = payload.int("penalty_seconds")
                    )
                    "error" -> RealtimeEvent.Failure(payload.string("code").orEmpty(), payload.string("message").orEmpty())
                    else -> return null
                }
            } catch (_: SerializationException) {
                return null
            } catch (_: NoSuchElementException) {
                return null
            }
        return RealtimeFrame((frame["seq"] as? JsonPrimitive)?.longOrNull, event)
    }

    /** The first frame of every connection. [lastSeq] asks for the team events missed since then. */
    fun hello(id: String, at: Timestamp, raceId: String, lastSeq: Long?, device: DeviceInfo): String = envelope(
        "session.hello",
        id,
        at,
        buildJsonObject {
            put("race_id", raceId)
            lastSeq?.let { put("last_seq", it) }
            putJsonObject("client") {
                put("platform", device.platform)
                put("app_version", device.appVersion ?: "0")
                put("device_id", device.deviceId)
            }
        }
    )

    /** Fields the phone does not know (heading, activity, battery) are left out, not sent as null. */
    fun pinUpdate(id: String, at: Timestamp, pin: Pin): String =
        envelope("pin.update", id, at, CityRaceJson.encodeToJsonElement(pin) as JsonObject)

    /** The racer's privacy switch: [paused] stops their position reaching the team. */
    fun pinPause(id: String, at: Timestamp, paused: Boolean): String =
        envelope("pin.pause", id, at, buildJsonObject { put("paused", paused) })

    fun ping(id: String, at: Timestamp): String = envelope("ping", id, at, JsonObject(emptyMap()))

    private fun envelope(type: String, id: String, at: Timestamp, payload: JsonObject): String = buildJsonObject {
        put("v", 1)
        put("type", type)
        put("id", id)
        put("ts", at.toString())
        put("payload", payload)
    }.toString()

    private fun JsonObject.string(name: String): String? = (this[name] as? JsonPrimitive)?.takeIf { it.isString }?.content

    private fun JsonObject.int(name: String): Int? = (this[name] as? JsonPrimitive)?.intOrNull
}

/** One open socket. [incoming] ends when the connection does; [closeCode] then says why, when the server said. */
interface RealtimeSocket {
    val incoming: ReceiveChannel<String>

    /** The WebSocket close code, once [incoming] has ended. Null when the connection just dropped. */
    val closeCode: Int?

    /** False when the frame could not be queued because the socket is closing. */
    fun send(text: String): Boolean

    fun close()
}

/** Opens a socket to a ticket's URL. Throws `IOException` when it cannot be opened. */
fun interface RealtimeConnector {
    suspend fun connect(url: String): RealtimeSocket
}

/** [RealtimeConnector] over OkHttp's WebSocket. */
class OkHttpRealtimeConnector(private val client: OkHttpClient = OkHttpClient()) : RealtimeConnector {
    override suspend fun connect(url: String): RealtimeSocket {
        val opened = CompletableDeferred<Unit>()
        val frames = Channel<String>(Channel.UNLIMITED)
        val code = AtomicInteger(NONE)
        val request = Request.Builder().url(url).header("Sec-WebSocket-Protocol", RealtimeCodec.SUBPROTOCOL).build()
        val socket =
            client.newWebSocket(
                request,
                object : WebSocketListener() {
                    override fun onOpen(webSocket: WebSocket, response: Response) {
                        opened.complete(Unit)
                    }

                    override fun onMessage(webSocket: WebSocket, text: String) {
                        frames.trySend(text)
                    }

                    override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                        webSocket.close(NORMAL, null)
                    }

                    override fun onClosed(webSocket: WebSocket, closedWith: Int, reason: String) {
                        code.set(closedWith)
                        frames.close()
                    }

                    override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                        opened.completeExceptionally(t as? IOException ?: IOException(t))
                        frames.close()
                    }
                }
            )
        try {
            opened.await()
        } catch (e: CancellationException) {
            socket.cancel()
            throw e
        }
        return object : RealtimeSocket {
            override val incoming: ReceiveChannel<String> = frames
            override val closeCode: Int? get() = code.get().takeIf { it != NONE }

            override fun send(text: String): Boolean = socket.send(text)

            override fun close() {
                socket.close(NORMAL, null)
            }
        }
    }

    private companion object {
        const val NORMAL = 1000
        const val NONE = 0
    }
}
