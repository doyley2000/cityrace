package app.cityrace.engine

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class ScoringTest {
    @Test
    fun `raw time drops the milliseconds`() {
        assertEquals(0, Scoring.rawSeconds(999))
        assertEquals(1, Scoring.rawSeconds(1000))
        assertEquals(3599, Scoring.rawSeconds(3_599_999))
    }

    @Test
    fun `adjusted time never goes below zero`() {
        assertEquals(1320, Scoring.adjusted(1200, 180, 60))
        assertEquals(0, Scoring.adjusted(10, 0, 600))
    }

    @Test
    fun `leaderboard order`() {
        val fast = Scoring.Result(100, 30, 50)
        val slow = Scoring.Result(101, 0, 10)
        assertTrue(Scoring.less(fast, slow, "fewest_penalties"))
        assertFalse(Scoring.less(slow, fast, "fewest_penalties"))

        val clean = Scoring.Result(100, 0, 90)
        assertTrue(Scoring.less(clean, fast, "fewest_penalties"))
        assertFalse(Scoring.less(clean, fast, "earliest_finish"))
        assertTrue(Scoring.less(fast, clean, "earliest_finish"))

        val later = Scoring.Result(100, 30, 51)
        assertTrue(Scoring.less(fast, later, "fewest_penalties"))
        assertFalse(Scoring.less(fast, fast, "fewest_penalties"))
    }
}
