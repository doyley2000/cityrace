package app.cityrace.android

import android.app.Application
import app.cityrace.offline.SyncEngine
import app.cityrace.offline.work.SyncEngineProvider
import dagger.hilt.android.HiltAndroidApp
import javax.inject.Inject

/** Process entry point; Hilt builds the dependency graph from here. */
@HiltAndroidApp
class CityRaceApp :
    Application(),
    SyncEngineProvider {
    @Inject
    lateinit var engine: SyncEngine

    /** The background sync worker reaches the app's one engine through this. */
    override val syncEngine: SyncEngine get() = engine
}
