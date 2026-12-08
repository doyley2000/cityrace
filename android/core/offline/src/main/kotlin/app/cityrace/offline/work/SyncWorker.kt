package app.cityrace.offline.work

import android.content.Context
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import app.cityrace.offline.SyncEngine
import app.cityrace.offline.SyncStalledException
import java.io.IOException
import java.util.concurrent.TimeUnit

/**
 * Implemented by the `Application`, so the worker can reach the app's one [SyncEngine] without
 * this module knowing how the app wires its dependencies.
 */
interface SyncEngineProvider {
    val syncEngine: SyncEngine
}

/**
 * Uploads a race's outbox in the background. It runs only with a network connection and
 * WorkManager retries it with exponential backoff, so events recorded in a subway tunnel go out
 * once the phone is back above ground, even if the app was closed in between.
 */
class SyncWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result {
        val raceId = inputData.getString(KEY_RACE_ID) ?: return Result.failure()
        val engine = (applicationContext as? SyncEngineProvider)?.syncEngine ?: return Result.failure()
        return try {
            engine.drain(raceId)
            Result.success()
        } catch (e: IOException) {
            // No connection, a timeout or a 5xx: the events are still in the outbox.
            Result.retry()
        } catch (e: SyncStalledException) {
            Result.failure()
        }
    }

    companion object {
        private const val KEY_RACE_ID = "race_id"
        private const val FIRST_RETRY_SECONDS = 30L

        /**
         * Asks for a sync of [raceId] as soon as there is a connection. Safe to call after every
         * recorded event: requests for the same race queue up behind the one that is running.
         */
        fun schedule(context: Context, raceId: String) {
            val request =
                OneTimeWorkRequestBuilder<SyncWorker>()
                    .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                    .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, FIRST_RETRY_SECONDS, TimeUnit.SECONDS)
                    .setInputData(workDataOf(KEY_RACE_ID to raceId))
                    .build()
            WorkManager.getInstance(context).enqueueUniqueWork("sync-$raceId", ExistingWorkPolicy.APPEND_OR_REPLACE, request)
        }
    }
}
