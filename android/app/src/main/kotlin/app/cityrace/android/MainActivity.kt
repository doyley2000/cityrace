package app.cityrace.android

import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.runtime.getValue
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import app.cityrace.android.ui.AppScreen
import app.cityrace.android.ui.CityRaceTheme
import dagger.hilt.android.AndroidEntryPoint

@AndroidEntryPoint
class MainActivity : ComponentActivity() {
    private val viewModel: AppViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (savedInstanceState == null) handleInvite(intent)
        setContent {
            CityRaceTheme {
                val state by viewModel.state.collectAsStateWithLifecycle()
                val race by viewModel.race.collectAsStateWithLifecycle()
                AppScreen(state, race, viewModel)
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        handleInvite(intent)
    }

    /** `https://cityrace.app/join/ABC234` opens the app on that team's lobby. */
    private fun handleInvite(intent: Intent?) {
        val link = intent?.data ?: return
        if (intent.action != Intent.ACTION_VIEW || link.pathSegments.firstOrNull() != "join") return
        link.lastPathSegment?.takeIf { it.isNotBlank() && it != "join" }?.let(viewModel::openInvite)
    }
}
