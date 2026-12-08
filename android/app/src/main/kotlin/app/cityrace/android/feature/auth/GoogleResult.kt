package app.cityrace.android.feature.auth

import android.content.Context
import androidx.credentials.CredentialManager
import androidx.credentials.CustomCredential
import androidx.credentials.GetCredentialRequest
import androidx.credentials.exceptions.GetCredentialCancellationException
import androidx.credentials.exceptions.GetCredentialException
import com.google.android.libraries.identity.googleid.GetGoogleIdOption
import com.google.android.libraries.identity.googleid.GoogleIdTokenCredential
import com.google.android.libraries.identity.googleid.GoogleIdTokenParsingException
import java.security.SecureRandom

/** The outcome of asking Google who the player is. */
sealed interface GoogleResult {
    /** [idToken] goes to `POST /v1/auth/google` together with the [nonce] it was issued for. */
    data class Token(val idToken: String, val nonce: String) : GoogleResult

    /** The player closed the sheet; nothing to report. */
    data object Cancelled : GoogleResult

    data class Failed(val message: String) : GoogleResult
}

/**
 * Shows Google's account sheet (Credential Manager) and returns an ID token issued for the
 * backend's OAuth client. [context] must be the activity, because the sheet is shown on top of it.
 */
suspend fun requestGoogleIdToken(context: Context, serverClientId: String): GoogleResult {
    val nonce = ByteArray(24).also { SecureRandom().nextBytes(it) }.joinToString("") { "%02x".format(it) }
    val option =
        GetGoogleIdOption
            .Builder()
            .setFilterByAuthorizedAccounts(false)
            .setServerClientId(serverClientId)
            .setNonce(nonce)
            .build()
    val request = GetCredentialRequest.Builder().addCredentialOption(option).build()
    return try {
        val credential = CredentialManager.create(context).getCredential(context, request).credential
        if (credential is CustomCredential && credential.type == GoogleIdTokenCredential.TYPE_GOOGLE_ID_TOKEN_CREDENTIAL) {
            GoogleResult.Token(GoogleIdTokenCredential.createFrom(credential.data).idToken, nonce)
        } else {
            GoogleResult.Failed("Google sign-in returned something unexpected. Try again.")
        }
    } catch (_: GetCredentialCancellationException) {
        GoogleResult.Cancelled
    } catch (_: GetCredentialException) {
        GoogleResult.Failed("Google sign-in is not available on this device right now.")
    } catch (_: GoogleIdTokenParsingException) {
        GoogleResult.Failed("Google sign-in returned something unexpected. Try again.")
    }
}
