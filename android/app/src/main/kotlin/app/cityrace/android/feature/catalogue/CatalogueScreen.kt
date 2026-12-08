package app.cityrace.android.feature.catalogue

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import app.cityrace.android.flow.AppState
import app.cityrace.android.flow.Screen
import app.cityrace.android.ui.ErrorLine
import app.cityrace.api.MapCard

/** The races on offer, and a box for a teammate's invite code. */
@Composable
fun CatalogueScreen(
    state: AppState,
    screen: Screen.Catalogue,
    onOpen: (MapCard) -> Unit,
    onRefresh: () -> Unit,
    onJoin: (String) -> Unit,
    onSignOut: () -> Unit
) {
    var code by rememberSaveable { mutableStateOf("") }
    Column(modifier = Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text(text = "Races", style = MaterialTheme.typography.headlineMedium, modifier = Modifier.weight(1f))
            Text(text = state.user?.displayName.orEmpty(), style = MaterialTheme.typography.bodyMedium)
            TextButton(onClick = onSignOut) { Text("Sign out") }
        }
        if (state.busy) LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
        ErrorLine(state)

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            OutlinedTextField(
                value = code,
                onValueChange = { code = it.uppercase().take(12) },
                label = { Text("Invite code") },
                singleLine = true,
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Characters),
                modifier = Modifier.weight(1f)
            )
            Button(enabled = !state.busy && code.length >= 4, onClick = { onJoin(code) }) { Text("Join team") }
        }

        LazyColumn(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            items(screen.maps, key = { it.mapId }) { map ->
                Card(modifier = Modifier.fillMaxWidth().clickable { onOpen(map) }) {
                    Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(text = map.title, style = MaterialTheme.typography.titleLarge)
                        Text(text = facts(map), style = MaterialTheme.typography.bodyMedium)
                        map.summary?.let { Text(text = it, style = MaterialTheme.typography.bodySmall, maxLines = 3) }
                    }
                }
            }
            if (screen.loaded && screen.maps.isEmpty()) {
                item { Text("No races are open near you yet.", style = MaterialTheme.typography.bodyLarge) }
            }
            item { TextButton(onClick = onRefresh, enabled = !state.busy) { Text("Refresh") } }
        }
    }
}

/** One race: what it is, and the two ways into it. */
@Composable
fun MapDetailScreen(
    state: AppState,
    map: MapCard,
    onBack: () -> Unit,
    onSolo: () -> Unit,
    onCreateTeam: (String) -> Unit,
    onLeaderboard: () -> Unit
) {
    var teamName by rememberSaveable { mutableStateOf("") }
    Column(modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        TextButton(onClick = onBack) { Text("Back to races") }
        Text(text = map.title, style = MaterialTheme.typography.headlineMedium)
        Text(text = facts(map), style = MaterialTheme.typography.bodyMedium)
        map.summary?.let { Text(text = it, style = MaterialTheme.typography.bodyLarge) }
        if (map.availabilityOpenNow == false) {
            Text(text = "This race is outside its opening hours right now.", style = MaterialTheme.typography.bodyMedium)
        }
        if (state.busy) LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
        ErrorLine(state)

        if (map.teamRulesSummary?.allowSolo != false) {
            Button(enabled = !state.busy, onClick = onSolo, modifier = Modifier.fillMaxWidth()) { Text("Race solo") }
        }
        OutlinedTextField(
            value = teamName,
            onValueChange = { teamName = it.take(40) },
            label = { Text("Team name") },
            singleLine = true,
            modifier = Modifier.fillMaxWidth()
        )
        OutlinedButton(enabled = !state.busy && teamName.isNotBlank(), onClick = {
            onCreateTeam(teamName)
        }, modifier = Modifier.fillMaxWidth()) {
            Text("Start a team")
        }
        TextButton(enabled = !state.busy, onClick = onLeaderboard) { Text("Leaderboard") }
    }
}

/** "New York City · 4 stops · easy · 90 min · 3.4 km" */
private fun facts(map: MapCard): String = listOfNotNull(
    map.city,
    "${map.stopCount} stops",
    map.difficulty,
    map.estimatedDurationMinutes?.let { "$it min" },
    map.estimatedDistanceM?.let { "%.1f km".format(it / 1000.0) }
).joinToString(" · ")
