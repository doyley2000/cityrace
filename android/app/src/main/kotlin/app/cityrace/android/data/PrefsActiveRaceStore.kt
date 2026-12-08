package app.cityrace.android.data

import android.content.Context
import app.cityrace.android.flow.ActiveRaceStore
import app.cityrace.android.flow.Screen
import java.time.Instant
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

/** The race in play, in the app's private preferences, so a restart goes straight back into it. */
class PrefsActiveRaceStore(context: Context) : ActiveRaceStore {
    private val prefs = context.applicationContext.getSharedPreferences("active_race", Context.MODE_PRIVATE)

    override suspend fun load(): Screen.Racing? = withContext(Dispatchers.IO) {
        val json = prefs.getString(KEY, null) ?: return@withContext null
        try {
            val saved = Json.parseToJsonElement(json).jsonObject
            Screen.Racing(
                raceId = saved.getValue("race_id").jsonPrimitive.content,
                mapId = saved.getValue("map_id").jsonPrimitive.content,
                mapVersion = saved.getValue("map_version").jsonPrimitive.int,
                mapTitle = saved.getValue("map_title").jsonPrimitive.content,
                startedAt = (saved["started_at"] as? JsonPrimitive)?.content?.let(Instant::parse),
                users = saved.getValue("users").jsonArray.map { it.jsonPrimitive.content },
                names = (saved["names"] as? JsonObject).orEmpty().mapValues { it.value.jsonPrimitive.content }
            )
        } catch (_: SerializationException) {
            null
        } catch (_: RuntimeException) {
            null // written by an incompatible build: the race is found again from the lobby
        }
    }

    override suspend fun save(race: Screen.Racing?) {
        withContext(Dispatchers.IO) {
            val editor = prefs.edit()
            if (race == null) {
                editor.remove(KEY)
            } else {
                val json =
                    buildJsonObject {
                        put("race_id", race.raceId)
                        put("map_id", race.mapId)
                        put("map_version", race.mapVersion)
                        put("map_title", race.mapTitle)
                        race.startedAt?.let { put("started_at", it.toString()) }
                        putJsonArray("users") { race.users.forEach { add(JsonPrimitive(it)) } }
                        putJsonObject("names") { race.names.forEach { (id, name) -> put(id, name) } }
                    }
                editor.putString(KEY, json.toString())
            }
            editor.commit()
        }
    }

    private companion object {
        const val KEY = "race"
    }
}
