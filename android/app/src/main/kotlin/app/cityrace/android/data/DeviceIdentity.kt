package app.cityrace.android.data

import android.content.Context
import android.os.Build
import app.cityrace.android.BuildConfig
import app.cityrace.api.DeviceInfo
import java.util.UUID

/** A random id for this install, made once. It names the device in sign-in and in sync batches. */
class DeviceIdentity(context: Context) {
    private val prefs = context.applicationContext.getSharedPreferences("device", Context.MODE_PRIVATE)

    val deviceId: String by lazy {
        prefs.getString(KEY, null) ?: UUID.randomUUID().toString().also { prefs.edit().putString(KEY, it).apply() }
    }

    fun info(): DeviceInfo =
        DeviceInfo(deviceId, platform = "android", appVersion = BuildConfig.VERSION_NAME, osVersion = Build.VERSION.RELEASE)

    private companion object {
        const val KEY = "device_id"
    }
}
