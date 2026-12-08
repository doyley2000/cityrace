package app.cityrace.android.race

import app.cityrace.offline.MotionSegment
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class MotionTest {
    @Test
    fun `play services activities become the contract's activities`() {
        assertEquals("automotive" to "high", MotionActivity.pick(listOf(0 to 92, 3 to 5)))
        assertEquals("cycling" to "medium", MotionActivity.pick(listOf(1 to 60, 2 to 30)))
        assertEquals("stationary" to "high", MotionActivity.pick(listOf(3 to 100)))
        // "On foot" is walking plus running: the likelier of the two is the answer, with its own confidence.
        assertEquals("running" to "high", MotionActivity.pick(listOf(2 to 95, 8 to 80, 7 to 15)))
        assertEquals("walking" to "medium", MotionActivity.pick(listOf(2 to 90, 7 to 55, 8 to 35)))
        assertEquals("walking" to "high", MotionActivity.pick(listOf(2 to 85)))
        assertEquals("walking" to "low", MotionActivity.pick(listOf(7 to 40, 3 to 35)))
        // Tilting, unknown and anything newer are unknown.
        assertEquals("unknown" to "medium", MotionActivity.pick(listOf(5 to 70)))
        assertEquals("unknown" to "low", MotionActivity.pick(listOf(4 to 40, 3 to 30)))
        assertEquals("unknown" to "high", MotionActivity.pick(listOf(42 to 99)))
        assertEquals("unknown" to "low", MotionActivity.pick(emptyList()))
        // The candidates need not arrive likeliest first.
        assertEquals("automotive" to "high", MotionActivity.pick(listOf(3 to 5, 0 to 92)))
        assertEquals(listOf("low", "medium", "medium", "high", "high"), listOf(49, 50, 74, 75, 100).map(MotionActivity::confidence))
    }

    @Test
    fun `a change of activity ends one segment and starts the next`() {
        val tracker = MotionTracker()
        assertTrue(tracker.onActivity("walking", "high", 1_000).isEmpty())
        assertTrue(tracker.onActivity("walking", "high", 11_000).isEmpty())
        assertEquals(listOf(MotionSegment(1_000, 21_000, "walking", "high")), tracker.onActivity("running", "medium", 21_000))
        // A change of confidence alone is a new segment too: the rules ask for a minimum confidence.
        assertEquals(listOf(MotionSegment(21_000, 25_000, "running", "medium")), tracker.onActivity("running", "high", 25_000))
        assertEquals(listOf(MotionSegment(25_000, 40_000, "running", "high")), tracker.close(40_000))
        assertTrue(tracker.close(50_000).isEmpty())
        assertTrue(tracker.tick(60_000).isEmpty())
    }

    @Test
    fun `a long stretch goes out as segments that touch`() {
        val tracker = MotionTracker(flushMs = 30_000)
        val out = mutableListOf<MotionSegment>()
        for (t in 0L..100_000L step 10_000) out += tracker.onActivity("cycling", "high", t)
        out += tracker.tick(105_000)
        out += tracker.close(110_000)
        assertEquals(
            listOf(
                MotionSegment(0, 30_000, "cycling", "high"),
                MotionSegment(30_000, 60_000, "cycling", "high"),
                MotionSegment(60_000, 90_000, "cycling", "high"),
                MotionSegment(90_000, 110_000, "cycling", "high")
            ),
            out
        )
        // No two segments of an activity start at the same time: the server keys them by their start.
        assertEquals(out.size, out.map { it.tStart }.toSet().size)
    }

    @Test
    fun `unknown is not recorded and ends what was going`() {
        val tracker = MotionTracker()
        assertTrue(tracker.onActivity("unknown", "low", 0).isEmpty())
        assertTrue(tracker.onActivity("walking", "high", 5_000).isEmpty())
        assertEquals(listOf(MotionSegment(5_000, 9_000, "walking", "high")), tracker.onActivity("unknown", "medium", 9_000))
        assertTrue(tracker.close(20_000).isEmpty())
        // Two readings in the same millisecond leave nothing of zero length behind.
        assertTrue(tracker.onActivity("walking", "high", 30_000).isEmpty())
        assertTrue(tracker.onActivity("running", "high", 30_000).isEmpty())
    }

    @Test
    fun `a segment is never stretched over a silence`() {
        val tracker = MotionTracker(flushMs = 30_000, staleMs = 120_000)
        tracker.onActivity("running", "high", 0)
        tracker.onActivity("running", "high", 10_000)
        // Ten minutes without a reading (the phone slept, or recognition stopped): running ended when it was last seen.
        assertEquals(listOf(MotionSegment(0, 10_000, "running", "high")), tracker.tick(610_000))
        assertTrue(tracker.tick(620_000).isEmpty())

        tracker.onActivity("cycling", "high", 700_000)
        // The same activity again after a silence is a new segment; the old one, seen only once, had no length.
        assertTrue(tracker.onActivity("cycling", "high", 900_000).isEmpty())
        assertEquals(listOf(MotionSegment(900_000, 905_000, "cycling", "high")), tracker.close(905_000))

        tracker.onActivity("walking", "high", 1_000_000)
        tracker.onActivity("walking", "high", 1_020_000)
        assertEquals(listOf(MotionSegment(1_000_000, 1_020_000, "walking", "high")), tracker.close(2_000_000))
    }
}
