package app.cityrace.android.feature.race

import android.Manifest
import android.content.ActivityNotFoundException
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import app.cityrace.android.AppViewModel
import app.cityrace.android.feature.team.TeamSection
import app.cityrace.android.flow.AppState
import app.cityrace.android.flow.Screen
import app.cityrace.android.race.ChallengeView
import app.cityrace.android.race.CurrentStop
import app.cityrace.android.race.Finish
import app.cityrace.android.race.RaceMap
import app.cityrace.android.race.RaceView
import app.cityrace.android.ui.ErrorLine
import app.cityrace.engine.StopState
import java.time.Instant
import kotlinx.coroutines.delay

/**
 * The race in play: the clock, the stop to find or the challenge to solve, and the route so far.
 * Everything here works without a connection; "waiting to send" says how much the server has not seen yet.
 */
@Composable
fun RaceScreen(state: AppState, screen: Screen.Racing, race: RaceView, actions: AppViewModel) {
    var elapsedMs by remember { mutableLongStateOf(actions.raceElapsedMs()) }
    LaunchedEffect(screen.raceId) {
        while (true) {
            elapsedMs = actions.raceElapsedMs()
            delay(CLOCK_TICK_MS)
        }
    }
    // The map's movement rules are judged from what the phone says the racer is doing (walking,
    // cycling, driving). From Android 10 that needs the racer's yes; a no only means those rules
    // have nothing to go on, the race itself goes on.
    val context = LocalContext.current
    val askActivity = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {}
    LaunchedEffect(screen.raceId, race.recordsMotion) {
        if (race.recordsMotion &&
            Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q &&
            ContextCompat.checkSelfPermission(context, Manifest.permission.ACTIVITY_RECOGNITION) != PackageManager.PERMISSION_GRANTED
        ) {
            askActivity.launch(Manifest.permission.ACTIVITY_RECOGNITION)
        }
    }
    // A racer walks with the phone in a pocket: while the race is on, a foreground service (with
    // its notification) keeps the app, and so the positions and the sync, going behind a locked screen.
    val following = race.finish == null && !race.closed
    DisposableEffect(screen.raceId, following) {
        if (following) RaceService.start(context)
        onDispose { RaceService.stop(context) }
    }
    var confirm by rememberSaveable { mutableStateOf<String?>(null) }
    val team by actions.team.collectAsStateWithLifecycle()

    Column(modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(text = race.title.ifEmpty { screen.mapTitle }, style = MaterialTheme.typography.titleMedium)
        Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(text = clock(elapsedMs / 1000), style = MaterialTheme.typography.displaySmall)
            if (race.penaltySeconds > 0) Text(text = "+${race.penaltySeconds} s penalties", style = MaterialTheme.typography.bodyMedium)
            if (race.bonusSeconds > 0) Text(text = "-${race.bonusSeconds} s bonus", style = MaterialTheme.typography.bodyMedium)
        }
        if (race.unsynced > 0) {
            Text(
                text = "${race.unsynced} actions waiting to send. They are safe on this phone.",
                style = MaterialTheme.typography.bodySmall
            )
        }
        race.message?.let { Text(text = it, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.primary) }
        ErrorLine(state)

        if (race.finish == null && !race.closed && race.pins.isNotEmpty()) {
            RaceMapView(race.pins, RaceMap.teammates(team, Instant.now()), race.position)
        }

        race.reward?.let { reward ->
            Card(modifier = Modifier.fillMaxWidth()) {
                Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text(text = "${reward.title}: done", style = MaterialTheme.typography.titleMedium)
                    StoryCards(reward.cards, actions::assetFile)
                    TextButton(onClick = actions::dismissReward) { Text("Put away") }
                }
            }
        }

        val finish = race.finish
        val current = race.current
        when {
            finish != null -> FinishCard(finish, busy = state.busy, onResult = actions::showResult, onDone = actions::closeRace)
            race.closed -> Ended("This race has been ended.", onDone = actions::closeRace)
            current != null -> StopCard(current, race, actions, onSkip = { confirm = CONFIRM_SKIP })
            race.timeLimitSeconds > 0 && elapsedMs / 1000 >= race.timeLimitSeconds -> Ended("Time is up.", onDone = actions::closeRace)
            else -> Text(text = "Waiting for the next stop to open.", style = MaterialTheme.typography.bodyLarge)
        }

        // This screen is redrawn with every clock tick, which keeps "2 min ago" moving.
        TeamSection(team, now = Instant.now(), onSharing = actions::setSharing)

        Text(text = "Route", style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(top = 8.dp))
        for (stop in race.stops) {
            val open = stop.state == StopState.VISIBLE || stop.state == StopState.UNLOCKED
            Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text(
                    text = if (stop.state == StopState.LOCKED) "Locked stop" else stop.title,
                    style = MaterialTheme.typography.bodyLarge,
                    modifier = Modifier.weight(1f)
                )
                Text(text = stopStatus(stop.state, stop.penaltySeconds), style = MaterialTheme.typography.bodySmall)
                if (open && stop.id != current?.id) TextButton(onClick = { actions.selectStop(stop.id) }) { Text("Go here") }
            }
        }
        if (finish == null && !race.closed) {
            TextButton(onClick = { confirm = CONFIRM_ABANDON }, enabled = !state.busy) { Text("Give up this race") }
        }
    }

    when (confirm) {
        CONFIRM_SKIP ->
            Confirm(
                question = "Skip this stop? It adds ${race.skipPenaltySeconds ?: 0} seconds to your time.",
                yes = "Skip",
                onYes = actions::skipStop,
                onClose = { confirm = null }
            )
        CONFIRM_ABANDON ->
            Confirm(
                question = "Give up this race? It will not count, and this cannot be undone.",
                yes = "Give up",
                onYes = actions::abandonRace,
                onClose = { confirm = null }
            )
    }
}

