package app.cityrace.android.race

import app.cityrace.api.ApiException
import app.cityrace.api.CityRaceApi
import app.cityrace.api.HttpRequest
import app.cityrace.api.HttpTransport
import app.cityrace.api.SignedOutException
import app.cityrace.api.UploadSlot
import java.io.File
import java.io.IOException
import java.security.MessageDigest
import java.time.Instant
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * Photos taken during a race, waiting to be uploaded. The files themselves are the queue: a photo
 * stays in [directory] until the server has it, so uploads survive a killed app and a dead zone.
 * The `challenge_attempt` that names the photo syncs on its own, before the upload (api.yaml).
 */
class PhotoUploads(private val directory: File, private val api: CityRaceApi, private val transport: HttpTransport) {
    /** The file a new photo for [stopId] should be written to. Its media id is [mediaId]. */
    fun fileFor(raceId: String, stopId: String, mediaId: String): File {
        val folder = File(directory, raceId).apply { mkdirs() }
        // Stop ids are slugs without dots, so the name splits back into its parts.
        return File(folder, "$mediaId.$stopId.jpg")
    }

    /** The photos of a race that still have to be uploaded. */
    fun waiting(raceId: String): List<File> = File(directory, raceId).listFiles { file ->
        file.isFile && file.name.endsWith(".jpg") && file.length() > 0
    }.orEmpty().sortedBy { it.name }

    /**
     * Uploads what is waiting and returns how many photos are left for another time. A photo that
     * fails stays; one the server refuses for good (too large, wrong race) is dropped.
     */
    suspend fun upload(raceId: String): Int = withContext(Dispatchers.IO) {
        for (file in waiting(raceId)) {
            val parts = file.name.removeSuffix(".jpg").split(".", limit = 2)
            val bytes = file.readBytes()
            try {
                val slot = slot(raceId, parts[0], parts.getOrNull(1), file, bytes)
                val response = transport.send(HttpRequest(slot.method, slot.url, slot.headers, bytes))
                if (response.status in 200..299) {
                    // Asking again is how the server notices that the file has landed.
                    slot(raceId, parts[0], parts.getOrNull(1), file, bytes)
                    file.delete()
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                if (!e.retryable && e.problem.status in PERMANENT) file.delete()
            } catch (_: IOException) {
                // No connection: the photo waits.
            } catch (_: SignedOutException) {
                // Signed out: the photo waits for the next session.
            }
        }
        waiting(raceId).size
    }

    private suspend fun slot(raceId: String, mediaId: String, stopId: String?, file: File, bytes: ByteArray): UploadSlot =
        api.createMediaUpload(
            raceId = raceId,
            mediaId = mediaId,
            kind = "challenge_photo",
            mimeType = "image/jpeg",
            bytes = bytes.size.toLong(),
            capturedAt = Instant.ofEpochMilli(file.lastModified()),
            sha256 = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) },
            stopId = stopId
        )

    private companion object {
        /** Refusals that sending the same photo again cannot change. */
        val PERMANENT = setOf(403, 404, 409, 413, 415)
    }
}
