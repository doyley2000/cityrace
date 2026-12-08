package app.cityrace.offline.room

import android.content.Context
import androidx.room.Database
import androidx.room.Room
import androidx.room.RoomDatabase
import app.cityrace.offline.BreadcrumbStore
import app.cityrace.offline.BundleRecords
import app.cityrace.offline.BundleStore
import app.cityrace.offline.Outbox
import app.cityrace.offline.RaceStateStore
import java.io.File

/**
 * The on-device SQLite database: bundles, the outbox, breadcrumbs and race state.
 *
 * Schema changes are migrations: bump [version], add a `Migration`, never edit a shipped one.
 */
@Database(
    entities = [BundleEntity::class, BundleAssetEntity::class, OutboxEntity::class, BreadcrumbEntity::class, RaceStateEntity::class],
    version = 1,
    exportSchema = false
)
abstract class OfflineDatabase : RoomDatabase() {
    abstract fun bundles(): BundleDao

    abstract fun outbox(): OutboxDao

    abstract fun breadcrumbs(): BreadcrumbDao

    abstract fun raceStates(): RaceStateDao

    companion object {
        /** Opens (and migrates) the app's database. Open one per process and share it. */
        fun open(context: Context): OfflineDatabase =
            Room.databaseBuilder(context.applicationContext, OfflineDatabase::class.java, "offline.db").build()

        /** A database that lives in memory, for tests. */
        fun inMemory(context: Context): OfflineDatabase = Room.inMemoryDatabaseBuilder(context, OfflineDatabase::class.java).build()
    }
}

/** The stores of this module, backed by one [OfflineDatabase]. */
class OfflineStores(database: OfflineDatabase, assetsDirectory: File) {
    val outbox: Outbox = RoomOutbox(database.outbox())
    val breadcrumbs: BreadcrumbStore = RoomBreadcrumbStore(database.breadcrumbs())
    val raceStates: RaceStateStore = RoomRaceStateStore(database.raceStates())
    val bundleRecords: BundleRecords = RoomBundleRecords(database.bundles())
    val bundles: BundleStore = BundleStore(bundleRecords, assetsDirectory)

    companion object {
        /** The app's stores: the database in the app's data directory, assets under `files/assets`. */
        fun open(context: Context): OfflineStores = OfflineStores(OfflineDatabase.open(context), File(context.filesDir, "assets"))
    }
}
