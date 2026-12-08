package app.cityrace.android.data

import android.content.Context
import app.cityrace.android.race.SharingChoice
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * The race in which the racer stopped sharing their position, in the app's private preferences.
 * One race is in play at a time, so one id is all there is to keep.
 */
class PrefsSharingChoice(context: Context) : SharingChoice {
    private val prefs = context.applicationContext.getSharedPreferences("team_sharing", Context.MODE_PRIVATE)

    override suspend fun paused(raceId: String): Boolean = withContext(Dispatchers.IO) { prefs.getString(KEY, null) == raceId }

    override suspend fun set(raceId: String, paused: Boolean) {
        withContext(Dispatchers.IO) {
            val editor = prefs.edit()
            if (paused) editor.putString(KEY, raceId) else editor.remove(KEY)
            editor.commit()
        }
    }

    private companion object {
        const val KEY = "paused_race"
    }
}