@Composable
private fun StopCard(stop: CurrentStop, race: RaceView, actions: AppViewModel, onSkip: () -> Unit) {
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(text = stop.title, style = MaterialTheme.typography.headlineSmall)
            val challenge = stop.challenge
            if (challenge == null) {
                stop.clue?.let { Text(text = it, style = MaterialTheme.typography.bodyLarge) }
                stop.address?.let { Text(text = it, style = MaterialTheme.typography.bodyMedium) }
                stop.distanceM?.let { Text(text = "About $it m away", style = MaterialTheme.typography.bodyMedium) }
                if (stop.waitingForTeam) {
                    Text(text = "You are checked in. The stop opens when your team is here.", style = MaterialTheme.typography.bodyMedium)
                } else {
                    Text(text = "The stop opens by itself when you arrive.", style = MaterialTheme.typography.bodySmall)
                }
                stop.manualCheckinPenaltySeconds?.let { cost ->
                    OutlinedButton(onClick = actions::checkInManually, modifier = Modifier.fillMaxWidth()) {
                        Text(if (cost > 0) "I'm here (+$cost s)" else "I'm here")
                    }
                }
            } else {
                if (stop.arrival.isNotEmpty()) StoryCards(stop.arrival, actions::assetFile)
                Challenge(challenge, stop.id, actions)
            }
            for (hint in stop.hints) {
                val text = hint.text
                if (text != null) {
                    Text(text = "Hint: $text", style = MaterialTheme.typography.bodyMedium)
                } else if (hint.available) {
                    TextButton(onClick = { actions.useHint(hint.index) }) { Text("Show a hint (+${hint.penaltySeconds} s)") }
                }
            }
            race.skipPenaltySeconds?.let { cost -> TextButton(onClick = onSkip) { Text("Skip this stop (+$cost s)") } }
        }
    }
}

