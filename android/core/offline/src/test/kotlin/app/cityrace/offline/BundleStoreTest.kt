package app.cityrace.offline

import java.io.File
import java.io.IOException
import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir

class BundleStoreTest {
    @TempDir
    lateinit var directory: File

    private val records = MemoryBundleRecords()
    private val store by lazy { BundleStore(records, File(directory, "assets")) }

    private val audio = "pretend this is an mp3".toByteArray()
    private val image = "pretend this is a jpeg".toByteArray()
    private val extra = "an optional video".toByteArray()

    private data class Asset(val id: String, val data: ByteArray, val required: Boolean)

    private val all get() = listOf(Asset("intro-audio", audio, true), Asset("lion-photo", image, true), Asset("bonus-video", extra, false))

    /** A `RaceBundle` response whose document is a small but real map. */
    private fun bundle(version: Int = 1, assets: List<Asset>): String {
        val manifest =
            assets.joinToString(",") {
                """
                {"id":"${it.id}","uri":"https://cdn.example/v$version/${it.id}","bytes":${it.data.size},
                 "sha256":"${sha256Hex(it.data)}","mime_type":"application/octet-stream","required_offline":${it.required}}
                """.trimIndent()
            }
        return """
            {"map_id":"nyc-test","version":$version,"bundle_sha256":"abc123","generated_at":"2026-12-08T07:00:00Z",
             "assets_expire_at":"2026-12-09T07:00:00Z","total_bytes":0,
             "document":{"schema_version":"1.0.0","route":{"mode":"linear"},
               "rules":{"scoring":{"time_limit_seconds":7200}},
               "stops":[{"id":"a","location":{"lat":40.75272,"lng":-73.97722},"challenge":{"type":"question"}}]},
             "assets":[$manifest]}
        """.trimIndent()
    }

    private fun fetcher(version: Int = 1) = ScriptedFetcher(
        mapOf(
            "https://cdn.example/v$version/intro-audio" to audio,
            "https://cdn.example/v$version/lion-photo" to image,
            "https://cdn.example/v$version/bonus-video" to extra
        )
    )

    private fun <T : Throwable> failsWith(type: Class<T>, block: suspend () -> Unit): T = assertThrows(type) { runBlocking { block() } }

    @Test
    fun `install downloads and verifies the required assets`() = runBlocking {
        val fetcher = fetcher()
        val installed = store.install(bundle(assets = all), fetcher)

        assertTrue(installed.ready)
        assertEquals("abc123", installed.bundleSha256)
        assertEquals(listOf("bonus-video", "intro-audio", "lion-photo"), installed.assets.map { it.id })
        // Only what the race needs offline is downloaded up front.
        assertEquals(listOf("https://cdn.example/v1/intro-audio", "https://cdn.example/v1/lion-photo"), fetcher.fetched.sorted())

        assertArrayEquals(audio, store.assetFile("nyc-test", 1, "intro-audio")!!.readBytes())
        assertNull(store.assetFile("nyc-test", 1, "bonus-video"))
        assertNull(store.assetFile("nyc-test", 1, "no-such-asset"))
        assertEquals(installed, store.installed("nyc-test", 1))
        assertNull(store.installed("nyc-test", 2))
        // Nothing half-written is left beside the files.
        assertTrue(File(directory, "assets").list()!!.none { it.endsWith(".part") })
    }

    @Test
    fun `the stored document and expiry come back`() = runBlocking {
        store.install(bundle(assets = emptyList()), fetcher())
        val document = store.document("nyc-test", 1)!!
        assertTrue(document.contains("\"time_limit_seconds\":7200"))
        assertTrue(document.startsWith("{") && document.contains("\"stops\""))
        assertEquals("2026-12-09T07:00:00Z", store.assetsExpireAt("nyc-test", 1))
        assertNull(store.document("nyc-test", 9))
        assertNull(store.assetsExpireAt("nyc-test", 9))
    }

