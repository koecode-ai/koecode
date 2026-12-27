// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.connection.tls.toHex
import java.io.ByteArrayOutputStream
import java.io.File
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.security.MessageDigest
import java.util.Collections
import kotlin.random.Random
import kotlinx.coroutines.CoroutineExceptionHandler
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.OkHttpClient
import org.apache.commons.compress.archivers.tar.TarArchiveEntry
import org.apache.commons.compress.archivers.tar.TarArchiveOutputStream
import org.apache.commons.compress.compressors.bzip2.BZip2CompressorOutputStream
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

/**
 * The model download against a local HTTP server, with a small archive shaped like sherpa-onnx's
 * (a folder with the model's files and others that are not kept): a good one, a corrupt one, a cut one,
 * a cancelled one; never a half-written file taken for a model.
 */
class ParakeetModelStoreTest {
    @get:Rule val temp = TemporaryFolder()

    private val model = Random(7).nextBytes(300_000)
    private val tokens = "▁a 0\n▁b 1\n".toByteArray()
    private val good = archiveOf(
        "$DIR/" to null,
        "$DIR/model.onnx" to model,
        "$DIR/tokens.txt" to tokens,
        "$DIR/README.md" to "not kept".toByteArray(),
        // Same name as a model file, deeper: not the model's.
        "$DIR/test_wavs/model.onnx" to "decoy".toByteArray(),
    )

    private lateinit var server: ServerSocket
    private lateinit var root: File
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    /** What the server serves: the bytes, whether it honours `Range`, where it cuts, how slowly. */
    @Volatile private var served = good

    @Volatile private var honourRange = true

    @Volatile private var cutAt: Int? = null

    @Volatile private var pauseThenCut = false

    @Volatile private var chunkDelayMs = 0L

    /** The device's network is metered (mobile data). */
    @Volatile private var metered = false
    private val ranges: MutableList<String?> = Collections.synchronizedList(mutableListOf())

    @Before
    fun setUp() {
        root = File(temp.root, "models")
        server = ServerSocket(0, 0, InetAddress.getLoopbackAddress())
        Thread {
            while (!server.isClosed) {
                val socket = try {
                    server.accept()
                } catch (_: Exception) {
                    break
                }
                serve(socket)
            }
        }.apply { isDaemon = true }.start()
    }

    @After
    fun tearDown() {
        scope.cancel()
        server.close()
    }

    @Test
    fun parakeetIsDownloadedFromOurCopyAtItsSha256Only() {
        // One origin, whose path names the bytes: a file the upstream release replaces never reaches the app.
        val archive = ModelArchive.PARAKEET_V3_INT8
        assertEquals(
            "${ModelArchive.MODELS_BASE_URL}${archive.sha256}/${archive.dirName}.tar.bz2",
            archive.url,
        )
        assertTrue(archive.sha256.matches(Regex("[0-9a-f]{64}")))
        assertTrue(archive.files.all { it.sha256.matches(Regex("[0-9a-f]{64}")) && it.sizeBytes > 0 })
    }

    @Test
    fun aGoodArchiveInstallsTheCheckedFilesOnly(): Unit = runBlocking {
        val store = store()
        assertEquals(ModelState.Absent(0), store.state.value)
        assertNull(store.installedDir())

        val result = store.download()

        val dir = File(root, DIR)
        assertEquals(ModelState.Installed(dir), result)
        assertEquals(result, store.state.value)
        assertEquals(dir, store.installedDir())
        assertArrayEquals(model, File(dir, "model.onnx").readBytes())
        assertArrayEquals(tokens, File(dir, "tokens.txt").readBytes())
        assertEquals(setOf("model.onnx", "tokens.txt"), dir.list()!!.toSet())
        // Nothing left behind: no partial archive, no staging folder.
        assertEquals(setOf(DIR), root.list()!!.toSet())
        // Installed: a second download asks nothing.
        ranges.clear()
        assertEquals(result, store.download())
        assertTrue(ranges.isEmpty())
    }

