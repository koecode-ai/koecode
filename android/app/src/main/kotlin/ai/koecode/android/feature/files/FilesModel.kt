// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.problem
import ai.koecode.android.common.refusal
import ai.koecode.android.device.SessionFolder
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.ReadFile
import ai.koecode.android.feature.common.SaveError
import ai.koecode.koewire.FileEntry
import ai.koecode.koewire.GitFileStatus
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.state.ActionResult
import android.graphics.Bitmap
import android.graphics.BitmapFactory

/** One entry of a folder: a folder or a file, by its absolute [path], with its git state when it has one. */
data class FileItem(
    val name: String,
    val path: String,
    val isDir: Boolean,
    /** Only for files, as the iPad colours them; null when unchanged. */
    val status: GitFileStatus? = null,
) {
    companion object {
        /** [entries] of [folder], in the engine's order, with the files' states from `git.status` (absolute path → state). */
        fun of(folder: String, entries: List<FileEntry>, statuses: Map<String, GitFileStatus>): List<FileItem> =
            entries.map { entry ->
                val path = child(folder, entry.name)
                FileItem(entry.name, path, entry.isDir, if (entry.isDir) null else statuses[path])
            }

        /** [name] inside [folder] (`/` itself included). */
        fun child(folder: String, name: String): String = if (folder.endsWith("/")) folder + name else "$folder/$name"
    }
}

/** The last component of [path]: a folder's or a file's name (the path itself for `/`). */
fun nameOf(path: String): String = SessionFolder.nameOf(path.trimEnd('/')).ifEmpty { path }

/** What a files screen shows once loaded: a folder, or a file in the viewer. */
sealed interface FilesContent {
    /** A folder's entries; empty: «Carpeta vacía». */
    data class Folder(val items: List<FileItem>) : FilesContent

    /**
     * A file in the viewer, and its whole [text] when it can be edited: a text file of at most
     * [FileDraft.EDIT_LIMIT] characters (an image, a binary, an unreadable or a too large file: null). [version]: the
     * engine's for that text, when it gives one.
     */
    data class File(val file: ReadFile, val text: String? = null, val version: String? = null) : FilesContent {
        val editable: Boolean get() = text != null

        companion object {
            /** [content] as the viewer shows it: editable when it is a text that fits [FileDraft.EDIT_LIMIT]. */
            fun text(content: String, version: String? = null): File =
                File(ReadFile.Text.of(content), content.takeIf { it.length <= FileDraft.EDIT_LIMIT }, version)
        }
    }
}

/**
 * A text file open in the editor: the text it was typed over ([original]), what is typed ([text]) and the [version] of
 * the first, the only one a save replaces unasked; null when the engine gives none.
 */
data class FileDraft(val original: String, val text: String = original, val version: String? = null) {
    val hasChanges: Boolean get() = text != original

    companion object {
        /**
         * The longest text the editor opens, in characters: a larger one (the engine shows up to 5 MB) is
         * only viewed, as a plain text field would not stay fluid.
         */
        const val EDIT_LIMIT = 1_000_000
    }
}

/** Whether a save wrote nothing because the file is no longer the version its text was typed over. */
val ActionResult<*>.fileChanged: Boolean get() = refusal?.detail?.code == "file_changed"

/** Why a file was not saved: [SaveError.Refused] is `invalid_params`, a path out of the session's reach or a folder. */
fun fileSaveError(result: ActionResult<*>): SaveError? = SaveError.of(result, refusedBy = RpcErrorCode.InvalidParams)

/**
 * The editor of the file shown: its [draft], whether it is [saving], whether the engine's copy changed and
 * the save waits for «Sobrescribir» ([confirmOverwrite]), and the last [error].
 */
data class FileEditor(
    val draft: FileDraft,
    val saving: Boolean = false,
    val confirmOverwrite: Boolean = false,
    val error: SaveError? = null,
) {
    val hasChanges: Boolean get() = draft.hasChanges

    val canSave: Boolean get() = !saving && !confirmOverwrite && draft.hasChanges
}

