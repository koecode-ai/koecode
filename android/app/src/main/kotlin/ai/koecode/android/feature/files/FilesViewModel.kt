// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.common.EngineViewModel
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.ReadFile
import ai.koecode.android.feature.common.usable
import ai.koecode.connection.SessionEvent
import ai.koecode.koewire.FileRangeKind
import ai.koecode.koewire.FileReadKind
import ai.koecode.koewire.FilesChanged
import ai.koecode.koewire.FilesListParams
import ai.koecode.koewire.FilesReadRangeParams
import ai.koecode.koewire.FilesReadParams
import ai.koecode.koewire.FilesReadResult
import ai.koecode.koewire.FilesUnwatchParams
import ai.koecode.koewire.FilesWatchParams
import ai.koecode.koewire.FilesWriteParams
import ai.koecode.koewire.GitFileStatus
import ai.koecode.koewire.GitStatusParams
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineAction
import ai.koecode.state.SessionRef
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.io.File
import java.util.concurrent.atomic.AtomicReference
import kotlin.coroutines.cancellation.CancellationException

/**
 * One files screen (the iPad's `FileExplorerView`): the folder at
 * [path] (`files.list`, coloured by `git.status`), or the file at [path] in
 * the viewer (`files.read`) when it was tapped as a [file]. A null [path] is the session's folder. Every
 * call names the session as its scope, with absolute paths.
 *
 * A text file can be edited ([edit], [type], [save]): the text lives here, so a rotation keeps it, and a
 * save that fails keeps it too. A save writes only over the version its text was typed over (`if_version`): when the
 * engine has another one, it waits for «Sobrescribir» ([overwrite]).
 *
 * A file is watched while its screen lives (`files.watch`), again on each connection and when the engine drops the
 * watch, and read once it is watched and at each `files.changed`: the viewer shows what the engine has without leaving
 * what it showed meanwhile, and so does an editor without changes. With changes, what is typed and its version stay.
 *
 * It loads when the engine can answer and the session is known (its folder is the root), again after a
 * reconnection if it had not loaded, and on «Volver a escanear» ([rescan]).
 *
 * A file `files.read` does not give whole (binary or too large) is shown from a copy on the device when the engine
 * offers `files.read_range` ([FilesPage.preview]): a PDF, an image, a video or an audio is downloaded as soon as
 * it opens, any other type when «Abrir con…» is tapped ([openWith]). The download lives here, so a rotation does
 * not restart it; [cancelDownload] and a failure delete what was written, and leaving the viewer deletes the copy.
 */
