package app.cityrace.android.feature.race

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import androidx.core.content.ContextCompat
import app.cityrace.android.MainActivity
import app.cityrace.android.R

/**
 * Keeps a race going while the phone is locked or another app is in front. The race itself runs
 * in the app (positions, breadcrumbs, check-ins, sync); this service only tells Android, with a
 * notification the racer can see, that the app is following their location and must stay alive.
 *
 * It is started with the race on screen and stopped when the race is over or left. Without the
 * location permission there is nothing to follow, so it does not start.
 */
class RaceService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val manager = getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(NotificationChannel(CHANNEL, "Race in progress", NotificationManager.IMPORTANCE_LOW))
        val open =
            PendingIntent.getActivity(
                this,
                0,
                Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
                PendingIntent.FLAG_IMMUTABLE
            )
        val notification =
            Notification.Builder(this, CHANNEL)
                .setContentTitle("Race in progress")
                .setContentText("CityRace is following your location until the race ends.")
                .setSmallIcon(R.drawable.ic_launcher_foreground)
                .setOngoing(true)
                .setContentIntent(open)
                .build()
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                startForeground(NOTIFICATION_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_LOCATION)
            } else {
                startForeground(NOTIFICATION_ID, notification)
            }
        } catch (_: SecurityException) {
            // The location permission was taken away in the meantime.
            stopSelf()
        } catch (_: IllegalStateException) {
            // Android refuses a start from the background; the race goes on while the app is in front.
            stopSelf()
        }
        return START_NOT_STICKY
    }

    /** The app was swiped away: the race no longer runs, so nothing is followed. */
    override fun onTaskRemoved(rootIntent: Intent?) {
        stopSelf()
    }

    companion object {
        private const val CHANNEL = "race"
        private const val NOTIFICATION_ID = 1

        /** Starts following, if the racer has allowed location. Call with the race on screen. */
        fun start(context: Context) {
            val allowed =
                listOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION).any {
                    ContextCompat.checkSelfPermission(context, it) == PackageManager.PERMISSION_GRANTED
                }
            if (!allowed) return
            try {
                ContextCompat.startForegroundService(context, Intent(context, RaceService::class.java))
            } catch (_: IllegalStateException) {
                // Not in front any more; see onStartCommand.
            }
        }

        fun stop(context: Context) {
            context.stopService(Intent(context, RaceService::class.java))
        }
    }
}