    @Test
    fun `install reports progress`() = runBlocking {
        val steps = mutableListOf<String>()
        store.install(bundle(assets = all), fetcher()) { done, total -> steps += "$done/$total" }
        assertEquals(listOf("0/2", "1/2", "2/2"), steps)
    }

    @Test
    fun `a corrupt download is rejected and the install resumes`() = runBlocking {
        val fetcher = fetcher()
        fetcher.files["https://cdn.example/v1/lion-photo"] = "truncated".toByteArray()
        assertEquals(
            "lion-photo",
            failsWith(AssetCorruptException::class.java) {
                store.install(bundle(assets = all), fetcher)
            }.assetId
        )
        val partial = store.installed("nyc-test", 1)!!
        assertFalse(partial.ready)
        assertEquals(listOf("lion-photo"), partial.missingAssetIds)

        // Same size, different bytes: the checksum catches it.
        fetcher.files["https://cdn.example/v1/lion-photo"] = "pretend this is a jpeX".toByteArray()
        failsWith(AssetCorruptException::class.java) { store.install(bundle(assets = all), fetcher) }

        fetcher.files["https://cdn.example/v1/lion-photo"] = image
        assertTrue(store.install(bundle(assets = all), fetcher).ready)
        // The audio was fetched once: the retries only fetched what was missing.
        assertEquals(1, fetcher.fetched.count { it.endsWith("intro-audio") })
    }

    @Test
    fun `a failed download leaves the bundle not ready`() = runBlocking {
        failsWith(IOException::class.java) { store.install(bundle(assets = all), ScriptedFetcher(emptyMap())) }
        assertEquals(listOf("intro-audio", "lion-photo"), store.installed("nyc-test", 1)!!.missingAssetIds)
    }

    @Test
    fun `an asset shared by two versions is stored once`() = runBlocking {
        store.install(bundle(version = 1, assets = all), fetcher(1))
        val second = fetcher(2)
        val newPhoto = "a better photo".toByteArray()
        second.files["https://cdn.example/v2/lion-photo"] = newPhoto
        val v2 = listOf(Asset("intro-audio", audio, true), Asset("lion-photo", newPhoto, true))
        assertTrue(store.install(bundle(version = 2, assets = v2), second).ready)
        // The audio is already on disk under its checksum, so only the new photo is downloaded.
        assertEquals(listOf("https://cdn.example/v2/lion-photo"), second.fetched)

        val oldPhoto = store.assetFile("nyc-test", 1, "lion-photo")!!
        store.remove("nyc-test", 1)
        assertNull(store.installed("nyc-test", 1))
        assertFalse(oldPhoto.exists())
        // The shared audio and the new photo are still there for version 2.
        assertTrue(store.installed("nyc-test", 2)!!.ready)
    }

    @Test
    fun `an optional asset can be stored later`() = runBlocking {
        store.install(bundle(assets = all), fetcher())
        failsWith(AssetCorruptException::class.java) { store.store("nyc-test", 1, "bonus-video", "wrong".toByteArray()) }
        failsWith(AssetCorruptException::class.java) { store.store("nyc-test", 1, "nope", extra) }
        store.store("nyc-test", 1, "bonus-video", extra)
        assertArrayEquals(extra, store.assetFile("nyc-test", 1, "bonus-video")!!.readBytes())
    }

    @Test
    fun `something that is not a bundle is refused`() {
        for (bad in listOf(
            """{"map_id":"x"}""",
            "[]",
            "{",
            """{"map_id":"x","version":"one"}""",
            bundle(assets = all).replace("true", "\"yes\"")
        )) {
            assertNotNull(failsWith(BundleMalformedException::class.java) { store.install(bad, fetcher()) }.message)
        }
    }

    @Test
    fun `sha256 is lowercase hex`() {
        assertEquals("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", sha256Hex("abc".toByteArray()))
    }
}
