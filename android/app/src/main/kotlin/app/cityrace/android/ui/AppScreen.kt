package app.cityrace.android.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import app.cityrace.android.AppViewModel
import app.cityrace.android.feature.auth.SignInScreen
import app.cityrace.android.feature.catalogue.CatalogueScreen
import app.cityrace.android.feature.catalogue.MapDetailScreen
import app.cityrace.android.feature.leaderboard.LeaderboardScreen
import app.cityrace.android.feature.leaderboard.ResultsScreen
import app.cityrace.android.feature.lobby.LobbyScreen
import app.cityrace.android.feature.race.RaceScreen
import app.cityrace.android.flow.AppState
import app.cityrace.android.flow.Screen
import app.cityrace.android.race.RaceView

/** Draws whichever screen the flow is on. Navigation is the flow's state, so there is no back stack to keep in step. */
@Composable
fun AppScreen(state: AppState, race: RaceView?, actions: AppViewModel) {
    Scaffold(modifier = Modifier.fillMaxSize()) { padding ->
        Box(modifier = Modifier.fillMaxSize().padding(padding).padding(horizontal = 20.dp, vertical = 12.dp)) {
            when (val screen = state.screen) {
                Screen.Loading -> CircularProgressIndicator(modifier = Modifier.align(Alignment.Center))
                Screen.SignIn -> SignInScreen(
                    state,
                    onGoogle = actions::signInWithGoogle,
                    onDev = actions::signInDev,
                    onProblem = actions::report
                )
                is Screen.Catalogue ->
                    CatalogueScreen(
                        state = state,
                        screen = screen,
                        onOpen = actions::openMap,
                        onRefresh = actions::refreshCatalogue,
                        onJoin = actions::joinTeam,
                        onSignOut = actions::signOut
                    )
                is Screen.MapDetail -> {
                    BackHandler(onBack = actions::backToCatalogue)
                    MapDetailScreen(
                        state,
                        screen.map,
                        onBack = actions::backToCatalogue,
                        onSolo = actions::startSolo,
                        onCreateTeam = actions::createTeam,
                        onLeaderboard = actions::openLeaderboard
                    )
                }
                is Screen.Lobby -> {
                    BackHandler(onBack = actions::leaveLobby)
                    LobbyScreen(
                        state = state,
                        lobby = screen,
                        onDownload = actions::download,
                        onStart = actions::start,
                        onLeave = actions::leaveLobby,
                        onProblem = actions::report
                    )
                }
                is Screen.Racing -> {
                    // Back must not drop a running race by accident; giving up is a button with a question.
                    BackHandler {}
                    if (race == null) {
                        CircularProgressIndicator(modifier = Modifier.align(Alignment.Center))
                    } else {
                        RaceScreen(state, screen, race, actions)
                    }
                }
                is Screen.Results -> {
                    BackHandler(onBack = actions::closeRace)
                    ResultsScreen(state, screen, onLeaderboard = actions::openLeaderboard, onDone = actions::closeRace)
                }
                is Screen.Leaderboard -> {
                    BackHandler(onBack = actions::closeLeaderboard)
                    LeaderboardScreen(state, screen, onShow = actions::showLeaderboard, onBack = actions::closeLeaderboard)
                }
            }
        }
    }
}

/** The line every screen shows when the last action failed. */
@Composable
fun ErrorLine(state: AppState, modifier: Modifier = Modifier) {
    state.error?.let {
        Text(
            text = it,
            color = MaterialTheme.colorScheme.error,
            style = MaterialTheme.typography.bodyMedium,
            modifier = modifier.fillMaxWidth()
        )
    }
}
