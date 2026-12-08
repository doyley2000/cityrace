package app.cityrace.offline.room

import androidx.room.Dao
import androidx.room.Insert
import androidx.room.OnConflictStrategy
import androidx.room.Query
import androidx.room.Transaction

@Dao
abstract class BundleDao {
    @Insert
    protected abstract suspend fun insert(bundle: BundleEntity)

    @Insert
    protected abstract suspend fun insert(assets: List<BundleAssetEntity>)

    /** Deleting a bundle deletes its manifest (foreign key cascade). */
    @Query("DELETE FROM bundle WHERE map_id = :mapId AND version = :version")
    abstract suspend fun delete(mapId: String, version: Int)

    @Transaction
    open suspend fun replace(bundle: BundleEntity, assets: List<BundleAssetEntity>) {
        delete(bundle.mapId, bundle.version)
        insert(bundle)
        insert(assets)
    }

    @Query("SELECT * FROM bundle WHERE map_id = :mapId AND version = :version")
    abstract suspend fun find(mapId: String, version: Int): BundleEntity?

    @Query("SELECT * FROM bundle_asset WHERE map_id = :mapId AND version = :version ORDER BY asset_id")
    abstract suspend fun assets(mapId: String, version: Int): List<BundleAssetEntity>

    @Query("SELECT DISTINCT sha256 FROM bundle_asset")
    abstract suspend fun allSha256(): List<String>
}

@Dao
interface OutboxDao {
    @Insert(onConflict = OnConflictStrategy.IGNORE)
    suspend fun insert(event: OutboxEntity)

    @Query("SELECT * FROM outbox WHERE race_id = :raceId AND status = 'pending' ORDER BY monotonic_ms, event_id LIMIT :limit")
    suspend fun pending(raceId: String, limit: Int): List<OutboxEntity>

    @Query("UPDATE outbox SET status = 'synced' WHERE status = 'pending' AND event_id IN (:eventIds)")
    suspend fun markSynced(eventIds: List<String>)

    @Query("UPDATE outbox SET status = 'rejected', rejection_code = :code WHERE status = 'pending' AND event_id = :eventId")
    suspend fun markRejected(eventId: String, code: String)

    @Query("SELECT * FROM outbox WHERE race_id = :raceId AND status = 'rejected' ORDER BY monotonic_ms, event_id")
    suspend fun rejected(raceId: String): List<OutboxEntity>

    @Query("SELECT COUNT(*) FROM outbox WHERE race_id = :raceId AND status = 'pending'")
    suspend fun pendingCount(raceId: String): Int
}

@Dao
interface BreadcrumbDao {
    @Insert
    suspend fun insert(crumb: BreadcrumbEntity)

    @Query("SELECT * FROM breadcrumb WHERE race_id = :raceId AND synced = 0 ORDER BY id LIMIT :limit")
    suspend fun pending(raceId: String, limit: Int): List<BreadcrumbEntity>

    @Query("UPDATE breadcrumb SET synced = 1 WHERE race_id = :raceId AND id <= :throughId")
    suspend fun markSynced(raceId: String, throughId: Long)

    @Query("SELECT COUNT(*) FROM breadcrumb WHERE race_id = :raceId AND synced = 0")
    suspend fun pendingCount(raceId: String): Int
}

@Dao
interface MotionDao {
    @Insert
    suspend fun insert(segment: MotionEntity)

    @Query("SELECT * FROM motion WHERE race_id = :raceId AND synced = 0 ORDER BY id LIMIT :limit")
    suspend fun pending(raceId: String, limit: Int): List<MotionEntity>

    @Query("UPDATE motion SET synced = 1 WHERE race_id = :raceId AND id <= :throughId")
    suspend fun markSynced(raceId: String, throughId: Long)
}

@Dao
interface RaceStateDao {
    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun save(state: RaceStateEntity)

    @Query("SELECT state FROM race_state WHERE race_id = :raceId")
    suspend fun load(raceId: String): String?

    @Query("DELETE FROM race_state WHERE race_id = :raceId")
    suspend fun delete(raceId: String)
}