@Composable
private fun Challenge(challenge: ChallengeView, stopId: String, actions: AppViewModel) {
    val context = LocalContext.current
    Text(text = challenge.prompt, style = MaterialTheme.typography.bodyLarge)
    for (clue in challenge.clues) Text(text = "• $clue", style = MaterialTheme.typography.bodyMedium)
    challenge.attemptsLeft?.let { Text(text = "Attempts left: $it", style = MaterialTheme.typography.bodySmall) }
    when {
        challenge.passed -> Text(text = "You have answered. Waiting for your teammates.", style = MaterialTheme.typography.bodyMedium)
        challenge.type == "photo" -> {
            // The id of the photo the camera is taking; it survives the camera app replacing this screen.
            var photo by rememberSaveable { mutableStateOf<String?>(null) }
            val camera =
                rememberLauncherForActivityResult(ActivityResultContracts.TakePicture()) { saved ->
                    val mediaId = photo
                    photo = null
                    if (saved && mediaId != null) actions.photoTaken(mediaId)
                }
            Button(
                onClick = {
                    val target = actions.newPhoto()
                    if (target != null) {
                        try {
                            photo = target.first
                            camera.launch(FileProvider.getUriForFile(context, "${context.packageName}.photos", target.second))
                        } catch (_: ActivityNotFoundException) {
                            photo = null
                            actions.report("This phone has no camera app to take the photo with.")
                        }
                    }
                },
                modifier = Modifier.fillMaxWidth()
            ) { Text("Take the photo") }
        }
        challenge.answerFormat == "multiple_choice" ->
            for (choice in challenge.choices) {
                OutlinedButton(onClick = { actions.answer("", choice.id) }, modifier = Modifier.fillMaxWidth()) { Text(choice.label) }
            }
        else -> {
            var answer by rememberSaveable(stopId) { mutableStateOf("") }
            OutlinedTextField(
                value = answer,
                onValueChange = { answer = it.take(MAX_ANSWER) },
                label = { Text("Your answer") },
                singleLine = true,
                modifier = Modifier.fillMaxWidth()
            )
            Button(
                enabled = answer.isNotBlank(),
                onClick = {
                    actions.answer(answer, "")
                    answer = ""
                },
                modifier = Modifier.fillMaxWidth()
            ) { Text("Answer") }
        }
    }
}

@Composable
private fun FinishCard(finish: Finish, busy: Boolean, onResult: () -> Unit, onDone: () -> Unit) {
    Card(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(text = "Finished!", style = MaterialTheme.typography.headlineMedium)
            Text(text = "Your time: ${clock(finish.adjustedSeconds.toLong())}", style = MaterialTheme.typography.titleLarge)
            Text(text = "On the clock: ${clock(finish.rawSeconds.toLong())}", style = MaterialTheme.typography.bodyLarge)
            if (finish.penaltySeconds > 0) Text(text = "Penalties: +${finish.penaltySeconds} s", style = MaterialTheme.typography.bodyLarge)
            if (finish.bonusSeconds > 0) Text(text = "Bonus: -${finish.bonusSeconds} s", style = MaterialTheme.typography.bodyLarge)
            Text(text = "The server confirms the final time when everything has been sent.", style = MaterialTheme.typography.bodySmall)
            Button(enabled = !busy, onClick = onResult, modifier = Modifier.fillMaxWidth()) { Text("See the result") }
            TextButton(onClick = onDone) { Text("Back to the races") }
        }
    }
}

@Composable
private fun Ended(text: String, onDone: () -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(text = text, style = MaterialTheme.typography.headlineSmall)
        Button(onClick = onDone, modifier = Modifier.fillMaxWidth()) { Text("Back to the races") }
    }
}

@Composable
private fun Confirm(question: String, yes: String, onYes: () -> Unit, onClose: () -> Unit) {
    AlertDialog(
        onDismissRequest = onClose,
        text = { Text(question) },
        confirmButton = {
            TextButton(
                onClick = {
                    onClose()
                    onYes()
                }
            ) { Text(yes) }
        },
        dismissButton = { TextButton(onClick = onClose) { Text("Keep racing") } }
    )
}

private fun stopStatus(state: StopState, penaltySeconds: Int): String {
    val status =
        when (state) {
            StopState.LOCKED -> "locked"
            StopState.VISIBLE -> "find it"
            StopState.UNLOCKED -> "challenge open"
            StopState.COMPLETED -> "done"
            StopState.SKIPPED -> "skipped"
        }
    return if (penaltySeconds > 0) "$status, +$penaltySeconds s" else status
}

/** 3725 seconds as "1:02:05". */
private fun clock(seconds: Long): String = "%d:%02d:%02d".format(seconds / 3600, seconds % 3600 / 60, seconds % 60)

private const val CLOCK_TICK_MS = 500L
private const val MAX_ANSWER = 200
private const val CONFIRM_SKIP = "skip"
private const val CONFIRM_ABANDON = "abandon"