    @Test
    fun aCorruptArchiveIsDeletedAndNothingIsInstalled(): Unit = runBlocking {
        served = good.copyOf().also { it[it.size / 2] = (it[it.size / 2] + 1).toByte() }
        val store = store()

        val result = store.download()

        assertEquals(ModelError.Checksum, (result as ModelState.Failed).error)
        assertEquals(0, result.partialBytes)
        assertNull(store.installedDir())
        assertTrue(root.list()!!.isEmpty())

        // Retrying starts over (no range) and installs the good one.
        served = good
        ranges.clear()
        assertTrue(store.download() is ModelState.Installed)
        assertEquals(listOf<String?>(null), ranges)
    }

    @Test
    fun aFileThatIsNotThePinnedOneIsNotInstalled(): Unit = runBlocking {
        // The archive is the pinned one, but its model file is not what the pins say.
        val wrongPins = archive().let { it.copy(files = it.files.map { f -> if (f.name == "model.onnx") f.copy(sha256 = "0".repeat(64)) else f }) }
        val store = store(wrongPins)

        val result = store.download()

        assertEquals(ModelError.Checksum, (result as ModelState.Failed).error)
        assertNull(store.installedDir())
        assertFalse(File(root, DIR).exists())
        assertFalse(File(root, "$DIR.staging").exists())
    }

    @Test
    fun aReadTimeoutThenACutResumeAutomatically(): Unit = runBlocking {
        pauseThenCut = true
        val store = store()

        assertEquals(ModelState.Installed(File(root, DIR)), store.download())
        assertEquals(listOf(null, "bytes=$CHUNK-", "bytes=${3 * CHUNK}-"), ranges)
        assertArrayEquals(model, File(root, "$DIR/model.onnx").readBytes())
    }

    @Test
    fun aCutDownloadIsNotInstalledAndTheRetryResumes(): Unit = runBlocking {
        cutAt = good.size / 2
        val store = store()

        val cut = store.download()

        assertEquals(3, ranges.size)
        assertEquals(ModelError.Network, (cut as ModelState.Failed).error)
        assertTrue("kept ${cut.partialBytes}", cut.partialBytes in 1 until good.size)
        assertNull(store.installedDir())
        assertFalse(File(root, DIR).exists())
        assertEquals(cut, store.state.value)

        cutAt = null
        ranges.clear()
        val resumed = store.download()

        assertEquals(ModelState.Installed(File(root, DIR)), resumed)
        assertEquals(listOf<String?>("bytes=${cut.partialBytes}-"), ranges)
        assertArrayEquals(model, File(root, "$DIR/model.onnx").readBytes())
    }

    @Test
    fun aServerThatIgnoresTheRangeStartsOver(): Unit = runBlocking {
        cutAt = good.size / 3
        val store = store()
        assertTrue(store.download() is ModelState.Failed)

        cutAt = null
        honourRange = false
        assertEquals(ModelState.Installed(File(root, DIR)), store.download())
        assertArrayEquals(model, File(root, "$DIR/model.onnx").readBytes())
    }

    @Test
    fun cancellingKeepsThePartialArchiveToResume(): Unit = runBlocking {
        chunkDelayMs = 20
        val store = store()

        val job = store.start()
        withTimeout(10_000) { store.state.first { it is ModelState.Downloading && it.bytes > 0 } }
        store.cancel()
        job.join()

        val cancelled = store.state.value
        assertTrue("$cancelled", cancelled is ModelState.Absent && cancelled.partialBytes in 1 until good.size)
        assertNull(store.installedDir())
        assertFalse(File(root, DIR).exists())

        chunkDelayMs = 0
        ranges.clear()
        assertEquals(ModelState.Installed(File(root, DIR)), store.download())
        assertEquals(1, ranges.size)
        assertTrue("${ranges.single()}", ranges.single()!!.startsWith("bytes="))
    }

    @Test
    fun cancellingAStalledDownloadStopsAtOnce(): Unit = runBlocking {
        // After its first chunk the server goes quiet: the client blocks in read(), well under OkHttp's 10 s
        // read timeout. Cancelling must cancel the call, not wait for that timeout.
        chunkDelayMs = 60_000
        val store = store()

        val job = store.start()
        withTimeout(10_000) { store.state.first { it is ModelState.Downloading && it.bytes > 0 } }
        store.cancel()
        withTimeout(3_000) { job.join() }

        val cancelled = store.state.value
        assertTrue("$cancelled", cancelled is ModelState.Absent && cancelled.partialBytes in 1 until good.size)
        assertNull(store.installedDir())
    }

