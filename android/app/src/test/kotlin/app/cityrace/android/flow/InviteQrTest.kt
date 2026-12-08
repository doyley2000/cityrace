package app.cityrace.android.flow

import com.google.zxing.BinaryBitmap
import com.google.zxing.RGBLuminanceSource
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class InviteQrTest {
    private val link = "https://cityrace.app/join/ABC234"

    /** Paints the modules as the lobby does, with the quiet zone, [scale] pixels a module. */
    private fun paint(modules: List<BooleanArray>, scale: Int): BinaryBitmap {
        val side = (modules.size + 2 * InviteQr.QUIET_ZONE) * scale
        val pixels = IntArray(side * side) { WHITE }
        for ((y, row) in modules.withIndex()) {
            for ((x, dark) in row.withIndex()) {
                if (!dark) continue
                for (dy in 0 until scale) {
                    for (dx in 0 until scale) {
                        pixels[((y + InviteQr.QUIET_ZONE) * scale + dy) * side + (x + InviteQr.QUIET_ZONE) * scale + dx] = BLACK
                    }
                }
            }
        }
        return BinaryBitmap(HybridBinarizer(RGBLuminanceSource(side, side, pixels)))
    }

    @Test
    fun `a scanner reads the invite link back from the code`() {
        val modules = InviteQr.modules(link)!!
        assertTrue(modules.all { it.size == modules.size }, "the code is square")
        // The finder pattern in the corner: a dark ring around a light one.
        assertTrue((0..6).all { modules[0][it] && modules[it][0] })
        assertTrue((1..5).none { modules[1][it] })
        assertEquals(link, QRCodeReader().decode(paint(modules, scale = 6)).text)
    }

    @Test
    fun `a link too long for a code gives none`() {
        assertNull(InviteQr.modules("https://cityrace.app/join/" + "A".repeat(5_000)))
    }

    private companion object {
        const val WHITE = 0xFFFFFF
        const val BLACK = 0x000000
    }
}
