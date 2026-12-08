package app.cityrace.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/** JSON as the API speaks it: snake_case names are spelled out per field, unknown fields are ignored. */
val CityRaceJson: Json =
    Json {
        ignoreUnknownKeys = true
        explicitNulls = false
    }

/** RFC 9457 problem, the body of every error response (api.yaml `Problem`). */
@Serializable
data class Problem(
    val type: String = "about:blank",
    val title: String,
    val status: Int,
    /** Stable machine-readable code, e.g. `not_found`. Switch on this, never on [title]. */
    val code: String,
    val detail: String? = null,
    val instance: String? = null,
    @SerialName("request_id") val requestId: String? = null,
)
