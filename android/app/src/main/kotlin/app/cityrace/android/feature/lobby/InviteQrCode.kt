package app.cityrace.android.feature.lobby

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import app.cityrace.android.flow.InviteQr

/**
 * The team's invite link as a QR code. A teammate points their camera at it and the link opens
 * the app on their phone. Always black on white: scanners want that, also in a dark theme.
 */
@Composable
fun InviteQrCode(link: String, modifier: Modifier = Modifier) {
    val modules = remember(link) { InviteQr.modules(link) } ?: return
    Canvas(
        modifier = modifier
            .size(240.dp)
            .background(Color.White)
            .semantics { contentDescription = "QR code of the team's invite link" }
    ) {
        val cell = size.minDimension / (modules.size + 2 * InviteQr.QUIET_ZONE)
        for ((y, row) in modules.withIndex()) {
            for ((x, dark) in row.withIndex()) {
                if (!dark) continue
                // A hair wider than a cell, so no white line shows between neighbours.
                drawRect(
                    color = Color.Black,
                    topLeft = Offset((x + InviteQr.QUIET_ZONE) * cell, (y + InviteQr.QUIET_ZONE) * cell),
                    size = Size(cell + 0.5f, cell + 0.5f)
                )
            }
        }
    }
}