/** A files screen: its title (the folder's or the file's name) and what it shows. */
data class FilesPage(
    val title: String = "",
    /** The absolute path shown; null until the session's folder is known. */
    val path: String? = null,
    /** Failed: the engine did not answer, or the session has no folder (`files_unavailable` + «Volver a escanear»). */
    val content: Loadable<FilesContent> = Loadable.Loading,
    /** The file being edited; null in the viewer. */
    val editor: FileEditor? = null,
    /**
     * The file shown when `files.read` does not give it whole (binary or too large), but a range at a
     * time: how it is shown and its copy on the device. Null otherwise.
     */
    val preview: FileCopy? = null,
) {
    /** «Editar» is offered: a text file that fits the editor, not being edited. */
    val canEdit: Boolean get() = editor == null && (content.loaded as? FilesContent.File)?.editable == true
}

/**
 * A file of the project the viewer shows from a copy on the device: as [kind] says (inside the app, or «Abrir
 * con…»), [bytes] long as `files.read` said, and its copy's [state]. [openWhenReady]: «Abrir con…» was tapped
 * before the copy was ready, so it opens as soon as it is.
 */
data class FileCopy(
    val kind: FilePreview,
    val bytes: Long,
    val state: CopyState = CopyState.NotDownloaded,
    val openWhenReady: Boolean = false,
    /** «Abrir con…» found no app on this device for the file's type: the viewer says so. */
    val noApp: Boolean = false,
)

/** Where a viewer's copy is: not on the device, coming, ready, or failed (deleted, and why). */
sealed interface CopyState {
    /** Not downloaded: a type for «Abrir con…» until it is tapped, or a download that was cancelled. */
    data object NotDownloaded : CopyState

    /** [received] of [total] bytes written (the total is 0 until the engine's first answer gives it). */
    data class Downloading(val received: Long, val total: Long) : CopyState {
        /** From 0 to 1; 0 while the total is not known. */
        val fraction: Float get() = if (total > 0) (received.toDouble() / total).toFloat().coerceIn(0f, 1f) else 0f
    }

    /** The whole copy, at [file], of the engine's file [version]; null when its bytes came with `files.read`. */
    data class Ready(val file: java.io.File, val size: Long, val version: FileVersion? = null) : CopyState

    /** The download stopped ([error]); nothing of it is left. */
    data class Failed(val error: DownloadError) : CopyState
}

/** An image decoded for the screen: [bitmap], sampled down if it was too large to draw, and its own size. */
class FittedImage(val bitmap: Bitmap, val width: Int, val height: Int)

/**
 * [data] decoded with at most [maxPixels] (by powers of two, as [BitmapFactory.Options.inSampleSize]): a
 * camera's photo would take hundreds of MB and is past what a canvas draws. Null when it is not an image.
 */
fun decodeFitted(data: ByteArray, maxPixels: Long = MAX_IMAGE_PIXELS): FittedImage? =
    decodeFitted(maxPixels) { options -> BitmapFactory.decodeByteArray(data, 0, data.size, options) }

/**
 * The image in [file] decoded as [decodeFitted] does with bytes, read from the file: a downloaded image is never
 * whole in memory, only its sampled bitmap. Null when it is not an image Android decodes.
 */
fun decodeFitted(file: java.io.File, maxPixels: Long = MAX_IMAGE_PIXELS): FittedImage? =
    decodeFitted(maxPixels) { options -> BitmapFactory.decodeFile(file.path, options) }

/** [decode] run twice: for the size alone, then sampled down by powers of two to at most [maxPixels]. */
private inline fun decodeFitted(maxPixels: Long, decode: (BitmapFactory.Options) -> Bitmap?): FittedImage? {
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    decode(bounds)
    val (width, height) = bounds.outWidth to bounds.outHeight
    if (width <= 0 || height <= 0) return null
    val bitmap = decode(BitmapFactory.Options().apply { inSampleSize = sampleFor(width, height, maxPixels) }) ?: return null
    return FittedImage(bitmap, width, height)
}

/** The power of two an image of [width] × [height] is divided by so it has at most [maxPixels]. */
fun sampleFor(width: Int, height: Int, maxPixels: Long = MAX_IMAGE_PIXELS): Int {
    var sample = 1
    while ((width / sample).toLong() * (height / sample) > maxPixels) sample *= 2
    return sample
}

/** 12 megapixels: 48 MB in ARGB, well within what a canvas draws. */
private const val MAX_IMAGE_PIXELS = 4_096L * 3_072
