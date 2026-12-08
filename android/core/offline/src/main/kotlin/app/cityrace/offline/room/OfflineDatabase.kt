package app.cityrace.offline.room

import android.content.Context
import androidx.room.Database
import androidx.room.Room
import androidx.room.RoomDatabase
import androidx.room.migration.Migration
import androidx.sqlite.db.SupportSQLiteDatabase
import app.cityrace.offline.BreadcrumbStore
import app.cityrace.offline.BundleRecords
import app.cityrace.offline.BundleStore
import app.cityrace.offline.MotionStore
import app.cityrace.offline.Outbox
import app.cityrace.offline.RaceStateStore
import java.io.File

/**
 * The on-device SQLite database: bundles, the outbox, breadcrumbs, motion segments and race state.
 *
 * Schema changes are migrations: bump [version], add a `Migration`, never edit a shipped one.
 */
@Database(
    entities = [
        BundleEntity::class,
        BundleAssetEntity::class,
        OutboxEntity::class,
        BreadcrumbEntity::class,
        MotionEntity::class,
        RaceStateEntity::class
    ],
    version = 2,
    exportSchema = false
)
abstract class OfflineDatabase : RoomDatabase() {
    abstract fun bundles(): BundleDao

    abstract fun outbox(): OutboxDao

    abstract fun breadcrumbs(): BreadcrumbDao

    abstract fun motion(): MotionDao

    abstract fun raceStates(): RaceStateDao

    companion object {
        /** Opens (and migrates) the app's database. Open one per process and share it. */
        fun open(context: Context): OfflineDatabase =
            Room.databaseBuilder(context.applicationContext, OfflineDatabase::class.java, "offline.db").addMigrations(MIGRATION_1_2).build()

        /** Version 2 adds the motion segments. The SQL is what Room generates for [MotionEntity]. */
        val MIGRATION_1_2 =
            object : Migration(1, 2) {
                override fun migrate(db: SupportSQLiteDatabase) {
                    db.execSQL(
                        "CREATE TABLE IF NOT EXISTS `motion` (`id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL, `race_id` TEXT NOT NULL, " +
                            "`t_start` INTEGER NOT NULL, `t_end` INTEGER NOT NULL, `activity` TEXT NOT NULL, `confidence` TEXT NOT NULL, " +
                            "`synced` INTEGER NOT NULL)"
                    )
                    db.execSQL("CREATE INDEX IF NOT EXISTS `index_motion_race_id_synced_id` ON `motion` (`race_id`, `synced`, `id`)")
                }
            }

        /** A database that lives in memory, for tests. */
        fun inMemory(context: Context): OfflineDatabase = Room.inMemoryDatabaseBuilder(context, OfflineDatabase::class.java).build()
    }
}

/** The stores of this module, backed by one [OfflineDatabase]. */
class OfflineStores(database: OfflineDatabase, assetsDirectory: File) {
    val outbox: Outbox = RoomOutbox(database.outbox())
    val breadcrumbs: BreadcrumbStore = RoomBreadcrumbStore(database.breadcrumbs())
    val motion: MotionStore = RoomMotionStore(database.motion())
    val raceStates: RaceStateStore = RoomRaceStateStore(database.raceStates())
    val bundleRecords: BundleRecords = RoomBundleRecords(database.bundles())
    val bundles: BundleStore = BundleStore(bundleRecords, assetsDirectory)

    companion object {
        /** The app's stores: the database in the app's data directory, assets under `files/assets`. */
        fun open(context: Context): OfflineStores = OfflineStores(OfflineDatabase.open(context), File(context.filesDir, "assets"))
    }
}
