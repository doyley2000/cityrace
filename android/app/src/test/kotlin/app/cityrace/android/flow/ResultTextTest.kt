package app.cityrace.android.flow

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class ResultTextTest {
    @Test
    fun `times read as hours, minutes and seconds`() {
        assertEquals("1:02:05", ResultText.clock(3725))
        assertEquals("0:00:00", ResultText.clock(-4))
        assertEquals("0:12:40 (+0:04:10)", ResultText.split(760, 250))
        assertEquals("0:12:40", ResultText.split(760, null))
    }

    @Test
    fun `the headline says the rank or why there is none`() {
        assertEquals("Finished, rank 3", ResultText.headline(3, eligible = true))
        assertEquals("Finished", ResultText.headline(null, eligible = true))
        assertEquals("Finished, not ranked", ResultText.headline(null, eligible = false))
    }

    @Test
    fun `a leaderboard row only adds what is worth saying`() {
        assertEquals("4 racers, +90 s penalties", ResultText.detail(4, 90))
        assertEquals("+90 s penalties", ResultText.detail(1, 90))
        assertNull(ResultText.detail(null, 0))
    }
}
