// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.connection.CallException
import ai.koecode.koewire.FileRangeKind
import ai.koecode.koewire.FilesReadRangeResult
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.state.ActionResult
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import kotlin.random.Random

/** The choice of each file's preview, the download a range at a time, and the copies it leaves (none on a failure). */
@OptIn(ExperimentalCoroutinesApi::class)
class FileDownloadTest {
    @get:Rule
    val temp = TemporaryFolder()

    /** An engine's file: [bytes], at [modifiedAt], giving at most [most] bytes a call; every call is recorded. */
    private class Engine(var bytes: ByteArray, var modifiedAt: Long = 1_000, val most: Long = FileDownload.CHUNK) {
        val calls = mutableListOf<Pair<Long, Long>>()
        var answer: ((Long, Long) -> ActionResult<FilesReadRangeResult>)? = null

        fun fetch(offset: Long, length: Long): ActionResult<FilesReadRangeResult> {
            calls += offset to length
            answer?.let { return it(offset, length) }
            val start = minOf(offset, bytes.size.toLong()).toInt()
            val end = minOf(bytes.size.toLong(), offset + minOf(length, most)).toInt()
            return ActionResult.Done(
                FilesReadRangeResult(FileRangeKind.File, bytes.copyOfRange(start, end), bytes.size.toLong(), modifiedAt, end >= bytes.size),
            )
        }
    }

    private fun TestScope.download(engine: Engine, parallel: Int = 4) =
        FileDownload({ offset, length -> engine.fetch(offset, length) }, UnconfinedTestDispatcher(testScheduler), parallel)

    @Test
    fun `each file opens by its extension inside the app or with another app`() {
        assertEquals(FilePreview.Pdf, FilePreview.of("/p/Manual.PDF"))
        assertEquals(FilePreview.Image, FilePreview.of("/p/foto.jpg"))
        assertEquals(FilePreview.Image, FilePreview.of("/p/logo.svg"))
        assertEquals(FilePreview.Video, FilePreview.of("/p/demo.mp4"))
        assertEquals(FilePreview.Video, FilePreview.of("/p/clip.mov"))
        assertEquals(FilePreview.Audio, FilePreview.of("/p/voz.m4a"))
        assertEquals(FilePreview.Audio, FilePreview.of("/p/song.flac"))
        for (name in listOf("informe.docx", "datos.xlsx", "deck.pptx", "a.pages", "b.numbers", "c.key", "build.log", "Makefile", ".env")) {
            assertEquals(name, FilePreview.OpenWith, FilePreview.of("/p/$name"))
        }
        assertTrue(FilePreview.Pdf.inside && FilePreview.Video.inside)
        assertFalse(FilePreview.OpenWith.inside)
    }

    @Test
    fun `the type offered to other apps comes from the extension, octet-stream when unknown`() {
        assertEquals("application/vnd.openxmlformats-officedocument.wordprocessingml.document", mimeTypeOf("/p/informe.DOCX"))
        assertEquals("application/vnd.apple.keynote", mimeTypeOf("/p/charla.key"))
        assertEquals("application/pdf", mimeTypeOf("/p/a.pdf"))
        assertEquals("application/x-thing", mimeTypeOf("/p/a.thing") { if (it == "thing") "application/x-thing" else null })
        assertEquals(OCTET_STREAM, mimeTypeOf("/p/a.unknownext"))
        assertEquals(OCTET_STREAM, mimeTypeOf("/p/Makefile") { error("not asked without an extension") })
    }

    @Test
    fun `a file comes in ranges, in order, with its progress, to a copy of the same bytes`() = runTest {
        val bytes = Random(7).nextBytes(3 * 1_048_576 + 12_345)
        val engine = Engine(bytes)
        val target = temp.newFile("manual.pdf")
        val progress = mutableListOf<Pair<Long, Long>>()
        val result = download(engine).into(target) { received, total -> progress += received to total }
        assertEquals(DownloadResult.Done(target, bytes.size.toLong(), (result as DownloadResult.Done).version), result)
        assertArrayEquals(bytes, target.readBytes())
        assertEquals("only the whole copy is left", listOf(target), target.parentFile!!.listFiles()!!.toList())
        assertEquals(7, engine.calls.size)
        assertEquals(engine.calls.map { it.first }, (0 until 7).map { it * FileDownload.CHUNK })
        assertEquals(bytes.size.toLong(), progress.last().first)
        assertTrue(progress.all { it.second == bytes.size.toLong() })
        assertEquals(progress.map { it.first }, progress.map { it.first }.sorted())
    }

    @Test
    fun `an engine that gives less than asked is asked for the rest`() = runTest {
        val bytes = Random(3).nextBytes(1_300_000)
        val engine = Engine(bytes, most = 200_000)
        val target = temp.newFile("big.png")
        assertEquals(DownloadResult.Done(target, bytes.size.toLong()), (download(engine).into(target) as DownloadResult.Done).copy(version = null))
        assertArrayEquals(bytes, target.readBytes())
    }

