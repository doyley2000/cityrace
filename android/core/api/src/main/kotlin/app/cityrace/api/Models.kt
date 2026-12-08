package app.cityrace.api

import java.time.Instant
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.descriptors.PrimitiveKind
import kotlinx.serialization.descriptors.PrimitiveSerialDescriptor
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.JsonObject

// DTOs for contracts/api.yaml, hand-written and round-tripped against responses recorded from the
// real server (CLAUDE.md §3.2). Enumerations stay strings so a value added in a later v1 release
// does not break decoding; the documented values are listed beside each field.

/** RFC 3339 UTC timestamps (CLAUDE.md §3.6). */
object InstantSerializer : KSerializer<Instant> {
    override val descriptor: SerialDescriptor = PrimitiveSerialDescriptor("Instant", PrimitiveKind.STRING)

    override fun serialize(encoder: Encoder, value: Instant) = encoder.encodeString(value.toString())

    override fun deserialize(decoder: Decoder): Instant = Instant.parse(decoder.decodeString())
}

typealias Timestamp =
    @Serializable(with = InstantSerializer::class)
    Instant

@Serializable
data class DeviceInfo(
    @SerialName("device_id") val deviceId: String,
    /** `ios`, `android` or `web`. Required by the contract, so it has no default that encoding would drop. */
    val platform: String,
    @SerialName("app_version") val appVersion: String? = null,
    @SerialName("os_version") val osVersion: String? = null
)

@Serializable
data class User(
    val id: String,
    @SerialName("display_name") val displayName: String,
    @SerialName("avatar_color") val avatarColor: String? = null,
    val email: String? = null,
    /** `player`, `editor`, `admin`. */
    val roles: List<String> = emptyList(),
    /** `apple`, `google`. */
    val providers: List<String> = emptyList(),
    @SerialName("created_at") val createdAt: Timestamp
)

@Serializable
data class AuthTokens(
    @SerialName("access_token") val accessToken: String,
    @SerialName("access_token_expires_at") val accessTokenExpiresAt: Timestamp,
    @SerialName("refresh_token") val refreshToken: String,
    val user: User,
    @SerialName("is_new_user") val isNewUser: Boolean = false
)

@Serializable
data class LatLng(val lat: Double, val lng: Double)

/** A location fix as the API takes it (`Fix`). */
@Serializable
data class Fix(
    val lat: Double,
    val lng: Double,
    @SerialName("accuracy_m") val accuracyM: Double,
    @SerialName("captured_at") val capturedAt: Timestamp,
    @SerialName("altitude_m") val altitudeM: Double? = null,
    @SerialName("speed_mps") val speedMps: Double? = null,
    @SerialName("heading_deg") val headingDeg: Double? = null
)

@Serializable
data class TeamRulesSummary(
    @SerialName("allow_solo") val allowSolo: Boolean? = null,
    @SerialName("max_size") val maxSize: Int? = null,
    /** `all_active_members`, `any_member`, `quorum`. */
    @SerialName("checkin_rule") val checkinRule: String? = null
)

@Serializable
data class MapCard(
    @SerialName("map_id") val mapId: String,
    val version: Int,
    /** `race` or `tour`. */
    val kind: String,
    val title: String,
    val summary: String? = null,
    val city: String,
    val neighborhoods: List<String> = emptyList(),
    /** `linear` or `nonlinear`. */
    @SerialName("route_mode") val routeMode: String,
    @SerialName("stop_count") val stopCount: Int,
    /** `easy`, `medium`, `hard`. */
    val difficulty: String? = null,
    @SerialName("estimated_duration_minutes") val estimatedDurationMinutes: Int? = null,
    @SerialName("estimated_distance_m") val estimatedDistanceM: Int? = null,
    val start: LatLng,
    /** Distance from the `near` point of the request, when one was given. */
    @SerialName("distance_m") val distanceM: Double? = null,
    @SerialName("cover_url") val coverUrl: String? = null,
    @SerialName("bundle_bytes") val bundleBytes: Long? = null,
    @SerialName("team_rules_summary") val teamRulesSummary: TeamRulesSummary? = null,
    @SerialName("availability_open_now") val availabilityOpenNow: Boolean? = null,
    @SerialName("best_time_seconds") val bestTimeSeconds: Int? = null
)

@Serializable
data class MapPage(val items: List<MapCard>, @SerialName("next_cursor") val nextCursor: String? = null)

@Serializable
data class BundleAssetRef(
    val id: String,
    val uri: String,
    val bytes: Long,
    val sha256: String,
    @SerialName("mime_type") val mimeType: String? = null,
    @SerialName("required_offline") val requiredOffline: Boolean
)

/** The bundle envelope. [document] stays raw JSON: the race engine parses it and the offline store keeps it. */
@Serializable
data class RaceBundle(
    @SerialName("map_id") val mapId: String,
    val version: Int,
    @SerialName("bundle_sha256") val bundleSha256: String,
    @SerialName("generated_at") val generatedAt: Timestamp,
    @SerialName("assets_expire_at") val assetsExpireAt: Timestamp,
    val document: JsonObject,
    val assets: List<BundleAssetRef> = emptyList(),
    @SerialName("total_bytes") val totalBytes: Long? = null
)

/** A downloaded bundle: the exact response [body] (what the offline store installs) beside its decoded [bundle]. */
data class BundleDownload(val body: String, val etag: String?, val bundle: RaceBundle)

@Serializable
data class TeamMember(
    @SerialName("user_id") val userId: String,
    @SerialName("display_name") val displayName: String,
    @SerialName("avatar_color") val avatarColor: String? = null,
    /** `captain` or `member`. */
    val role: String,
    val ready: Boolean,
    @SerialName("joined_at") val joinedAt: Timestamp
)

