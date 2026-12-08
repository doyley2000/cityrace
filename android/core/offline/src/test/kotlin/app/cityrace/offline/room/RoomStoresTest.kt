package app.cityrace.offline.room

import app.cityrace.offline.Breadcrumb
import app.cityrace.offline.BundleAsset
import app.cityrace.offline.BundleRecord
import app.cityrace.offline.MotionSegment
import app.cityrace.offline.RejectedEvent
import app.cityrace.offline.event
import java.io.File
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** The Room stores against a real (in-memory) SQLite database, under Robolectric. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], manifest = Config.NONE)
class RoomStoresTest {
    private lateinit var database: OfflineDatabase
    private lateinit var stores: OfflineStores
    private val race = "0193a5b0-0000-7000-8000-000000000001"

    @Before
    fun open() {
        val context = RuntimeEnvironment.getApplication()
        database = OfflineDatabase.inMemory(context)
        stores = OfflineStores(database, File(context.cacheDir, "assets"))
    }

    @After
    fun close() {
        database.close()
    }

    @Test
    fun `pending events come back oldest first and appends are idempotent`() = runBlocking {
        val late = event(race, 9_000)
        val early = event(race, 1_000)
        val tied =
            listOf(
                event(race, 5_000, "bbbbbbbb-0000-7000-8000-000000000000"),
                event(race, 5_000, "aaaaaaaa-0000-7000-8000-000000000000")
            )
        (listOf(late, early) + tied + event("another-race", 500)).forEach { stores.outbox.append(it) }
        stores.outbox.append(early.copy(monotonicMs = 7_000))

        assertEquals(listOf(early, tied[1], tied[0], late), stores.outbox.pending(race, 10))
        assertEquals(listOf(early), stores.outbox.pending(race, 1))
        assertEquals(4, stores.outbox.pendingCount(race))
    }

    @Test
    fun `a verdict is final`() = runBlocking {
        val a = event(race, 1_000)
        val b = event(race, 2_000)
        val c = event(race, 3_000)
        listOf(a, b, c).forEach { stores.outbox.append(it) }

        stores.outbox.markSynced(listOf(a.eventId.uppercase()))
        stores.outbox.markRejected(listOf(RejectedEvent(b.eventId, "outside_geofence")))
        stores.outbox.markSynced(emptyList())

        assertEquals(listOf(c), stores.outbox.pending(race, 10))
        assertEquals(listOf(RejectedEvent(b.eventId, "outside_geofence")), stores.outbox.rejected(race))
        stores.outbox.markRejected(listOf(RejectedEvent(a.eventId, "out_of_order")))
        stores.outbox.markSynced(listOf(b.eventId))
        assertEquals(listOf(b.eventId), stores.outbox.rejected(race).map { it.eventId })
    }

    @Test
    fun `breadcrumbs are kept in order and marked through an id`() = runBlocking {
        repeat(4) { i -> stores.breadcrumbs.append(race, Breadcrumb(i * 1000L, 40.0 + i, -73.0, 5.0, if (i == 0) null else 1.2)) }
        stores.breadcrumbs.append("another-race", Breadcrumb(1, 0.0, 0.0, 1.0))

        val firstTwo = stores.breadcrumbs.pending(race, 2)
        assertEquals(listOf(0L, 1000L), firstTwo.map { it.crumb.t })
        assertNull(firstTwo[0].crumb.spd)
        stores.breadcrumbs.markSynced(race, firstTwo.last().id)
        assertEquals(listOf(2000L, 3000L), stores.breadcrumbs.pending(race, 10).map { it.crumb.t })
        assertEquals(2, stores.breadcrumbs.pendingCount(race))
        assertEquals(1, stores.breadcrumbs.pendingCount("another-race"))
    }

    @Test
    fun `motion segments are kept in order and marked through an id`() = runBlocking {
        val segments =
            listOf(
                MotionSegment(0, 30_000, "walking", "high"),
                MotionSegment(30_000, 75_000, "running", "medium"),
                MotionSegment(75_000, 90_000, "walking", "low")
            )
        segments.forEach { stores.motion.append(race, it) }
        stores.motion.append("another-race", MotionSegment(0, 1, "cycling", "low"))

        val firstTwo = stores.motion.pending(race, 2)
        assertEquals(segments.take(2), firstTwo.map { it.segment })
        stores.motion.markSynced(race, firstTwo.last().id)
        assertEquals(segments.drop(2), stores.motion.pending(race, 10).map { it.segment })
        assertEquals(1, stores.motion.pending("another-race", 10).size)
    }

    @Test
    fun `race state is saved, replaced and deleted`() = runBlocking {
        assertNull(stores.raceStates.load(race))
        stores.raceStates.save(race, "one")
        stores.raceStates.save(race, "two")
        assertEquals("two", stores.raceStates.load(race))
        stores.raceStates.delete(race)
        assertNull(stores.raceStates.load(race))
    }

    @Test
    fun `replacing a bundle replaces its manifest and deleting it cascades`() = runBlocking {
        val record = BundleRecord("nyc-test", 1, "abc123", """{"stops":[]}""", "2026-12-09T07:00:00Z")
        val audio = BundleAsset("intro-audio", "aa", 10, "audio/mpeg", true)
        val photo = BundleAsset("lion-photo", "bb", 20, null, false)
        stores.bundleRecords.replace(record, listOf(photo, audio))
        stores.bundleRecords.replace(record.copy(version = 2), listOf(audio))

        assertEquals(record, stores.bundleRecords.find("nyc-test", 1))
        assertEquals(listOf(audio, photo), stores.bundleRecords.assets("nyc-test", 1))
        assertEquals(setOf("aa", "bb"), stores.bundleRecords.allSha256())

        stores.bundleRecords.replace(record.copy(bundleSha256 = "def456"), listOf(audio))
        assertEquals("def456", stores.bundleRecords.find("nyc-test", 1)?.bundleSha256)
        assertEquals(listOf(audio), stores.bundleRecords.assets("nyc-test", 1))

        stores.bundleRecords.delete("nyc-test", 1)
        assertNull(stores.bundleRecords.find("nyc-test", 1))
        assertTrue(stores.bundleRecords.assets("nyc-test", 1).isEmpty())
        assertEquals(setOf("aa"), stores.bundleRecords.allSha256())
    }
}
