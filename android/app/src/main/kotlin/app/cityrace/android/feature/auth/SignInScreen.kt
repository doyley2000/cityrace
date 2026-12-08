package app.cityrace.android.feature.auth

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import app.cityrace.android.BuildConfig
import app.cityrace.android.R
import app.cityrace.android.flow.AppState
import app.cityrace.android.ui.ErrorLine
import kotlinx.coroutines.launch

/**
 * Sign-in. Google goes through Credential Manager; the e-mail form below it exists only in debug
 * builds and only works against a server with dev login switched on.
 */
@Composable
fun SignInScreen(
    state: AppState,
    onGoogle: (idToken: String, nonce: String) -> Unit,
    onDev: (email: String, name: String) -> Unit,
    onProblem: (String?) -> Unit
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val googleClientId = BuildConfig.GOOGLE_SERVER_CLIENT_ID

    Column(
        modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
        horizontalAlignment = Alignment.CenterHorizontally
    ) {
        Text(text = stringResource(R.string.app_name), style = MaterialTheme.typography.displaySmall)
        Text(text = stringResource(R.string.home_tagline), style = MaterialTheme.typography.bodyLarge)

        Button(
            enabled = !state.busy && googleClientId.isNotBlank(),
            modifier = Modifier.fillMaxWidth().padding(top = 24.dp),
            onClick = {
                scope.launch {
                    when (val result = requestGoogleIdToken(context, googleClientId)) {
                        is GoogleResult.Token -> onGoogle(result.idToken, result.nonce)
                        is GoogleResult.Failed -> onProblem(result.message)
                        GoogleResult.Cancelled -> onProblem(null)
                    }
                }
            }
        ) {
            Text("Continue with Google")
        }
        if (googleClientId.isBlank()) {
            Text(text = "Google sign-in is not configured in this build.", style = MaterialTheme.typography.bodySmall)
        }

        if (BuildConfig.DEBUG) {
            var email by rememberSaveable { mutableStateOf("") }
            var name by rememberSaveable { mutableStateOf("") }
            Text(
                text = "Developer sign-in (${BuildConfig.API_BASE_URL})",
                style = MaterialTheme.typography.labelLarge,
                modifier = Modifier.padding(top = 24.dp)
            )
            OutlinedTextField(value = email, onValueChange = {
                email = it
            }, label = { Text("E-mail") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            OutlinedTextField(value = name, onValueChange = {
                name = it
            }, label = { Text("Display name") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            OutlinedButton(enabled = !state.busy && email.contains('@'), modifier = Modifier.fillMaxWidth(), onClick = {
                onDev(email, name)
            }) {
                Text("Sign in to the dev server")
            }
        }

        ErrorLine(state)
    }
}
