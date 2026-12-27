// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.connection.CallException
import ai.koecode.koewire.FileRangeKind
import ai.koecode.koewire.FilesReadRangeResult
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.state.ActionResult
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withContext
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.util.UUID
import kotlin.coroutines.cancellation.CancellationException

/** Why a download stopped: each has its own message, and the viewer offers to try again. */
enum class DownloadError {
    /** The file changed on the engine meanwhile (its size or its date): nothing of two versions is shown. */
    Changed,

    /** The connection with the engine dropped (or it was not connected). */
    Disconnected,

    /** The device has no room for the copy. */
    NoSpace,

    /** The engine cannot give it: not a regular file any more, gone, or a path it refuses. */
    Unreadable,

    /** Any other failure (the engine's error, a failed write). */
    Failed,
}

/** A file of the engine as `files.read_range` tells one from another: its size and its date. */
data class FileVersion(val size: Long, val modifiedAt: Long?)

/** How a download ended: the whole copy, or why not (no copy is left then). */
sealed interface DownloadResult {
    /** [version]: the file's when it was read; null when its bytes were already here. */
    data class Done(val file: File, val size: Long, val version: FileVersion? = null) : DownloadResult

    data class Failed(val error: DownloadError) : DownloadResult
}

/**
 * A file of the project downloaded to a copy on the device, a range at a time (`files.read_range`, [fetch]):
 * written as each range arrives, so the app never holds the whole file. Up to [parallel] ranges are asked at
 * once, and written in order.
 *
 * The bytes go to a partial file beside the copy ([partialOf]), renamed to the copy's name only when it is whole:
 * a copy under its own name is always the whole file, never one still being written.
 *
 * The first range gives the file's size and date; any later range with another one means the file changed on
 * the engine, and the download stops. A failure or a cancellation deletes what was written. No wait has a
 * timer of its own: a dropped connection fails the call in flight.
 */
