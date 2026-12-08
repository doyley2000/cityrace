package app.cityrace.location

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.location.Location
import android.os.Looper
import com.google.android.gms.location.LocationCallback
import com.google.android.gms.location.LocationRequest
import com.google.android.gms.location.LocationResult
import com.google.android.gms.location.LocationServices
import com.google.android.gms.location.Priority
import com.google.android.gms.tasks.CancellationTokenSource
import kotlin.coroutines.resume
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.suspendCancellableCoroutine

/** [LocationSource] over Google's fused location provider. Without location permission it yields nothing. */
class FusedLocationSource(context: Context, private val intervalMs: Long = 2_000) : LocationSource {
    private val appContext = context.applicationContext
    private val client = LocationServices.getFusedLocationProviderClient(appContext)

    private fun permitted(): Boolean =
        appContext.checkSelfPermission(Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED ||
            appContext.checkSelfPermission(Manifest.permission.ACCESS_COARSE_LOCATION) == PackageManager.PERMISSION_GRANTED

    @SuppressLint("MissingPermission") // checked by permitted()
    override fun fixes(): Flow<LocationFix> =
        callbackFlow {
            if (!permitted()) {
                close()
                return@callbackFlow
            }
            val callback =
                object : LocationCallback() {
                    override fun onLocationResult(result: LocationResult) {
                        for (location in result.locations) trySend(location.toFix())
                    }
                }
            val request = LocationRequest.Builder(
                Priority.PRIORITY_HIGH_ACCURACY,
                intervalMs
            ).setMinUpdateIntervalMillis(intervalMs / 2).build()
            client.requestLocationUpdates(request, callback, Looper.getMainLooper())
            awaitClose { client.removeLocationUpdates(callback) }
        }

    @SuppressLint("MissingPermission") // checked by permitted()
    override suspend fun current(): LocationFix? {
        if (!permitted()) return null
        val cancel = CancellationTokenSource()
        return suspendCancellableCoroutine { continuation ->
            continuation.invokeOnCancellation { cancel.cancel() }
            client
                .getCurrentLocation(Priority.PRIORITY_HIGH_ACCURACY, cancel.token)
                .addOnSuccessListener { location: Location? -> if (continuation.isActive) continuation.resume(location?.toFix()) }
                .addOnFailureListener { if (continuation.isActive) continuation.resume(null) }
                .addOnCanceledListener { if (continuation.isActive) continuation.resume(null) }
        }
    }

    private fun Location.toFix() = LocationFix(
        lat = latitude,
        lng = longitude,
        accuracyM = if (hasAccuracy()) accuracy else 100f,
        monotonicMs = elapsedRealtimeNanos / 1_000_000,
        timeMs = time,
        speedMps = if (hasSpeed()) speed else null
    )
}
