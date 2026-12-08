package app.cityrace.android.data

import android.content.Context
import app.cityrace.api.AuthTokens
import app.cityrace.api.CityRaceJson
import app.cityrace.api.TokenStore
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerializationException

/**
 * The session in the app's private preferences. The file is readable only by this app, and
 * `allowBackup` is off, so the refresh token does not leave the device.
 */
class PrefsTokenStore(context: Context) : TokenStore {
    private val prefs = context.applicationContext.getSharedPreferences("session", Context.MODE_PRIVATE)

    override suspend fun load(): AuthTokens? = withContext(Dispatchers.IO) {
        val json = prefs.getString(KEY, null) ?: return@withContext null
        try {
            CityRaceJson.decodeFromString(AuthTokens.serializer(), json)
        } catch (_: SerializationException) {
            null // written by an incompatible build: sign in again
        }
    }

    override suspend fun save(tokens: AuthTokens?) {
        withContext(Dispatchers.IO) {
            val editor = prefs.edit()
            if (tokens == null) editor.remove(KEY) else editor.putString(KEY, CityRaceJson.encodeToString(AuthTokens.serializer(), tokens))
            editor.commit()
        }
    }

    private companion object {
        const val KEY = "tokens"
    }
}
