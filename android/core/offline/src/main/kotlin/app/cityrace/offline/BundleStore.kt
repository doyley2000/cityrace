package app.cityrace.offline

import java.io.File
import java.io.IOException
import java.security.MessageDigest
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long

/** Downloads the bytes of one asset. The app implements this with its HTTP client; tests script it. */
fun interface AssetFetcher {
    suspend fun fetch(url: String): ByteArray
}

/** One entry of a bundle's download manifest (api.yaml `RaceBundle.assets[]`). */
data class BundleAsset(val id: String, val sha256: String, val bytes: Long, val mimeType: String?, val requiredOffline: Boolean)

/** What is stored about a bundle next to its assets. */
data class BundleRecord(
    val mapId: String,
    val version: Int,
    /** Sent to the server in `setReady`. */
    val bundleSha256: String,
    /** The bundle-form map document, as JSON. */
    val document: String,
    /** When the presigned asset URLs of this download expire (RFC 3339). */
    val assetsExpireAt: String
)

/** A bundle on this device. */
data class InstalledBundle(
    val mapId: String,
    val version: Int,
    val bundleSha256: String,
    val assets: List<BundleAsset>,
    /** Ids of `required_offline` assets that are not on disk yet. Empty means the race can start offline. */
    val missingAssetIds: List<String>
) {
    val ready: Boolean get() = missingAssetIds.isEmpty()
}

/** The bundle JSON is not a `RaceBundle`. */
class BundleMalformedException(message: String, cause: Throwable? = null) : Exception(message, cause)

/** The downloaded bytes do not have the size or SHA-256 the manifest promises. */
class AssetCorruptException(val assetId: String) : IOException("asset $assetId failed verification")

/** The database side of the bundle cache (Room in the app, a map in tests). */
interface BundleRecords {
    /** Stores a bundle and its manifest, replacing what was stored for the same map version. */
    suspend fun replace(record: BundleRecord, assets: List<BundleAsset>)

    suspend fun find(mapId: String, version: Int): BundleRecord?

    /** The manifest of a stored bundle, ordered by asset id. */
    suspend fun assets(mapId: String, version: Int): List<BundleAsset>

    suspend fun delete(mapId: String, version: Int)

    /** The checksums of every asset of every stored bundle. */
    suspend fun allSha256(): Set<String>
}

/**
 * The bundle cache: the map document in the database, asset files on disk named by their SHA-256.
 *
 * Files are content-addressed, so an asset shared by two map versions is stored once and a
 * half-finished install resumes where it stopped.
 */
class BundleStore(private val records: BundleRecords, private val assetsDirectory: File) {
    /**
     * Stores a `RaceBundle` response and downloads every `required_offline` asset that is not on
     * disk yet, verifying size and SHA-256 before a file is kept.
     *
     * Throws on the first asset that cannot be fetched or fails verification; what was already
     * downloaded stays, so calling again with a fresh bundle (new presigned URLs) resumes.
     * [progress] is called with (assets done, assets needed).
     */
    suspend fun install(bundle: String, fetcher: AssetFetcher, progress: (Int, Int) -> Unit = { _, _ -> }): InstalledBundle {
        val record: BundleRecord
        val manifest: List<Pair<BundleAsset, String>>
        try {
            val envelope = Json.parseToJsonElement(bundle).jsonObject
            record =
                BundleRecord(
                    mapId = envelope.text("map_id"),
                    version = envelope.getValue("version").jsonPrimitive.int,
                    bundleSha256 = envelope.text("bundle_sha256"),
                    document = envelope.getValue("document").jsonObject.toString(),
                    assetsExpireAt = envelope.text("assets_expire_at")
                )
            manifest =
                envelope.getValue("assets").jsonArray.map {
                    val asset = it.jsonObject
                    BundleAsset(
                        id = asset.text("id"),
                        sha256 = asset.text("sha256").lowercase(),
                        bytes = asset.getValue("bytes").jsonPrimitive.long,
                        mimeType = asset["mime_type"]?.jsonPrimitive?.content,
                        requiredOffline = asset.getValue("required_offline").jsonPrimitive.boolean
                    ) to asset.text("uri")
                }
        } catch (e: RuntimeException) {
            // Bad JSON, a missing field or a field of the wrong type.
            throw BundleMalformedException("not a RaceBundle: ${e.message}", e)
        }
        records.replace(record, manifest.map { it.first })

        val needed = manifest.filter { (asset, _) -> asset.requiredOffline && !file(asset.sha256).exists() }
        progress(0, needed.size)
        needed.forEachIndexed { done, (asset, uri) ->
            keep(asset, fetcher.fetch(uri))
            progress(done + 1, needed.size)
        }
        return installed(record.mapId, record.version) ?: throw BundleMalformedException("bundle disappeared during install")
    }

    /** The bundle of a map version on this device, or null if it was never installed. */
    suspend fun installed(mapId: String, version: Int): InstalledBundle? {
        val record = records.find(mapId, version) ?: return null
        val assets = records.assets(mapId, version)
        val missing = assets.filter { it.requiredOffline && !file(it.sha256).exists() }.map { it.id }
        return InstalledBundle(mapId, version, record.bundleSha256, assets, missing)
    }

    /** The bundle-form map document, as JSON for `MapDefinition.parse` and the content screens. */
    suspend fun document(mapId: String, version: Int): String? = records.find(mapId, version)?.document

    /** When the presigned URLs of the stored bundle expire (RFC 3339), or null if it is not installed. */
    suspend fun assetsExpireAt(mapId: String, version: Int): String? = records.find(mapId, version)?.assetsExpireAt

    /** The local file of an asset of an installed bundle, or null if it is unknown or not downloaded. */
    suspend fun assetFile(mapId: String, version: Int, assetId: String): File? =
        records.assets(mapId, version).firstOrNull { it.id == assetId }?.let { file(it.sha256) }?.takeIf { it.exists() }

    /** Stores an asset that was fetched on demand (one that is not `required_offline`), after the same verification. */
    suspend fun store(mapId: String, version: Int, assetId: String, data: ByteArray) {
        val asset = records.assets(mapId, version).firstOrNull { it.id == assetId } ?: throw AssetCorruptException(assetId)
        keep(asset, data)
    }

    /** Forgets a bundle and deletes the asset files no other installed bundle uses. */
    suspend fun remove(mapId: String, version: Int) {
        val own = records.assets(mapId, version).map { it.sha256 }.toSet()
        records.delete(mapId, version)
        val used = records.allSha256()
        withContext(Dispatchers.IO) { (own - used).forEach { file(it).delete() } }
    }

    private suspend fun keep(asset: BundleAsset, data: ByteArray) {
        if (data.size.toLong() != asset.bytes || sha256Hex(data) != asset.sha256) throw AssetCorruptException(asset.id)
        withContext(Dispatchers.IO) {
            assetsDirectory.mkdirs()
            // Write beside the target and rename: a file under its final name is always complete and verified.
            val partial = File(assetsDirectory, "${asset.sha256}.part")
            partial.writeBytes(data)
            if (!partial.renameTo(file(asset.sha256))) {
                partial.delete()
                throw IOException("could not store asset ${asset.id}")
            }
        }
    }

    private fun file(sha256: String): File = File(assetsDirectory, sha256.lowercase())

    private fun JsonObject.text(key: String): String = getValue(key).jsonPrimitive.content
}

/** SHA-256 of [data] as lowercase hex. */
fun sha256Hex(data: ByteArray): String = MessageDigest.getInstance("SHA-256").digest(data).joinToString("") { "%02x".format(it) }
