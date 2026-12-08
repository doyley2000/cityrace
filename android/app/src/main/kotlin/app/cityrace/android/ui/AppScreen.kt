package app.cityrace.android.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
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
import app.cityrace.android.feature.lobby.LobbyScreen
import app.cityrace.android.flow.AppState
import app.cityrace.android.flow.Screen

/** Draws whichever screen the flow is on. Navigation is the flow's state, so there is no back stack to keep in step. */
@Composable
fun AppScreen(state: AppState, actions: AppViewModel) {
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
                        onCreateTeam = actions::createTeam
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
                is Screen.Racing -> RacingPlaceholder(screen)
            }
        }
    }
}

/** Shown once the clock runs. The race screen (stops, challenges, check-in) replaces it in A5. */
@Composable
private fun RacingPlaceholder(screen: Screen.Racing) {
    Column(
        modifier = Modifier.fillMaxSize(),
        verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.CenterHorizontally
    ) {
        Text(text = screen.mapTitle, style = MaterialTheme.typography.headlineMedium)
        Text(text = "The clock is running.", style = MaterialTheme.typography.bodyLarge, modifier = Modifier.padding(top = 8.dp))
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