    @Test
    fun `an empty file is one call and an empty copy`() = runTest {
        val engine = Engine(ByteArray(0))
        val target = temp.newFile("empty.pdf")
        assertEquals(DownloadResult.Done(target, 0), (download(engine).into(target) as DownloadResult.Done).copy(version = null))
        assertEquals(listOf(0L to FileDownload.CHUNK), engine.calls)
    }

    @Test
    fun `a file that changes on the engine stops the download and leaves no copy`() = runTest {
        val engine = Engine(Random(1).nextBytes(2_000_000))
        // Saved again on the engine, same size, just after the first range.
        engine.answer = { offset, length ->
            engine.answer = null
            engine.fetch(offset, length).also { engine.modifiedAt = 2_000 }
        }
        val target = temp.newFile("a.mp4")
        assertEquals(DownloadResult.Failed(DownloadError.Changed), download(engine, parallel = 1).into(target))
        assertFalse(target.exists())
    }

    @Test
    fun `a file that grows on the engine is a change too`() = runTest {
        val engine = Engine(Random(1).nextBytes(1_000_000))
        val download = FileDownload({ offset, length ->
            val answer = engine.fetch(offset, length)
            if (offset == 0L) engine.bytes += ByteArray(10)
            answer
        }, UnconfinedTestDispatcher(testScheduler), 1)
        val target = temp.newFile("a.mp4")
        assertEquals(DownloadResult.Failed(DownloadError.Changed), download.into(target))
        assertFalse(target.exists())
    }

    @Test
    fun `a dropped connection, a refused path or a folder fail with their own reason and leave no copy`() = runTest {
        val cases = listOf(
            ActionResult.NotConnected to DownloadError.Disconnected,
            ActionResult.Failed(CallException.Disconnected("files.read_range", null, inFlight = true)) to DownloadError.Disconnected,
            ActionResult.Failed(CallException.Remote("files.read_range", RpcError(RpcErrorCode.InvalidParams, "outside"))) to DownloadError.Unreadable,
            ActionResult.Failed(CallException.Remote("files.read_range", RpcError(RpcErrorCode.Internal, "boom"))) to DownloadError.Failed,
            ActionResult.Done(FilesReadRangeResult(FileRangeKind.NotRegular)) to DownloadError.Unreadable,
            ActionResult.Done(FilesReadRangeResult(FileRangeKind.Unreadable)) to DownloadError.Unreadable,
        )
        for ((answer, error) in cases) {
            val bytes = Random(2).nextBytes(1_500_000)
            val engine = Engine(bytes)
            // The first range arrives; the second fails.
            engine.answer = { offset, length -> if (offset == 0L) Engine(bytes).fetch(offset, length) else answer }
            val target = temp.newFile()
            assertEquals(answer.toString(), DownloadResult.Failed(error), download(engine, parallel = 1).into(target))
            assertFalse(target.exists())
        }
        assertEquals("no copy and no partial file left", emptyList<File>(), temp.root.listFiles()!!.toList())
    }

    @Test
    fun `cancelling stops asking for ranges and deletes the partial copy`() = runTest {
        val bytes = Random(5).nextBytes(3_000_000)
        val engine = Engine(bytes)
        val held = CompletableDeferred<Unit>()
        val download = FileDownload({ offset, length ->
            if (offset > 0) held.await()
            engine.fetch(offset, length)
        }, StandardTestDispatcher(testScheduler), 2)
        val folder = temp.newFolder()
        val target = File(folder, "big.mov")
        var received = 0L
        val job = async { download.into(target) { r, _ -> received = r } }
        runCurrent()
        assertEquals(FileDownload.CHUNK, received)
        // Half a file never has the copy's name: its bytes are in the partial file beside it.
        assertFalse(target.exists())
        val partial = folder.listFiles()!!.single()
        assertTrue(partial.name, partial.name.startsWith(".") && partial.name.endsWith(FileDownload.PARTIAL))
        assertEquals(FileDownload.CHUNK, partial.length())
        val asked = engine.calls.size
        job.cancel()
        runCurrent()
        held.complete(Unit)
        runCurrent()
        assertTrue(job.isCancelled)
        assertEquals(emptyList<File>(), folder.listFiles()!!.toList())
        assertEquals(asked, engine.calls.size)
        assertEquals(FileDownload.CHUNK, received)
    }

    @Test
    fun `a copy is deleted with its folder, and the start clears what an earlier process left`() {
        val root = temp.newFolder("viewer")
        val earlier = ViewerCopies(root, process = "earlier")
        val left = earlier.create("informe.docx").apply { writeText("x") }
        val copies = ViewerCopies(root, process = "now")
        val mine = copies.create("manual.pdf").apply { writeText("y") }
        val other = copies.create("manual.pdf").apply { writeText("z") }
        assertEquals("manual.pdf", mine.name)
        assertTrue(mine.parentFile != other.parentFile)
        copies.clearLeftovers()
        assertFalse(left.exists())
        assertTrue(mine.exists())
        copies.delete(mine)
        assertFalse(mine.parentFile!!.exists())
        assertTrue(other.exists())
        copies.delete(other)
        assertEquals(listOf("now"), root.list()!!.toList())
        assertEquals(0, root.resolve("now").list()!!.size)
        assertEquals("file", copies.create("..").name)
    }
}
