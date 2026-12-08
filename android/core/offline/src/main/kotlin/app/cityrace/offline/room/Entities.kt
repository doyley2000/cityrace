package app.cityrace.offline.room

import androidx.room.ColumnInfo
import androidx.room.Entity
import androidx.room.ForeignKey
import androidx.room.Index
import androidx.room.PrimaryKey

@Entity(tableName = "bundle", primaryKeys = ["map_id", "version"])
data class BundleEntity(
    @ColumnInfo(name = "map_id") val mapId: String,
    val version: Int,
    @ColumnInfo(name = "bundle_sha256") val bundleSha256: String,
    val document: String,
    @ColumnInfo(name = "assets_expire_at") val assetsExpireAt: String
)

@Entity(
    tableName = "bundle_asset",
    primaryKeys = ["map_id", "version", "asset_id"],
    foreignKeys = [
        ForeignKey(
            entity = BundleEntity::class,
            parentColumns = ["map_id", "version"],
            childColumns = ["map_id", "version"],
            onDelete = ForeignKey.CASCADE
        )
    ]
)
data class BundleAssetEntity(
    @ColumnInfo(name = "map_id") val mapId: String,
    val version: Int,
    @ColumnInfo(name = "asset_id") val assetId: String,
    val sha256: String,
    val bytes: Long,
    @ColumnInfo(name = "mime_type") val mimeType: String?,
    @ColumnInfo(name = "required_offline") val requiredOffline: Boolean
)

/** [status] is `pending`, `synced` or `rejected`; a verdict is final. */
@Entity(tableName = "outbox", indices = [Index("race_id", "status", "monotonic_ms", "event_id")])
data class OutboxEntity(
    @PrimaryKey @ColumnInfo(name = "event_id") val eventId: String,
    @ColumnInfo(name = "race_id") val raceId: String,
    @ColumnInfo(name = "monotonic_ms") val monotonicMs: Long,
    val payload: String,
    val status: String = "pending",
    @ColumnInfo(name = "rejection_code") val rejectionCode: String? = null
)

@Entity(tableName = "breadcrumb", indices = [Index("race_id", "synced", "id")])
data class BreadcrumbEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0,
    @ColumnInfo(name = "race_id") val raceId: String,
    val t: Long,
    val lat: Double,
    val lng: Double,
    val acc: Double,
    val spd: Double?,
    val synced: Boolean = false
)

@Entity(tableName = "motion", indices = [Index("race_id", "synced", "id")])
data class MotionEntity(
    @PrimaryKey(autoGenerate = true) val id: Long = 0,
    @ColumnInfo(name = "race_id") val raceId: String,
    @ColumnInfo(name = "t_start") val tStart: Long,
    @ColumnInfo(name = "t_end") val tEnd: Long,
    val activity: String,
    val confidence: String,
    val synced: Boolean = false
)

@Entity(tableName = "race_state")
data class RaceStateEntity(@PrimaryKey @ColumnInfo(name = "race_id") val raceId: String, val state: String)
