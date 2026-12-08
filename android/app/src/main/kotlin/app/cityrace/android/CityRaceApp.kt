package app.cityrace.android

import android.app.Application
import dagger.hilt.android.HiltAndroidApp

/** Process entry point; Hilt builds the dependency graph from here. */
@HiltAndroidApp
class CityRaceApp : Application()