class FilesViewModel(
    private val client: StateFlow<ClientState>,
    calls: EngineCalls,
    internal val ref: SessionRef,
    path: String?,
    private val file: Boolean,
    /** Where a text is cut into lines: up to 5 MB, off the main thread. */
    private val work: CoroutineDispatcher = Dispatchers.Default,
    /** Where the viewer's copies go; null: no copies (the viewer says «binario» or «demasiado grande»). */
    private val copies: ViewerCopies? = null,
    /** Where a copy is written and deleted. */
    private val io: CoroutineDispatcher = Dispatchers.IO,
    /** Where a file on screen is told, for `editor.state`; null: nowhere. */
    private val shownFiles: ShownFiles? = null,
) : EngineViewModel(calls, ref.engineId) {

    private val _page = MutableStateFlow(FilesPage(title = path?.let(::nameOf).orEmpty(), path = path))
    val page: StateFlow<FilesPage> = _page.asStateFlow()

    /** The one reading the file or the folder; a change told meanwhile leaves [again], and it reads once more. */
    private var loading: Job? = null
    private var again = false

    /** The connection a watch is asked on (counted by the engine's state); null while there is none, or it has no watches. */
    private var connection: Int? = null

    /** The connection the file is watched on; null when it is not. */
    private var watchedOn: Int? = null

    /** The times the engine said the watch is over. */
    private var ends = 0
    private val watching = Mutex()
    private var cleared = false

    /** This viewer's file, on screen for `editor.state` while the viewer lives. */
    private val shown: ShownFiles.Shown? = if (file && path != null) shownFiles?.show(ref, path) else null

    /** The download in flight, if any; its copy is its own until it is ready. */
    @Volatile
    private var downloading: Job? = null

    private val _opens = MutableSharedFlow<File>(extraBufferCapacity = 1, onBufferOverflow = BufferOverflow.DROP_OLDEST)

    /** A ready copy to offer to the device's apps («Abrir con…»): the screen opens the system's chooser on it. */
    val opens: SharedFlow<File> = _opens.asSharedFlow()

    init {
        if (file) follow()
        viewModelScope.launch {
            client.usable(engineId, EngineAction.ListFiles, also = { it.session(ref) != null }).collect { usable ->
                val content = _page.value.content
                if (usable && content !is Loadable.Loaded) load()
            }
        }
    }

    /** «Volver a escanear»: asks the engine again. */
    fun rescan() = load()

    private fun load() {
        loading?.cancel()
        again = false
        discardCopy()
        loading = viewModelScope.launch {
            val path = _page.value.path ?: client.value.session(ref)?.fullPath?.takeIf(String::isNotBlank)
            if (path == null) {
                _page.update { it.copy(content = Loadable.Failed) }
                return@launch
            }
            _page.update { it.copy(title = nameOf(path), path = path, content = Loadable.Loading) }
            if (file) watch(path)
            show(path, if (file) read(path) else list(path))
            if (_page.value.content is Loadable.Loaded) readWhileTold(path)
        }
    }

    /** The page shows [content], and brings its copy when that is how it is seen. */
    private fun show(path: String, content: Loadable<FilesContent>) {
        val preview = previewOf(path, content)
        _page.update { it.copy(content = content, preview = preview) }
        if (preview?.kind?.inside == true && shownImage() == null) download(openWhenReady = false)
    }

    // --- The file kept up to date ------------------------------------------------------------------------

    /** Watches the file on each connection, and reads it at each change. */
    private fun follow() {
        viewModelScope.launch {
            client.map { state ->
                state.engine(engineId)
                    ?.takeIf { it.canDo(EngineAction.WatchFile) && it.state.sessionsCurrent && state.session(ref) != null }
                    ?.state?.connections
            }.distinctUntilChanged().collect { now ->
                connection = now
                // The engine forgets a connection's watches.
                watchedOn = null
                if (now != null) refresh()
            }
        }
        viewModelScope.launch {
            calls.events(engineId).collect { event ->
                val changed = ((event as? SessionEvent.Stream)?.frame?.message as? FilesChanged)
                    ?.takeIf { it.sessionId == ref.sessionId && it.path == _page.value.path }
                if (changed?.ended == true) {
                    ends++
                    watchedOn = null
                }
                if (changed != null || (event is SessionEvent.Resynced && event.gap && watchedOn != null)) refresh()
            }
        }
    }

    /** The file may be another one: it is read, after the read under way if there is one. */
    private fun refresh() {
        again = true
        val path = _page.value.path ?: return
        if (loading?.isActive == true || _page.value.content !is Loadable.Loaded) return
        loading = viewModelScope.launch { readWhileTold(path) }
    }

    private suspend fun readWhileTold(path: String) {
        while (again) {
            again = false
            watch(path)
            readAgain(path)
        }
    }

    /**
     * Asks to be told of the file's changes, unless it is so already on this connection. Its answer is waited for even
     * when the screen leaves meanwhile: each watch the engine takes needs its `files.unwatch`, after its answer.
     */
    private suspend fun watch(path: String) = watching.withLock {
        val on = connection
        if (on == null || watchedOn == on || cleared) return@withLock
        withContext(NonCancellable) {
            val before = ends
            val done = request(RpcMethods.FilesWatch, FilesWatchParams(sessionId = ref.sessionId, path = path)) is ActionResult.Done
            // Told over before its answer was seen: the change that said so asks again.
            if (!done || ends != before) return@withContext
            if (cleared) unwatch(path) else if (connection == on) watchedOn = on
        }
    }

    private fun unwatch(path: String) = calls.post(engineId, RpcMethods.FilesUnwatch, FilesUnwatchParams(sessionId = ref.sessionId, path = path))

    /** `files.read` for what the screen shows already: a read that fails leaves it. */
    private suspend fun readAgain(path: String) {
        // What the file has is decided by the save on its way.
        saving?.join()
        val before = saves
        val read = (request(RpcMethods.FilesRead, FilesReadParams(sessionId = ref.sessionId, path = path)) as? ActionResult.Done)?.value ?: return
        reached(path, read)
        val old = _page.value.content.loaded as? FilesContent.File
        if (read.version != null && read.version == old?.version) return
        val content = contentOf(path, read)
        // Saved since it was asked: it may be the text from before.
        if (saves != before) {
            again = true
            return
        }
        val new = content.loaded as? FilesContent.File
        if (old != null && new != null && old.shows(new)) return checkCopy(path)
        val held = _page.value.preview
        val next = previewOf(path, content)
        if (held != null && held.kind == next?.kind && held.state !is CopyState.Ready && old?.file !is ReadFile.Image) {
            // Coming, cancelled or failed: a download finds the change by itself, and the others wait for the user.
            _page.update { it.copy(content = content, preview = it.preview?.copy(bytes = next.bytes)) }
        } else {
            discardCopy()
            show(path, content)
        }
        _page.update { page ->
            val editor = page.editor
            if (editor == null || editor.hasChanges || editor.saving) return@update page
            page.copy(editor = new?.text?.let { FileEditor(FileDraft(it, version = new.version)) })
        }
    }

    /** The engine gives the file: one it did not watch, because it was not there or the watch was over, can be now. */
    private suspend fun reached(path: String, read: FilesReadResult) {
        if (!file || read.kind == FileReadKind.Unreadable || read.kind == FileReadKind.Directory || watchedOn != null) return
        watch(path)
        // It may have changed between the two.
        if (watchedOn != null) again = true
    }

    /** `files.read` says the same of the file: whether the copy the viewer has is still its, by its size and date. */
    private suspend fun checkCopy(path: String) {
        val state = _page.value.preview?.state as? CopyState.Ready
        val version = state?.version ?: return
        val range = FilesReadRangeParams(sessionId = ref.sessionId, path = path, offset = 0, length = 1)
        val now = (request(RpcMethods.FilesReadRange, range) as? ActionResult.Done)?.value ?: return
        if (now.kind != FileRangeKind.File || FileVersion(now.size ?: 0, now.modifiedAt) == version) return
        val preview = _page.value.preview?.takeIf { it.state === state } ?: return
        discardReady()
        if (preview.kind.inside) download(openWhenReady = false)
    }

    /**
     * How the viewer shows a file `files.read` gave as binary or too large, from the engine a range at a time; null for
     * anything else.
     */
    private fun previewOf(path: String, content: Loadable<FilesContent>): FileCopy? {
        val shown = (content.loaded as? FilesContent.File)?.file ?: return null
        val bytes = when (shown) {
            is ReadFile.Binary -> shown.bytes
            is ReadFile.TooLarge -> shown.bytes ?: 0
            // Shown from its bytes; the copy is only for «Abrir con…» when Android cannot decode it (an SVG).
            is ReadFile.Image -> shown.bytes
            else -> return null
        }
        if (copies == null) return null
        return FileCopy(if (shown is ReadFile.Image) FilePreview.Image else FilePreview.of(path), bytes)
    }

    /** The image `files.read` gave whole, when that is what the viewer shows. */
    private fun shownImage(): ReadFile.Image? = (_page.value.content.loaded as? FilesContent.File)?.file as? ReadFile.Image

    /** «Reintentar» after a failed or cancelled download. */
    fun retry() {
        val preview = _page.value.preview ?: return
        if (preview.state is CopyState.Failed || preview.state is CopyState.NotDownloaded) download(preview.openWhenReady)
    }

    /** «Cancelar»: the download stops, what was written is deleted, and the file is shown not downloaded. */
    fun cancelDownload() {
        if (_page.value.preview?.state !is CopyState.Downloading) return
        downloading?.cancel()
        downloading = null
        _page.update { it.copy(preview = it.preview?.copy(state = CopyState.NotDownloaded, openWhenReady = false)) }
    }

    /**
     * «Abrir con…»: the copy goes to [opens], downloaded first when it is not on the device yet (once: tapped again
     * after coming back from the other app, the same copy opens).
     */
    fun openWith() {
        val preview = _page.value.preview ?: return
        if (preview.noApp) _page.update { it.copy(preview = it.preview?.copy(noApp = false)) }
        when (val state = preview.state) {
            is CopyState.Ready -> _opens.tryEmit(state.file)
            is CopyState.Downloading -> _page.update { it.copy(preview = it.preview?.copy(openWhenReady = true)) }
            CopyState.NotDownloaded, is CopyState.Failed -> download(openWhenReady = true)
        }
    }

    /** No app on this device opens the copy's type: the viewer says so (until «Abrir con…» is tapped again). */
    fun noAppOpens() = _page.update { it.copy(preview = it.preview?.copy(noApp = true)) }

    /**
     * The file at the page's path downloaded to a new copy (`files.read_range`), with its progress in the page. The
     * copy belongs to this download until it is ready: a cancellation or a failure deletes it.
     */
    private fun download(openWhenReady: Boolean, restarts: Int = 0) {
        val copies = copies ?: return
        val path = _page.value.path ?: return
        val bytes = _page.value.preview?.bytes ?: return
        val image = shownImage()?.data
        downloading?.cancel()
        discardReady()
        _page.update { it.copy(preview = it.preview?.copy(state = CopyState.Downloading(0, bytes), openWhenReady = openWhenReady)) }
        val target = AtomicReference<File?>()
        lateinit var job: Job
        fun current(update: (FileCopy) -> FileCopy) = _page.update { page ->
            if (downloading !== job) page else page.copy(preview = page.preview?.let(update))
        }
        job = viewModelScope.launch(start = CoroutineStart.LAZY) {
            val result = try {
                val copy = withContext(io) { copies.create(nameOf(path)).also(target::set) }
                when {
                    // Nothing to ask the engine: an empty copy, which the viewer says it cannot show.
                    bytes == 0L -> withContext(io) { FileDownload.write(copy, ByteArray(0)) }
                    // An image `files.read` gave whole: its bytes are already here.
                    image != null -> withContext(io) { FileDownload.write(copy, image) }
                    else -> FileDownload(
                        fetch = { offset, length ->
                            request(RpcMethods.FilesReadRange, FilesReadRangeParams(sessionId = ref.sessionId, path = path, offset = offset, length = length))
                        },
                        io = io,
                    ).into(copy) { received, total -> current { it.copy(state = CopyState.Downloading(received, total)) } }
                }
            } catch (e: CancellationException) {
                withContext(NonCancellable + io) { target.get()?.let(copies::delete) }
                throw e
            }
            when (result) {
                is DownloadResult.Done -> {
                    var open = false
                    current { preview ->
                        open = preview.openWhenReady
                        preview.copy(state = CopyState.Ready(result.file, result.size, result.version), openWhenReady = false)
                    }
                    if (open) _opens.tryEmit(result.file)
                }
                is DownloadResult.Failed -> {
                    withContext(io) { target.get()?.let(copies::delete) }
                    val waiting = _page.value.preview?.openWhenReady == true
                    // A file that is followed and changed under way is brought again, but not for ever: it may be one being written.
                    if (downloading === job && result.error == DownloadError.Changed && watchedOn != null && restarts < MAX_RESTARTS) {
                        return@launch download(waiting, restarts + 1)
                    }
                    current { it.copy(state = CopyState.Failed(result.error)) }
                }
            }
            if (downloading === job) {
                downloading = null
                // The change that was told while it came may be after it.
                if (watchedOn != null && result is DownloadResult.Done) refresh()
            }
        }
        downloading = job
        job.start()
    }

    /** The viewer's copy and its download, gone: on [rescan] and when the viewer leaves. */
    private fun discardCopy() {
        downloading?.cancel()
        downloading = null
        discardReady()
        _page.update { it.copy(preview = null) }
    }

    /** The ready copy, deleted (a single file and its folder: done here, without waiting for a thread). */
    private fun discardReady() {
        val ready = _page.value.preview?.state as? CopyState.Ready ?: return
        copies?.delete(ready.file)
        _page.update { it.copy(preview = it.preview?.copy(state = CopyState.NotDownloaded)) }
    }

    /** Leaving the viewer: the download stops and the copy is deleted. */
    override fun onCleared() {
        cleared = true
        val path = _page.value.path
        if (watchedOn != null && path != null) unwatch(path)
        watchedOn = null
        shown?.close()
        downloading?.cancel()
        downloading = null
        (_page.value.preview?.state as? CopyState.Ready)?.let { copies?.delete(it.file) }
    }

    /** The folder's entries, with the files' git states when the host has git. */
    private suspend fun list(folder: String): Loadable<FilesContent> {
        val entries = when (val result = request(RpcMethods.FilesList, FilesListParams(sessionId = ref.sessionId, path = folder))) {
            is ActionResult.Done -> result.value.entries
            else -> return Loadable.Failed
        }
        return Loadable.Loaded(FilesContent.Folder(FileItem.of(folder, entries, statuses())))
    }

    /** The git state of the session's changed files; none when the engine does not answer. */
    private suspend fun statuses(): Map<String, GitFileStatus> {
        val result = request(RpcMethods.GitStatus, GitStatusParams(sessionId = ref.sessionId))
        return (result as? ActionResult.Done)?.value?.statuses.orEmpty()
    }

    /** The file for the viewer; a folder opens as a folder. */
    private suspend fun read(path: String): Loadable<FilesContent> {
        val read = when (val result = request(RpcMethods.FilesRead, FilesReadParams(sessionId = ref.sessionId, path = path))) {
            is ActionResult.Done -> result.value
            else -> return Loadable.Failed
        }
        reached(path, read)
        return contentOf(path, read)
    }

    private suspend fun contentOf(path: String, read: FilesReadResult): Loadable<FilesContent> = when (read.kind) {
        FileReadKind.Directory -> list(path)
        else -> Loadable.Loaded(shown(read))
    }

    private suspend fun viewed(read: FilesReadResult): ReadFile = when (read.kind) {
        FileReadKind.Text -> read.content?.let { withContext(work) { ReadFile.Text.of(it) } } ?: ReadFile.Unreadable
        FileReadKind.Image -> read.data?.let { ReadFile.Image(it, read.bytes ?: it.size.toLong()) } ?: ReadFile.Unreadable
        FileReadKind.Binary -> ReadFile.Binary(read.bytes ?: 0)
        FileReadKind.TooLarge -> ReadFile.TooLarge(read.bytes ?: 0)
        else -> ReadFile.Unreadable
    }

    private suspend fun shown(read: FilesReadResult): FilesContent.File {
        val text = read.content
        return if (read.kind == FileReadKind.Text && text != null) withContext(work) { FilesContent.File.text(text, read.version) } else FilesContent.File(viewed(read))
    }

    /** «Editar»: the file shown, as it was read, in the editor. */
    fun edit() {
        val page = _page.value
        if (!page.canEdit) return
        val shown = page.content.loaded as? FilesContent.File
        val text = shown?.text ?: return
        editing++
        _page.update { it.copy(editor = FileEditor(FileDraft(text, version = shown.version))) }
    }

    /** The text as typed now. */
    fun type(text: String) = _page.update { page ->
        val editor = page.editor ?: return@update page
        page.copy(editor = editor.copy(draft = editor.draft.copy(text = text)))
    }

    /** Leaving the editor (after «Descartar cambios» when it had changes): the viewer again. */
    fun stopEditing() {
        // A save on its way goes on: the engine writes it anyway, and the next one waits for it.
        editing++
        _page.update { it.copy(editor = null) }
    }

    /**
     * «Guardar»: over the version the text was typed over; when the engine has another one the save waits for
     * [overwrite]. A failed write keeps the text and says why.
     */
    fun save() = write(confirmed = false)

    /** «Sobrescribir»: the file changed on the engine, and the user's text replaces it. */
    fun overwrite() = write(confirmed = true)

    /** «Seguir editando» on the overwrite question: nothing is saved. */
    fun keepEditing() = _page.update { page -> page.copy(editor = page.editor?.copy(confirmOverwrite = false)) }

    /** The last save sent: the next one, and a read of the file, wait for it. */
    private var saving: Job? = null
    private var saves = 0

    /** Which opening of the editor this is: a save from another one says nothing here. */
    private var editing = 0

    private fun write(confirmed: Boolean) {
        val page = _page.value
        val editor = page.editor ?: return
        val path = page.path ?: return
        if (editor.saving || !editor.hasChanges || (editor.confirmOverwrite && !confirmed)) return
        val draft = editor.draft
        _page.update { it.copy(editor = editor.copy(saving = true, confirmOverwrite = false, error = null)) }
        val before = saving
        val opened = editing
        saves++
        saving = viewModelScope.launch {
            before?.join()
            val params = FilesWriteParams(sessionId = ref.sessionId, path = path, content = draft.text, ifVersion = if (confirmed) null else draft.version)
            val result = request(RpcMethods.FilesWrite, params)
            if (result !is ActionResult.Done) {
                val changed = result.fileChanged
                val error = if (changed) null else fileSaveError(result)
                _page.update { if (editing != opened) it else it.copy(editor = it.editor?.copy(saving = false, confirmOverwrite = changed, error = error)) }
                return@launch
            }
            val version = result.value.version
            val shown = withContext(work) { FilesContent.File.text(draft.text, version) }
            _page.update { current ->
                if (editing != opened) return@update current.copy(content = Loadable.Loaded(shown))
                // Typed on while it saved: it stays in the editor, now against the saved text.
                val next = current.editor?.takeIf { it.draft.text != draft.text }?.let { it.copy(draft = FileDraft(draft.text, it.draft.text, version), saving = false) }
                current.copy(content = Loadable.Loaded(shown), editor = next)
            }
        }
    }

    private companion object {
        /** The downloads of a file that changes while it comes, one after another, before it is said. */
        const val MAX_RESTARTS = 3
    }
}

/** Whether the viewer shows the same with [other], which has no version to compare. */
private fun FilesContent.File.shows(other: FilesContent.File): Boolean {
    val (old, new) = file to other.file
    return if (old is ReadFile.Image && new is ReadFile.Image) old.data.contentEquals(new.data) else this == other
}
