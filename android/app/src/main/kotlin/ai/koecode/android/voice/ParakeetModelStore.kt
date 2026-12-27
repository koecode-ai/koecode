// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.connection.log
import ai.koecode.connection.tls.toHex
import java.io.BufferedInputStream
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.security.MessageDigest
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import org.apache.commons.compress.archivers.tar.TarArchiveInputStream
import org.apache.commons.compress.compressors.bzip2.BZip2CompressorInputStream

/** One file the recognizer reads, as it comes out of the archive. */
data class ModelFile(val name: String, val sizeBytes: Long, val sha256: String)

/**
 * A model archive: where it is, its pinned SHA-256 and size, the folder it unpacks to and the files kept from it.
 * It is downloaded from our copy, [MODELS_BASE_URL]`<SHA-256>/<file name>`, a path that always names the same bytes,
 * and from nowhere else (`scripts/voice/fetch_models.sh` uses the same one).
 */
data class ModelArchive(
    val url: String,
    val sha256: String,
    val sizeBytes: Long,
    val dirName: String,
    val files: List<ModelFile>,
) {
    /** The space the kept files take once installed. */
    val installedBytes: Long get() = files.sumOf { it.sizeBytes }

    companion object {
        /** Where the models are downloaded from: [url] is this, the archive's SHA-256, `/` and its name. */
        const val MODELS_BASE_URL = "https://get.koecode.ai/models/"

        /**
         * NVIDIA Parakeet TDT 0.6B v3, int8 (CC-BY-4.0); the same pins as the desktop's catalog
         * (`desktop/crates/koe-voice/src/catalog.rs`). The archive is ours: the files of sherpa-onnx's export at
         * Hugging Face revision `47ae16ff` (the encoder of sherpa-onnx's pull request 4510), unchanged.
         * A folder of the previous version is not installed: the download
         * replaces it.
         */
        val PARAKEET_V3_INT8 = ModelArchive(
            url = "https://get.koecode.ai/models/b9f99ccd44dc60e0b9b07ba4e374a36ef414b8cc78aa68aeb060529d4e6b3e10/sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8.tar.bz2",
            sha256 = "b9f99ccd44dc60e0b9b07ba4e374a36ef414b8cc78aa68aeb060529d4e6b3e10",
            sizeBytes = 487_643_222,
            dirName = "sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8",
            files = listOf(
                ModelFile("encoder.int8.onnx", 653_312_901, "269c3819b33395c9a85b68afa6378d76cb52ccb2f38cb9e657285c23e0a1ebe8"),
                ModelFile("decoder.int8.onnx", 11_845_274, "0222a86147299d4dee90edf95b6d13827edb42ad8b7c9cf0b2582f030937c0b5"),
                ModelFile("joiner.int8.onnx", 6_355_277, "cbd02f3696e9944970111fb439d9c3fd365a80374565f13f2b9c7007d253fc98"),
                ModelFile("tokens.txt", 93_939, "d58544679ea4bc6ac563d1f545eb7d474bd6cfa467f0a6e2c1dc1c7d37e3c35d"),
            ),
        )
    }
}

/** Where a model is, as the settings show it. */
sealed interface ModelState {
    /** Not installed. [partialBytes] of the archive are already here: [ParakeetModelStore.download] resumes. */
    data class Absent(val partialBytes: Long = 0) : ModelState

    data class Downloading(val bytes: Long, val totalBytes: Long) : ModelState {
        val fraction: Float get() = if (totalBytes > 0) (bytes.toFloat() / totalBytes).coerceIn(0f, 1f) else 0f
    }

    /** Checking the archive's SHA-256 and unpacking it. */
    data object Installing : ModelState

    /** Ready in [dir]; [isLocalOverride] when it is the debug copy pushed with adb instead of a download. */
    data class Installed(val dir: File, val isLocalOverride: Boolean = false) : ModelState

    /** The last download failed; [partialBytes] of the archive are kept when it can resume. */
    data class Failed(val error: ModelError, val detail: String, val partialBytes: Long = 0) : ModelState
}

enum class ModelError {
    /** The connection failed or was cut, or the server answered with an error: retrying resumes. */
    Network,

    /** The archive or a file in it is not the pinned one: it was deleted, retrying starts over. */
    Checksum,

