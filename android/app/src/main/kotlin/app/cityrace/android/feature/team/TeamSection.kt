package app.cityrace.android.feature.team

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.unit.dp
import app.cityrace.android.race.TeamText
import app.cityrace.android.race.TeamView
import java.time.Instant

/**
 * Where the teammates are, on the race screen of a team race. Pins are shared with teammates only,
 * and only while the race is on (CLAUDE.md §4). [now] comes from the caller's clock tick, so the
 * ages on screen keep moving. The switch is the racer's own: off, the team stops seeing them.
 */
@Composable
fun TeamSection(team: TeamView, now: Instant, onSharing: (Boolean) -> Unit) {
    if (team.teammates.isEmpty() && team.notices.isEmpty()) return
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(text = "Team", style = MaterialTheme.typography.titleMedium)
        for (teammate in team.teammates) {
            Text(text = TeamText.line(teammate, now), style = MaterialTheme.typography.bodyLarge)
        }
        if (!team.connected && team.teammates.isNotEmpty()) {
            Text(text = "Live positions are not updating right now. The race goes on.", style = MaterialTheme.typography.bodySmall)
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Switch(checked = team.sharing, onCheckedChange = onSharing)
            Text(text = "Share my location with my team", style = MaterialTheme.typography.bodyLarge)
        }
        if (!team.sharing) {
            Text(
                text = "Your team cannot see where you are. Your check-ins and your route are still recorded for the race.",
                style = MaterialTheme.typography.bodySmall
            )
        }
        for (notice in team.notices) {
            Text(text = notice, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.error)
        }
    }
}