class FileDownload(
    private val fetch: suspend (offset: Long, length: Long) -> ActionResult<FilesReadRangeResult>,
    private val io: CoroutineDispatcher = Dispatchers.IO,
    private val parallel: Int = PARALLEL,
) {
    /**
     * The file into [target] (created or replaced, whole, at once), with [progress] (bytes written, total) after
     * each range; on a failure or a cancellation neither [target] nor its partial file is left.
     */
    suspend fun into(target: File, progress: (received: Long, total: Long) -> Unit = { _, _ -> }): DownloadResult {
        val partial = partialOf(target)
        return try {
            val version = withContext(io) {
                write(partial, progress).also { complete(partial, target) }
            }
            DownloadResult.Done(target, target.length(), version)
        } catch (e: Stopped) {
            discard(partial, target)
            DownloadResult.Failed(e.error)
        } catch (e: IOException) {
            discard(partial, target)
            DownloadResult.Failed(if (e.isNoSpace() || target.parentFile.hasNoRoomFor(1)) DownloadError.NoSpace else DownloadError.Failed)
        } catch (e: CancellationException) {
            discard(partial, target)
            throw e
        }
    }

    private suspend fun write(target: File, progress: (Long, Long) -> Unit): FileVersion = FileOutputStream(target).use { out ->
        val first = chunk(0, CHUNK, version = null)
        val version = FileVersion(first.size ?: 0, first.modifiedAt)
        val size = version.size
        val data = first.data ?: ByteArray(0)
        if (target.parentFile.hasNoRoomFor(size - data.size)) throw Stopped(DownloadError.NoSpace)
        out.write(data)
        var received = data.size.toLong()
        progress(received, size)
        if (first.eof == true || received >= size) return@use version
        coroutineScope {
            val pending = ArrayDeque<Deferred<ByteArray>>()
            var next = received
            fun ask() {
                while (pending.size < parallel && next < size) {
                    val start = next
                    val length = minOf(CHUNK, size - start)
                    pending += async { range(start, length, version) }
                    next += length
                }
            }
            ask()
            while (pending.isNotEmpty()) {
                val bytes = pending.removeFirst().await()
                out.write(bytes)
                received += bytes.size
                progress(received, size)
                ask()
            }
        }
        version
    }

    /** [length] bytes from [offset], in as many calls as the engine needs. */
    private suspend fun range(offset: Long, length: Long, version: FileVersion): ByteArray {
        val first = chunk(offset, length, version)
        val data = first.data ?: ByteArray(0)
        if (data.size.toLong() == length) return data
        val bytes = ByteArrayOutputStream(length.toInt()).apply { write(data) }
        var eof = first.eof == true
        while (bytes.size() < length) {
            // The file ends before the size it said: it changed.
            if (eof) throw Stopped(DownloadError.Changed)
            val more = chunk(offset + bytes.size(), length - bytes.size(), version)
            bytes.write(more.data ?: ByteArray(0))
            eof = more.eof == true
        }
        return bytes.toByteArray()
    }

    /** One call, read as a range of a regular file of [version] (null: the first, which sets it). */
    private suspend fun chunk(offset: Long, length: Long, version: FileVersion?): FilesReadRangeResult {
        val result = when (val answer = fetch(offset, length)) {
            is ActionResult.Done -> answer.value
            ActionResult.NotConnected -> throw Stopped(DownloadError.Disconnected)
            ActionResult.Unavailable -> throw Stopped(DownloadError.Failed)
            is ActionResult.Failed -> throw Stopped(errorOf(answer.error))
        }
        if (result.kind != FileRangeKind.File) throw Stopped(DownloadError.Unreadable)
        if (version != null && FileVersion(result.size ?: 0, result.modifiedAt) != version) throw Stopped(DownloadError.Changed)
        return result
    }

    private class Stopped(val error: DownloadError) : Exception(error.name)

    companion object {
        /** The most the engine gives per call (`files.read_range`'s `length`). */
        const val CHUNK = 524_288L

        /** Ranges asked at once: the engine takes up to 16 calls at a time per connection. */
        const val PARALLEL = 4

        /**
         * [data], already on the device, written into [target] as a download would be (an empty file, an image
         * `files.read` gave whole): the same result, and [target] deleted when it fails. Blocking: call it on io.
         */
        fun write(target: File, data: ByteArray): DownloadResult {
            val partial = partialOf(target)
            return try {
                partial.writeBytes(data)
                complete(partial, target)
                DownloadResult.Done(target, data.size.toLong())
            } catch (e: IOException) {
                discard(partial, target)
                DownloadResult.Failed(if (e.isNoSpace() || target.parentFile.hasNoRoomFor(data.size.toLong())) DownloadError.NoSpace else DownloadError.Failed)
            }
        }

        /**
         * Where the bytes of the copy [target] are written until it is whole: beside it, in the same folder, so
         * [complete] is one rename, and with a new name of its own (`.<uuid>.part`) that no copy has.
         */
        private fun partialOf(target: File): File = File(target.parentFile, ".${UUID.randomUUID()}$PARTIAL")

        /** The whole [partial] becomes [target] in one step (a rename in its folder, which replaces [target]). */
        private fun complete(partial: File, target: File) {
            if (!partial.renameTo(target)) throw IOException("cannot rename $partial to ${target.name}")
        }

        private fun discard(partial: File, target: File) {
            partial.delete()
            target.delete()
        }

        /** The suffix of a copy still being written ([partialOf]). */
        const val PARTIAL = ".part"

        /** What a failed call means for the download. */
        fun errorOf(error: CallException): DownloadError = when (error) {
            is CallException.Disconnected -> DownloadError.Disconnected
            is CallException.Remote -> when (error.code) {
                RpcErrorCode.InvalidParams, RpcErrorCode.NotFound -> DownloadError.Unreadable
                else -> DownloadError.Failed
            }
            else -> DownloadError.Failed
        }
    }
}

private fun IOException.isNoSpace(): Boolean = generateSequence<Throwable>(this) { it.cause }.any { it.message?.contains("ENOSPC") == true }

/** Whether the folder of a copy has less room than [bytes] more. */
private fun File?.hasNoRoomFor(bytes: Long): Boolean = this != null && bytes > 0 && usableSpace in 1 until bytes
