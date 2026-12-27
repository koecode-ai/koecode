// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.connection.CallException
import ai.koecode.koewire.ProjectImageParams
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientDispatcher
import ai.koecode.state.map
import android.graphics.BitmapFactory
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File

/**
 * The projects' pictures (`project.image`), by the hash of their PNG, as the iPhone keeps them: each one
 * read from [folder] if it is there, otherwise asked for once with `project.image` ([fetch]) and written there.
 * A new hash is a new picture; one that failed to arrive is asked for again the next time it is [want]ed.
 */
class ProjectImages<T : Any>(
    private val folder: File,
    private val fetch: suspend (engineId: String, projectId: String) -> ActionResult<ByteArray>,
    private val decode: (ByteArray) -> T?,
    private val scope: CoroutineScope,
    private val io: CoroutineDispatcher,
) {
    private val _images = MutableStateFlow<Map<String, T>>(emptyMap())

    /** The pictures held, by hash. */
    val images: StateFlow<Map<String, T>> = _images.asStateFlow()

    /** The hashes held, being read or asked for, or that cannot be had (not found, not a picture). */
    private val wanted = HashSet<String>()

    /** The picture [hash] of [projectId] on [engineId]: read or asked for, unless it is already. */
    fun want(engineId: String, projectId: String, hash: String) {
        // The hash names the file: only what the engine sends, a SHA-256 in hex.
        if (!HASH.matches(hash)) return
        synchronized(wanted) { if (!wanted.add(hash)) return }
        scope.launch {
            val file = File(folder, "$hash.png")
            val bytes = withContext(io) { file.takeIf { it.isFile }?.readBytes() }
                ?: when (val result = fetch(engineId, projectId)) {
                    is ActionResult.Done -> result.value.also { withContext(io) { save(file, it) } }
                    // Not connected, or the connection failed: asked for again later. The engine's answer
                    // (not found: it has none now): not again for this hash.
                    ActionResult.NotConnected -> retryLater(hash)
                    is ActionResult.Failed -> if (result.error is CallException.Remote) null else retryLater(hash)
                    ActionResult.Unavailable -> null
                }
            val image = bytes?.let { withContext(io) { decode(it) } } ?: return@launch
            _images.update { it + (hash to image) }
        }
    }

    private fun retryLater(hash: String): ByteArray? {
        synchronized(wanted) { wanted -= hash }
        return null
    }

    private fun save(file: File, bytes: ByteArray) {
        folder.mkdirs()
        val partial = File(folder, "${file.name}.part")
        partial.writeBytes(bytes)
        partial.renameTo(file)
    }

    companion object {
        private val HASH = Regex("[0-9a-f]{64}")

        /** The app's: in [folder] (the cache), asked for through [dispatcher], decoded as Android bitmaps. */
        fun of(folder: File, dispatcher: ClientDispatcher, scope: CoroutineScope, io: CoroutineDispatcher) = ProjectImages(
            folder = folder,
            fetch = { engineId, projectId -> dispatcher.request(engineId, RpcMethods.ProjectImage, ProjectImageParams(projectId)).map { it.data } },
            decode = { bytes -> BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.asImageBitmap() },
            scope = scope,
            io = io,
        )
    }
}

/** The projects' pictures on screen, by hash: what [ProjectBadgeIcon] draws instead of the symbol. */
val LocalProjectImages = staticCompositionLocalOf<Map<String, ImageBitmap>> { emptyMap() }