    @Test
    fun anErrorThatIsNotOfInputOutputIsAFailedDownloadNotACrash(): Unit = runBlocking {
        // OkHttp refuses the URL with an IllegalArgumentException: escaping download() it would, from
        // start(), reach a scope with no handler, which closes the app.
        val broken = archive().copy(url = "not a url")

        val result = store(broken).download()

        assertEquals(ModelError.Unexpected, (result as ModelState.Failed).error)
        assertNull(File(root, DIR).takeIf { it.exists() })

        val uncaught = Collections.synchronizedList(mutableListOf<Throwable>())
        val guarded = CoroutineScope(SupervisorJob() + Dispatchers.IO + CoroutineExceptionHandler { _, e -> uncaught += e })
        val store = store(broken, scope = guarded)
        store.start().join()
        assertEquals(emptyList<Throwable>(), uncaught.toList())
        assertEquals(ModelError.Unexpected, (store.state.value as ModelState.Failed).error)
        guarded.cancel()
    }

    @Test
    fun onMobileDataTheDownloadWaitsForTheUsersChoice(): Unit = runBlocking {
        metered = true
        val store = store()

        val refused = store.download()

        assertEquals(ModelError.MeteredNetwork, (refused as ModelState.Failed).error)
        assertEquals(0, refused.partialBytes)
        assertTrue("nothing asked of the server: $ranges", ranges.isEmpty())

        // «Descargar con datos móviles».
        assertEquals(ModelState.Installed(File(root, DIR)), store.download(allowMetered = true))
    }

    @Test
    fun aNetworkThatBecomesMeteredStopsTheDownloadAndKeepsWhatCame(): Unit = runBlocking {
        chunkDelayMs = 20
        val store = store()

        val job = store.start()
        withTimeout(10_000) { store.state.first { it is ModelState.Downloading && it.bytes > 0 } }
        metered = true
        withTimeout(10_000) { job.join() }

        val stopped = store.state.value
        assertEquals(ModelError.MeteredNetwork, (stopped as ModelState.Failed).error)
        assertTrue("kept ${stopped.partialBytes}", stopped.partialBytes in 1 until good.size)
        assertNull(store.installedDir())

        // Back on Wi-Fi: it resumes where it stopped.
        metered = false
        chunkDelayMs = 0
        ranges.clear()
        assertEquals(ModelState.Installed(File(root, DIR)), store.download())
        assertEquals(1, ranges.size)
        assertTrue("${ranges.single()}", ranges.single()!!.startsWith("bytes="))
    }

    @Test
    fun aHalfWrittenModelFolderIsNotAModel() {
        val dir = File(root, DIR).apply { mkdirs() }
        File(dir, "model.onnx").writeBytes(model.copyOf(model.size - 1))
        File(dir, "tokens.txt").writeBytes(tokens)

        val store = store()

        assertNull(store.installedDir())
        assertEquals(ModelState.Absent(0), store.state.value)
    }

    @Test
    fun aPreviousVersionOfTheModelIsUpdatedByTheDownload(): Unit = runBlocking {
        // The folder of an older version: the same files, the model (the encoder) of another size.
        val dir = File(root, DIR).apply { mkdirs() }
        File(dir, "model.onnx").writeBytes(model + "previous version".toByteArray())
        File(dir, "tokens.txt").writeBytes(tokens)
        val store = store()
        // Not installed, and not a failure: the download is offered as for a model that is not there.
        assertNull(store.installedDir())
        assertEquals(ModelState.Absent(0), store.state.value)

        val result = store.download()

        // The new version replaces the old one whole.
        assertEquals(ModelState.Installed(dir), result)
        assertArrayEquals(model, File(dir, "model.onnx").readBytes())
        assertArrayEquals(tokens, File(dir, "tokens.txt").readBytes())
        assertEquals(setOf(DIR), root.list()!!.toSet())
    }

    @Test
    fun deleteRemovesTheModelAndAnyPartialDownload(): Unit = runBlocking {
        val store = store()
        assertTrue(store.download() is ModelState.Installed)
        File(root, "$DIR.tar.bz2.part").writeBytes(byteArrayOf(1, 2, 3))

        store.delete()

        assertEquals(ModelState.Absent(0), store.state.value)
        assertNull(store.installedDir())
        assertTrue(root.list()!!.isEmpty())
    }

