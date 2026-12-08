package app.cityrace.location

import android.Manifest
import android.annotation.SuppressLint
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.os.Build
import com.google.android.gms.location.ActivityRecognition
import com.google.android.gms.location.ActivityRecognitionResult
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.callbackFlow

/**
 * [ActivitySource] over Google's activity recognition. Results arrive as broadcasts to a receiver
 * that lives only as long as the flow is collected, so nothing is recognised outside a race.
 */
class PlayActivitySource(context: Context, private val intervalMs: Long = 10_000) : ActivitySource {
    private val appContext = context.applicationContext
    private val client = ActivityRecognition.getClient(appContext)

    /** Before Android 10 the permission is granted at install; from 10 on the racer is asked. */
    private fun permitted(): Boolean = Build.VERSION.SDK_INT < Build.VERSION_CODES.Q ||
        appContext.checkSelfPermission(Manifest.permission.ACTIVITY_RECOGNITION) == PackageManager.PERMISSION_GRANTED

    @SuppressLint("MissingPermission") // checked by permitted()
    override fun results(): Flow<ActivityResult> =
        callbackFlow {
            // The racer may answer the permission question after the race screen is up.
            while (!permitted()) delay(PERMISSION_POLL_MS)

            val action = "${appContext.packageName}.ACTIVITY_RESULT"
            val receiver =
                object : BroadcastReceiver() {
                    override fun onReceive(context: Context, intent: Intent) {
                        val result = ActivityRecognitionResult.extractResult(intent) ?: return
                        trySend(ActivityResult(result.probableActivities.map { ActivityCandidate(it.type, it.confidence) }))
                    }
                }
            val filter = IntentFilter(action)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                appContext.registerReceiver(receiver, filter, Context.RECEIVER_NOT_EXPORTED)
            } else {
                appContext.registerReceiver(receiver, filter)
            }
            // Play services fills the result into the intent, so the PendingIntent has to be mutable.
            // The intent names this app's package: nobody else receives it.
            val flags =
                PendingIntent.FLAG_UPDATE_CURRENT or
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) PendingIntent.FLAG_MUTABLE else 0
            val pending = PendingIntent.getBroadcast(appContext, 0, Intent(action).setPackage(appContext.packageName), flags)
            client.requestActivityUpdates(intervalMs, pending)
            awaitClose {
                client.removeActivityUpdates(pending)
                appContext.unregisterReceiver(receiver)
            }
        }

    private companion object {
        const val PERMISSION_POLL_MS = 3_000L
    }
}
