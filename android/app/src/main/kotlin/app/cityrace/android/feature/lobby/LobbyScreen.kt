package app.cityrace.android.feature.lobby

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import app.cityrace.android.flow.AppState
import app.cityrace.android.flow.Download
import app.cityrace.android.flow.Screen
import app.cityrace.android.ui.ErrorLine

/**
 * Waiting to start: the invite code and who is ready (teams), the download, and Start. Start asks
 * for location permission first, because the server checks that the race begins in the start area.
 */
@Composable
fun LobbyScreen(
    state: AppState,
    lobby: Screen.Lobby,
    onDownload: () -> Unit,
    onStart: () -> Unit,
    onLeave: () -> Unit,
    onProblem: (String?) -> Unit
) {
    val context = LocalContext.current
    val askLocation =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { granted ->
            if (granted.values.any { it }) onStart() else onProblem("Location access is needed to start the race.")
        }
    val startWithLocation = {
        val fine = ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED
        if (fine) {
            onStart()
        } else {
            askLocation.launch(
                arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION)
            )
        }
    }

    Column(modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(text = lobby.mapTitle, style = MaterialTheme.typography.headlineMedium)
        lobby.team?.let { team ->
            Text(text = team.name, style = MaterialTheme.typography.titleLarge)
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(text = "Invite code  ${team.inviteCode}", style = MaterialTheme.typography.titleMedium)
                TextButton(
                    onClick = {
                        val text = "Join my CityRace team \"${team.name}\": ${team.inviteUrl ?: team.inviteCode}"
                        val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text)
                        context.startActivity(Intent.createChooser(send, "Invite teammates"))
                    }
                ) { Text("Share") }
            }
            team.inviteUrl?.let { link ->
                var showQr by rememberSaveable { mutableStateOf(false) }
                TextButton(onClick = { showQr = !showQr }) { Text(if (showQr) "Hide the QR code" else "Show a QR code to scan") }
                if (showQr) InviteQrCode(link, modifier = Modifier.align(Alignment.CenterHorizontally))
            }
            for (member in team.members) {
                val role = if (member.role == "captain") " (captain)" else ""
                val ready = if (member.ready) "ready" else "getting ready"
                Text(text = "${member.displayName}$role: $ready", style = MaterialTheme.typography.bodyLarge)
            }
        }

        when (val download = lobby.download) {
            Download.NotStarted ->
                Button(enabled = !state.busy, onClick = onDownload, modifier = Modifier.fillMaxWidth()) { Text("Download the race") }
            is Download.InProgress -> {
                Text(text = "Downloading ${download.done} of ${download.total} files", style = MaterialTheme.typography.bodyMedium)
                if (download.total > 0) {
                    LinearProgressIndicator(progress = { download.done.toFloat() / download.total }, modifier = Modifier.fillMaxWidth())
                } else {
                    LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                }
            }
            is Download.Ready -> Text(
                text = "Downloaded. You can play the whole race offline.",
                style = MaterialTheme.typography.bodyMedium
            )
        }
        ErrorLine(state)

        when {
            lobby.isCaptain ->
                Button(enabled = !state.busy && lobby.canStart, onClick = startWithLocation, modifier = Modifier.fillMaxWidth()) {
                    Text(if (lobby.team == null) "Start" else "Start for everyone")
                }
            else -> Text(text = "The captain starts the race once everyone is ready.", style = MaterialTheme.typography.bodyMedium)
        }
        if (lobby.isCaptain && lobby.download is Download.Ready && !lobby.everyoneReady) {
            Text(text = "Waiting for teammates to finish downloading.", style = MaterialTheme.typography.bodySmall)
        }
        OutlinedButton(enabled = !state.busy, onClick = onLeave, modifier = Modifier.fillMaxWidth()) {
            Text(if (lobby.team == null) "Cancel this race" else "Leave team")
        }
    }
}