@Serializable
data class Team(
    val id: String,
    @SerialName("map_id") val mapId: String,
    val name: String,
    @SerialName("invite_code") val inviteCode: String,
    @SerialName("invite_url") val inviteUrl: String? = null,
    /** `lobby`, `racing`, `finished`, `disbanded`. */
    val status: String,
    @SerialName("max_size") val maxSize: Int,
    val members: List<TeamMember>,
    @SerialName("active_race_id") val activeRaceId: String? = null,
    @SerialName("created_at") val createdAt: Timestamp
)

@Serializable
data class StopProgress(
    @SerialName("stop_id") val stopId: String,
    /** `locked`, `visible`, `unlocked`, `completed`, `skipped`. */
    val state: String,
    @SerialName("unlocked_at") val unlockedAt: Timestamp? = null,
    /** `geofence`, `manual`, `proximity`, `team_rule`. */
    @SerialName("unlock_method") val unlockMethod: String? = null,
    @SerialName("completed_at") val completedAt: Timestamp? = null,
    val attempts: Int = 0,
    @SerialName("hints_used") val hintsUsed: Int = 0,
    @SerialName("penalty_seconds") val penaltySeconds: Int = 0,
    @SerialName("checkin_satisfied_user_ids") val checkinSatisfiedUserIds: List<String> = emptyList()
)

@Serializable
data class Penalty(
    val id: String,
    /** `hint`, `wrong_answer`, `skip`, `manual_checkin`, `movement_violation`, `admin_adjustment`. */
    val reason: String,
    val seconds: Int,
    @SerialName("stop_id") val stopId: String? = null,
    @SerialName("user_id") val userId: String? = null,
    @SerialName("source_event_id") val sourceEventId: String? = null,
    @SerialName("applied_at") val appliedAt: Timestamp
)

@Serializable
data class Violation(
    val id: String,
    @SerialName("user_id") val userId: String,
    val activity: String,
    /** `warn`, `time_penalty`, `disqualify_leaderboard`. */
    val action: String,
    @SerialName("started_at") val startedAt: Timestamp,
    @SerialName("duration_seconds") val durationSeconds: Int? = null,
    @SerialName("penalty_id") val penaltyId: String? = null
)

/** The server's authoritative race (`Race`, which includes every `RaceSummary` field). */
@Serializable
data class Race(
    val id: String,
    @SerialName("map_id") val mapId: String,
    @SerialName("map_version") val mapVersion: Int,
    @SerialName("map_title") val mapTitle: String? = null,
    @SerialName("team_id") val teamId: String? = null,
    /** `lobby`, `in_progress`, `finished`, `abandoned`, `timed_out`. */
    val status: String,
    @SerialName("started_at") val startedAt: Timestamp? = null,
    @SerialName("finished_at") val finishedAt: Timestamp? = null,
    @SerialName("adjusted_elapsed_seconds") val adjustedElapsedSeconds: Int? = null,
    @SerialName("participant_user_ids") val participantUserIds: List<String> = emptyList(),
    @SerialName("raw_elapsed_seconds") val rawElapsedSeconds: Int? = null,
    @SerialName("penalty_seconds") val penaltySeconds: Int = 0,
    @SerialName("bonus_seconds") val bonusSeconds: Int = 0,
    @SerialName("leaderboard_eligible") val leaderboardEligible: Boolean = true,
    /** `movement_disqualified`, `timed_out`, `abandoned`, `admin`. */
    @SerialName("ineligible_reason") val ineligibleReason: String? = null,
    @SerialName("time_limit_at") val timeLimitAt: Timestamp? = null,
    val stops: List<StopProgress> = emptyList(),
    val penalties: List<Penalty> = emptyList(),
    val violations: List<Violation> = emptyList(),
    @SerialName("sync_cursor") val syncCursor: String? = null
)

@Serializable
data class Split(
    @SerialName("stop_id") val stopId: String,
    @SerialName("elapsed_seconds") val elapsedSeconds: Int,
    @SerialName("split_seconds") val splitSeconds: Int? = null
)

@Serializable
data class RaceResult(
    val race: Race,
    /** Null when the race is not on the leaderboard. */
    val rank: Int? = null,
    /** `solo` or `team`. */
    val division: String? = null,
    val splits: List<Split> = emptyList()
)

@Serializable
data class LeaderboardEntry(
    val rank: Int,
    @SerialName("race_id") val raceId: String,
    val name: String,
    @SerialName("member_count") val memberCount: Int? = null,
    @SerialName("adjusted_elapsed_seconds") val adjustedElapsedSeconds: Int,
    @SerialName("raw_elapsed_seconds") val rawElapsedSeconds: Int? = null,
    @SerialName("penalty_seconds") val penaltySeconds: Int? = null,
    @SerialName("finished_at") val finishedAt: Timestamp
)

@Serializable
data class Leaderboard(
    @SerialName("map_id") val mapId: String,
    val version: Int,
    /** `solo` or `team`. */
    val division: String,
    /** `all_time`, `month`, `week`, `day`. */
    val period: String,
    @SerialName("total_entries") val totalEntries: Int? = null,
    val entries: List<LeaderboardEntry>,
    val me: LeaderboardEntry? = null,
    @SerialName("next_cursor") val nextCursor: String? = null
)

@Serializable
data class RealtimeTicket(val ticket: String, val url: String, @SerialName("expires_at") val expiresAt: Timestamp)

/** Where to PUT a media file (`UploadSlot`). Send [headers] exactly as given. */
@Serializable
data class UploadSlot(
    @SerialName("upload_id") val uploadId: String,
    val method: String,
    val url: String,
    val headers: Map<String, String> = emptyMap(),
    @SerialName("expires_at") val expiresAt: Timestamp,
    @SerialName("storage_key") val storageKey: String? = null
)
