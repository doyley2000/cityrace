package app.cityrace.android.flow

import com.google.zxing.WriterException
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel
import com.google.zxing.qrcode.encoder.Encoder

/** The team's invite link as a QR code, for a teammate's camera. */
object InviteQr {
    /**
     * The code's modules, row by row: true is dark. There is no margin around them; whoever draws
     * the code leaves the quiet zone (four modules of white). Null when [link] is too long for a code.
     */
    fun modules(link: String): List<BooleanArray>? {
        val matrix =
            try {
                Encoder.encode(link, ErrorCorrectionLevel.M).matrix
            } catch (_: WriterException) {
                return null
            }
        return List(matrix.height) { y -> BooleanArray(matrix.width) { x -> matrix.get(x, y).toInt() == 1 } }
    }

    /** White modules to leave around the code. */
    const val QUIET_ZONE = 4
}