    @Test
    fun theDebugCopyIsUsedWithoutDownloading(): Unit = runBlocking {
        val local = File(temp.root, "pushed").apply { mkdirs() }
        File(local, "model.onnx").writeBytes(model)
        File(local, "tokens.txt").writeBytes(tokens)
        val store = store(localOverride = local)

        assertEquals(ModelState.Installed(local, isLocalOverride = true), store.state.value)
        assertEquals(local, store.installedDir())
        assertEquals(ModelState.Installed(local, isLocalOverride = true), store.download())
        assertTrue(ranges.isEmpty())
    }

    private fun store(archive: ModelArchive = archive(), localOverride: File? = null, scope: CoroutineScope = this.scope) = ParakeetModelStore(
        root = root,
        http = OkHttpClient.Builder().apply {
            if (pauseThenCut) readTimeout(500, java.util.concurrent.TimeUnit.MILLISECONDS)
        }.build(),
        archive = archive,
        localOverride = localOverride,
        scope = scope,
        isMetered = { metered },
        progressStepBytes = 1,
    )

    private fun archive() = ModelArchive(
        url = "http://127.0.0.1:${server.localPort}/model.tar.bz2",
        sha256 = sha256(good),
        sizeBytes = good.size.toLong(),
        dirName = DIR,
        files = listOf(
            ModelFile("model.onnx", model.size.toLong(), sha256(model)),
            ModelFile("tokens.txt", tokens.size.toLong(), sha256(tokens)),
        ),
    )

    /**
     * One request on [socket], answered and closed (`Connection: close`): with `Range` when [honourRange],
     * cut by closing the socket after [cutAt] bytes, [chunkDelayMs] between chunks.
     */
    private fun serve(socket: Socket) = socket.use {
        val reader = socket.getInputStream().bufferedReader(Charsets.ISO_8859_1)
        val headers = generateSequence { reader.readLine()?.takeIf { it.isNotEmpty() } }.drop(1).toList()
        val range = headers.firstOrNull { it.startsWith("Range:", ignoreCase = true) }?.substringAfter(':')?.trim()
        ranges += range
        val body = served
        val from = range?.takeIf { honourRange }?.removePrefix("bytes=")?.removeSuffix("-")?.toIntOrNull() ?: 0
        val status = if (from > 0) "206 Partial Content" else "200 OK"
        val head = buildString {
            append("HTTP/1.1 $status\r\n")
            append("Content-Length: ${body.size - from}\r\n")
            if (from > 0) append("Content-Range: bytes $from-${body.size - 1}/${body.size}\r\n")
            append("Connection: close\r\n\r\n")
        }
        try {
            val out = socket.getOutputStream()
            out.write(head.toByteArray(Charsets.ISO_8859_1))
            var at = from
            val end = if (pauseThenCut && ranges.size == 2) 3 * CHUNK else cutAt ?: body.size
            while (at < end) {
                val n = minOf(CHUNK, end - at)
                out.write(body, at, n)
                out.flush()
                at += n
                if (pauseThenCut && ranges.size == 1) {
                    // Stay silent until the client's read timeout closes this connection.
                    reader.read()
                    return@use
                }
                if (chunkDelayMs > 0) Thread.sleep(chunkDelayMs)
            }
        } catch (_: Exception) {
            // The client went away (cancelled).
        }
    }

    private companion object {
        const val DIR = "test-model"
        const val CHUNK = 16 * 1024

        fun sha256(bytes: ByteArray): String = MessageDigest.getInstance("SHA-256").digest(bytes).toHex()

        /** A `.tar.bz2` of [entries] (a null content is a folder). */
        fun archiveOf(vararg entries: Pair<String, ByteArray?>): ByteArray {
            val bytes = ByteArrayOutputStream()
            TarArchiveOutputStream(BZip2CompressorOutputStream(bytes)).use { tar ->
                for ((name, content) in entries) {
                    val entry = TarArchiveEntry(name)
                    if (content != null) entry.size = content.size.toLong()
                    tar.putArchiveEntry(entry)
                    content?.let(tar::write)
                    tar.closeArchiveEntry()
                }
            }
            return bytes.toByteArray()
        }
    }
}
