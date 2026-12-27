// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.connection.CallException
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.state.ActionResult
import java.io.File
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

@OptIn(ExperimentalCoroutinesApi::class)
class ProjectImagesTest {
    @get:Rule
    val temp = TemporaryFolder()

    private val hash = "a".repeat(64)
    private val asked = mutableListOf<String>()
    private var answer: ActionResult<ByteArray> = ActionResult.Done("png".toByteArray())

    private fun images(folder: File, dispatcher: CoroutineDispatcher, scope: CoroutineScope) = ProjectImages(
        folder = folder,
        fetch = { engineId, projectId ->
            asked += "$engineId/$projectId"
            answer
        },
        decode = { String(it) },
        scope = scope,
        io = dispatcher,
    )

    @Test
    fun `a picture is asked for once per hash, kept on disk, and read from there next time`() = runTest(UnconfinedTestDispatcher()) {
        val dispatcher = UnconfinedTestDispatcher(testScheduler)
        val folder = temp.newFolder("images")
        val first = images(folder, dispatcher, backgroundScope)
        first.want("e1", "p1", hash)
        first.want("e1", "p1", hash)
        assertEquals(listOf("e1/p1"), asked)
        assertEquals(mapOf(hash to "png"), first.images.value)
        assertEquals("png", File(folder, "$hash.png").readText())

        // Another run of the app: from the disk, nothing asked.
        val again = images(folder, dispatcher, backgroundScope)
        again.want("e1", "p1", hash)
        assertEquals(1, asked.size)
        assertEquals(mapOf(hash to "png"), again.images.value)
    }

    @Test
    fun `not connected is asked again, the engine's no is not, and a hash that is not one is never asked`() = runTest(UnconfinedTestDispatcher()) {
        val dispatcher = UnconfinedTestDispatcher(testScheduler)
        val images = images(temp.newFolder("images"), dispatcher, backgroundScope)
        answer = ActionResult.NotConnected
        images.want("e1", "p1", hash)
        images.want("e1", "p1", hash)
        assertEquals(2, asked.size)
        answer = ActionResult.Failed(CallException.Remote("project.image", RpcError(RpcErrorCode.NotFound, "no picture")))
        images.want("e1", "p1", hash)
        images.want("e1", "p1", hash)
        assertEquals(3, asked.size)
        images.want("e1", "p1", "../../etc/passwd")
        assertEquals(3, asked.size)
        assertEquals(emptyMap<String, String>(), images.images.value)
    }
}