    /** No room, or the files could not be written. */
    Storage,

    /**
     * The network is metered (mobile data) and the user did not choose to use it: the download did not start,
     * or stopped when the network became metered. What was downloaded stays: on Wi-Fi, or with
     * `allowMetered`, retrying resumes.
     */
    MeteredNetwork,

    /** Something else went wrong (an error of a library, a bug): the partial archive stays and retrying resumes. */
    Unexpected,
}

/**
 * Parakeet's model on disk: downloaded on demand from [archive]'s URL into
 * [root] (the app's `noBackupFilesDir`, out of the backups), never half-installed:
 *
 * 1. the archive is downloaded to `<dirName>.tar.bz2.part`, resuming with `Range` what is already there, with
 *    the progress in [state];
 * 2. its SHA-256 is checked (a mismatch deletes it);
 * 3. the model's files are unpacked into `<dirName>.staging`, each checked against its size and SHA-256;
 * 4. the staging folder is renamed to `<dirName>` (atomic), and the archive deleted.
 *
 * Only a `<dirName>` folder with every file at its size counts as installed, so a cut, a cancellation or a
 * crash at any step leaves nothing taken for a model. [cancel] keeps the partial archive to resume later;
 * [delete] removes everything.
 *
 * The archive is ~487 MB: on a metered network ([isMetered], mobile data) it is only downloaded when the user
 * chose so (`allowMetered`); otherwise it does not start, or stops when the network becomes metered, as a
 * [ModelError.MeteredNetwork] that keeps what was downloaded.
 *
 * [localOverride] (debug builds) is a folder with the files pushed with adb (the cache of `scripts/voice/fetch_models.sh`):
 * when complete, it is used instead of downloading 487 MB in every test.
 */
