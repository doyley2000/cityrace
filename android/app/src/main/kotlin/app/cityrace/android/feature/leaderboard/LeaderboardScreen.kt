package app.cityrace.android.feature.leaderboard

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import app.cityrace.android.flow.AppState
import app.cityrace.android.flow.ResultText
import app.cityrace.android.flow.Screen
import app.cityrace.android.ui.ErrorLine
import app.cityrace.api.LeaderboardEntry

/** What the server made of a finished race: the time that counts, the rank, and the time to each stop. */
@Composable
fun ResultsScreen(state: AppState, screen: Screen.Results, onLeaderboard: () -> Unit, onDone: () -> Unit) {
    val race = screen.result.race
    Column(modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(text = screen.race.mapTitle, style = MaterialTheme.typography.titleMedium)
        Card(modifier = Modifier.fillMaxWidth()) {
            Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = ResultText.headline(screen.result.rank, race.leaderboardEligible),
                    style = MaterialTheme.typography.headlineMedium
                )
                race.adjustedElapsedSeconds?.let {
                    Text(text = "Your time: ${ResultText.clock(it)}", style = MaterialTheme.typography.titleLarge)
                }
                race.rawElapsedSeconds?.let {
                    Text(text = "On the clock: ${ResultText.clock(it)}", style = MaterialTheme.typography.bodyLarge)
                }
                if (race.penaltySeconds > 0) Text(text = "Penalties: +${race.penaltySeconds} s", style = MaterialTheme.typography.bodyLarge)
                if (race.bonusSeconds > 0) Text(text = "Bonus: -${race.bonusSeconds} s", style = MaterialTheme.typography.bodyLarge)
            }
        }
        if (screen.result.splits.isNotEmpty()) {
            Text(text = "Stops", style = MaterialTheme.typography.titleMedium)
            for (split in screen.result.splits) {
                Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        text = screen.stopTitles[split.stopId] ?: split.stopId,
                        style = MaterialTheme.typography.bodyLarge,
                        modifier = Modifier.weight(1f)
                    )
                    Text(text = ResultText.split(split.elapsedSeconds, split.splitSeconds), style = MaterialTheme.typography.bodyMedium)
                }
            }
        }
        if (state.busy) LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
        ErrorLine(state)
        Button(enabled = !state.busy, onClick = onLeaderboard, modifier = Modifier.fillMaxWidth()) { Text("Leaderboard") }
        OutlinedButton(enabled = !state.busy, onClick = onDone, modifier = Modifier.fillMaxWidth()) { Text("Back to the races") }
    }
}

/** The fastest races of one map version, alone or in teams, over a period the racer picks. */
@Composable
fun LeaderboardScreen(
    state: AppState,
    screen: Screen.Leaderboard,
    onShow: (division: String?, period: String?) -> Unit,
    onBack: () -> Unit
) {
    Column(modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        TextButton(onClick = onBack) { Text("Back") }
        Text(text = screen.mapTitle, style = MaterialTheme.typography.headlineSmall)
        Text(text = "Leaderboard for version ${screen.version}", style = MaterialTheme.typography.bodyMedium)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            for ((division, label) in ResultText.DIVISIONS) {
                Pick(label = label, selected = screen.division == division, onClick = { onShow(division, null) })
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            for ((period, label) in ResultText.PERIODS) {
                Pick(label = label, selected = screen.period == period, onClick = { onShow(null, period) })
            }
        }
        if (state.busy) LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
        ErrorLine(state)

        val board = screen.board
        if (board != null) {
            if (board.entries.isEmpty()) {
                Text(text = "Nobody has finished this race yet. Be the first.", style = MaterialTheme.typography.bodyLarge)
            }
            val mine = board.me
            for (entry in board.entries) EntryRow(entry, mine = mine?.raceId == entry.raceId)
            // The racer's own row, when it is further down than the page shows.
            if (mine != null && board.entries.none { it.raceId == mine.raceId }) {
                Text(text = "Your best", style = MaterialTheme.typography.titleMedium)
                EntryRow(mine, mine = true)
            }
        }
    }
}

@Composable
private fun Pick(label: String, selected: Boolean, onClick: () -> Unit) {
    if (selected) {
        Button(onClick = onClick) { Text(label) }
    } else {
        OutlinedButton(onClick = onClick) { Text(label) }
    }
}

@Composable
private fun EntryRow(entry: LeaderboardEntry, mine: Boolean) {
    val weight = if (mine) FontWeight.Bold else FontWeight.Normal
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp)
    ) {
        Text(text = "${entry.rank}", style = MaterialTheme.typography.titleMedium, fontWeight = weight)
        Column(modifier = Modifier.weight(1f)) {
            Text(text = if (mine) "${entry.name} (you)" else entry.name, style = MaterialTheme.typography.bodyLarge, fontWeight = weight)
            ResultText.detail(entry.memberCount, entry.penaltySeconds)?.let { Text(text = it, style = MaterialTheme.typography.bodySmall) }
        }
        Text(text = ResultText.clock(entry.adjustedElapsedSeconds), style = MaterialTheme.typography.titleMedium, fontWeight = weight)
    }
}