class ParakeetModelStore(
    private val root: File,
    private val http: OkHttpClient,
    val archive: ModelArchive = ModelArchive.PARAKEET_V3_INT8,
    private val localOverride: File? = null,
    private val scope: CoroutineScope,
    private val logger: VoiceLogger = VoiceLogger.NONE,
    /** Whether the network in use is metered now (mobile data). Asked before the download and as it goes. */
    private val isMetered: () -> Boolean = { false },
    private val io: CoroutineDispatcher = Dispatchers.IO,
    /** How many downloaded bytes between two progress updates. */
    private val progressStepBytes: Long = 1L shl 20,
) {
    private val target = File(root, archive.dirName)
    private val staging = File(root, "${archive.dirName}.staging")
    private val part = File(root, "${archive.dirName}.tar.bz2.part")

    private val mutex = Mutex()
    private val _state = MutableStateFlow(stateOnDisk())

    /** Where the model is; updated as it downloads. */
    val state: StateFlow<ModelState> = _state.asStateFlow()

    @Volatile private var job: Job? = null

    /** The folder with the model's files when it is complete (the debug copy first), or null. Cheap: sizes only. */
    fun installedDir(): File? = localOverride?.takeIf(::isComplete) ?: target.takeIf(::isComplete)

    /**
     * Starts [download] in the background unless it is already running; [cancel] stops it. [allowMetered]: the
     * user chose to download over mobile data.
     */
    fun start(allowMetered: Boolean = false): Job = synchronized(this) {
        job?.takeIf { it.isActive } ?: scope.launch { download(allowMetered) }.also { job = it }
    }

    /** Stops a download started with [start]; the partial archive stays, so the next one resumes. */
    fun cancel() {
        job?.cancel()
    }

    /**
     * Downloads, checks and installs the model unless it is installed; returns the final state (also in
     * [state]). A failure, whatever it is, is a [ModelState.Failed], not an exception (the download runs in a
     * scope with no handler, where an exception would close the app); cancelling the caller stops it and
     * keeps the partial archive. Over a metered network only with [allowMetered].
     */
    suspend fun download(allowMetered: Boolean = false): ModelState = mutex.withLock {
        installedDir()?.let { return@withLock ModelState.Installed(it, it == localOverride).also { _state.value = it } }
        val result = withContext(io) {
            try {
                fetchArchive(allowMetered)
                _state.value = ModelState.Installing
                verifyArchive()
                unpack()
                install()
            } catch (e: CancellationException) {
                _state.value = ModelState.Absent(part.length())
                logger.log("parakeet_model", "outcome" to "cancelled", "partial_bytes" to part.length())
                throw e
            } catch (e: StoreFailure) {
                ModelState.Failed(e.error, e.message.orEmpty(), part.length())
            } catch (e: IOException) {
                ModelState.Failed(ModelError.Storage, e.toString(), part.length())
            } catch (e: Exception) {
                ModelState.Failed(ModelError.Unexpected, e.toString(), part.length())
            } finally {
                staging.deleteRecursively()
            }
        }
        _state.value = result
        logger.log("parakeet_model", "outcome" to result)
        result
    }

    /** Removes the installed model and any partial download (never the debug copy, which is not ours). */
    suspend fun delete() {
        job?.let {
            it.cancel()
            it.join()
        }
        mutex.withLock {
            withContext(io) {
                target.deleteRecursively()
                staging.deleteRecursively()
                part.delete()
            }
            _state.value = stateOnDisk()
        }
    }

    private fun stateOnDisk(): ModelState = installedDir()?.let { ModelState.Installed(it, it == localOverride) }
        ?: ModelState.Absent(part.length())

    private fun isComplete(dir: File): Boolean = archive.files.all { File(dir, it.name).length() == it.sizeBytes }

    /**
     * Downloads what is missing of the archive into [part], resuming it when the server allows. Without
     * [allowMetered], a metered network stops it: before the request, and at each progress step.
     */
    private suspend fun fetchArchive(allowMetered: Boolean) {
        if (!root.isDirectory && !root.mkdirs()) throw StoreFailure(ModelError.Storage, "cannot create $root")
        // Reopen the partial file after each interrupted transfer. Each attempt checks space and
        // metering again, even if Wi-Fi disappeared during the backoff.
        var retries = 0
        while (true) {
            currentCoroutineContext().ensureActive()
            try {
                return fetchOnce(allowMetered)
            } catch (e: InterruptedTransfer) {
                currentCoroutineContext().ensureActive()
                if (retries == 2) throw StoreFailure(ModelError.Network, e.message.orEmpty())
                delay(1_000L shl retries++)
            }
        }
    }

    private class InterruptedTransfer(message: String) : Exception(message)

    private suspend fun fetchOnce(allowMetered: Boolean) {
        var have = part.length()
        if (have > archive.sizeBytes) {
            part.delete()
            have = 0
        }
        val needed = (archive.sizeBytes - have) + archive.installedBytes
        if (root.usableSpace < needed) {
            throw StoreFailure(ModelError.Storage, "needs ${needed / MB} MB, ${root.usableSpace / MB} MB free")
        }
        if (have == archive.sizeBytes) return
        if (!allowMetered && isMetered()) throw StoreFailure(ModelError.MeteredNetwork, "metered network, $have bytes here")
        _state.value = ModelState.Downloading(have, archive.sizeBytes)

        val request = Request.Builder().url(archive.url).apply { if (have > 0) header("Range", "bytes=$have-") }.build()
        val call = http.newCall(request)
        // A blocked execute() or read() does not see the cancellation: cancelling the call unblocks it. The
        // watcher is a child of this download, so cancelling the download cancels it at once, and it runs on
        // another thread of [io] (a job's completion handler would only run once the blocked read returned).
        val cancelCall = CoroutineScope(currentCoroutineContext()).launch(io, start = CoroutineStart.UNDISPATCHED) {
            try {
                awaitCancellation()
            } finally {
                call.cancel()
            }
        }
        try {
            val response = try {
                call.execute()
            } catch (e: IOException) {
                currentCoroutineContext().ensureActive()
                if (e is javax.net.ssl.SSLException || e is java.net.ProtocolException) {
                    throw StoreFailure(ModelError.Network, e.toString())
                }
                throw InterruptedTransfer(e.toString())
            }
            response.use {
                val append = when {
                    response.code == HTTP_PARTIAL && have > 0 &&
                        response.header("Content-Range")?.startsWith("bytes $have-") == true -> true
                    response.isSuccessful -> false // The whole file (the server ignored the range): from the start.
                    else -> {
                        // A range past the end, or a resource that changed: start over next time.
                        if (response.code == HTTP_RANGE_NOT_SATISFIABLE) part.delete()
                        throw StoreFailure(ModelError.Network, "HTTP ${response.code}")
                    }
                }
                if (!append) have = 0
                val body = response.body.byteStream()
                FileOutputStream(part, append).use { out ->
                    val buffer = ByteArray(BUFFER)
                    var reported = have
                    while (true) {
                        currentCoroutineContext().ensureActive()
                        val read = try {
                            body.read(buffer)
                        } catch (e: IOException) {
                            currentCoroutineContext().ensureActive()
                            throw InterruptedTransfer(e.toString())
                        }
                        if (read < 0) break
                        out.write(buffer, 0, read)
                        have += read
                        if (have > archive.sizeBytes) {
                            part.delete()
                            throw StoreFailure(ModelError.Checksum, "the archive is larger than ${archive.sizeBytes} bytes")
                        }
                        if (have - reported >= progressStepBytes) {
                            reported = have
                            _state.value = ModelState.Downloading(have, archive.sizeBytes)
                            if (!allowMetered && isMetered()) {
                                throw StoreFailure(ModelError.MeteredNetwork, "the network became metered at $have bytes")
                            }
                        }
                    }
                }
                _state.value = ModelState.Downloading(have, archive.sizeBytes)
            }
        } finally {
            cancelCall.cancel()
        }
        if (have < archive.sizeBytes) {
            throw InterruptedTransfer("cut at $have of ${archive.sizeBytes} bytes")
        }
    }

    private suspend fun verifyArchive() {
        val actual = FileInputStream(part).use { input -> input.sha256() }.hex
        if (actual != archive.sha256) {
            part.delete()
            throw StoreFailure(ModelError.Checksum, "archive SHA-256 $actual, expected ${archive.sha256}")
        }
    }

    /** Unpacks the archive's model files into [staging], each checked against its size and SHA-256. */
    private suspend fun unpack() {
        staging.deleteRecursively()
        if (!staging.mkdirs()) throw StoreFailure(ModelError.Storage, "cannot create $staging")
        val wanted = archive.files.associateBy { "${archive.dirName}/${it.name}" }
        val found = mutableSetOf<String>()
        TarArchiveInputStream(BZip2CompressorInputStream(BufferedInputStream(FileInputStream(part), BUFFER))).use { tar ->
            while (true) {
                val entry = tar.nextEntry ?: break
                val file = wanted[entry.name.removePrefix("./")]?.takeIf { entry.isFile } ?: continue
                val (size, actual) = FileOutputStream(File(staging, file.name)).use { out ->
                    tar.sha256(copyTo = out).also { out.fd.sync() }
                }
                if (size != file.sizeBytes || actual != file.sha256) {
                    part.delete()
                    throw StoreFailure(ModelError.Checksum, "${file.name}: $size bytes, SHA-256 $actual")
                }
                found += file.name
            }
        }
        val missing = archive.files.map { it.name } - found
        if (missing.isNotEmpty()) {
            part.delete()
            throw StoreFailure(ModelError.Checksum, "the archive lacks $missing")
        }
    }

    /** Moves the checked files into place in one rename, then drops the archive. */
    private fun install(): ModelState {
        target.deleteRecursively()
        if (!staging.renameTo(target)) throw StoreFailure(ModelError.Storage, "cannot rename $staging")
        part.delete()
        return ModelState.Installed(target)
    }

    private class StoreFailure(val error: ModelError, message: String) : Exception(message)

    private data class Hashed(val size: Long, val hex: String)

    /** Reads this stream to its end (copying it to [copyTo]): its size and SHA-256. Stops when cancelled. */
    private suspend fun InputStream.sha256(copyTo: OutputStream? = null): Hashed {
        val digest = MessageDigest.getInstance("SHA-256")
        val buffer = ByteArray(BUFFER)
        var size = 0L
        while (true) {
            currentCoroutineContext().ensureActive()
            val read = read(buffer)
            if (read < 0) break
            copyTo?.write(buffer, 0, read)
            digest.update(buffer, 0, read)
            size += read
        }
        return Hashed(size, digest.digest().toHex())
    }

    private companion object {
        const val BUFFER = 1 shl 16
        const val MB = 1_000_000L
        const val HTTP_PARTIAL = 206
        const val HTTP_RANGE_NOT_SATISFIABLE = 416
    }
}
