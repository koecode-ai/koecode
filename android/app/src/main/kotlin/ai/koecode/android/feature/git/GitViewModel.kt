// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.git

import ai.koecode.android.common.EngineRefusal
import ai.koecode.android.common.engineRefusal
import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.common.EngineViewModel
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.ReadFile
import ai.koecode.android.feature.common.usable
import ai.koecode.android.settings.GitScopePrefs
import ai.koecode.connection.SessionEvent
import ai.koecode.koewire.GitActionKind
import ai.koecode.koewire.GitActionParams
import ai.koecode.koewire.GitBranchParams
import ai.koecode.koewire.GitChanged
import ai.koecode.koewire.GitChangesParams
import ai.koecode.koewire.GitCommitParams
import ai.koecode.koewire.GitContentKind
import ai.koecode.koewire.GitContentParams
import ai.koecode.koewire.GitFingerprintParams
import ai.koecode.koewire.GitRepo
import ai.koecode.koewire.GitReposParams
import ai.koecode.koewire.GitUnwatchParams
import ai.koecode.koewire.GitWatchParams
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.RpcMethod
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineAction
import ai.koecode.state.SessionRef
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.FlowPreview
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.debounce
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/**
 * The session's repository (the iPad's `RemoteGitPanel`): its branch, its staged
 * changes and the rest, the actions on them, a commit, and the file open in the diff.
 *
 * While the screen lives the repository is watched (`git.watch`), again after each reconnection; each
 * `git.changed` (or a resync with a gap) checks `git.fingerprint`, [CHECK_DEBOUNCE_MS] after the last
 * one, and loads the changes only when it changed. Leaving unwatches it.
 */
@OptIn(FlowPreview::class)
class GitViewModel(
    private val client: StateFlow<ClientState>,
    calls: EngineCalls,
    private val ref: SessionRef,
    /** Where the folder filter's choice is remembered; none keeps it for this screen only. */
    private val scopePrefs: GitScopePrefs? = null,
) : EngineViewModel(calls, ref.engineId) {

    private val _page = MutableStateFlow(GitPage())
    val page: StateFlow<GitPage> = _page.asStateFlow()

    private val _message = MutableStateFlow("")

    /** The commit message being written. */
    val message: StateFlow<String> = _message.asStateFlow()

    private val _commitError = MutableStateFlow<EngineRefusal?>(null)

    /** Why the engine refused the last commit (nothing staged, Git's own error…); cleared by the next edit. */
    val commitError: StateFlow<EngineRefusal?> = _commitError.asStateFlow()

    private val openKey = MutableStateFlow<String?>(null)
    private val content = MutableStateFlow<Map<String, Loadable<ReadFile>>>(emptyMap())

    /** The file open in the diff; null when none is, or it is no longer changed. */
    val open: StateFlow<GitFileView?> = combine(_page, openKey, content) { page, key, loaded ->
        val file = key?.let(page::file) ?: return@combine null
        GitFileView(file, if (file.untracked) loaded[file.path] ?: Loadable.Loading else null)
    }.stateIn(viewModelScope, SharingStarted.Eagerly, null)

    /** Loads take turns: an action's reload and a `git.changed` never interleave. */
    private val loads = Mutex()
    private val checks = MutableSharedFlow<Unit>(extraBufferCapacity = 1, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    private var fingerprint: String? = null

    /** The repository watched on this connection; null until watched, and after a disconnection. */
    private var watched: GitRepo? = null

    /** The session's folder on the engine's machine. */
    private val folder: String? get() = client.value.session(ref)?.fullPath

    /** The remembered choice is read once, on the first start. */
    private var scopeRead = false

    init {
        viewModelScope.launch {
            client.usable(engineId, EngineAction.GitRepos).collect { usable ->
                _page.update { it.copy(canEdit = usable) }
                // The engine forgets a connection's watches: the next one watches again.
                if (usable) start() else watched = null
            }
        }
        viewModelScope.launch {
            calls.events(engineId).collect { event ->
                val repo = _page.value.repo ?: return@collect
                val changed = event is SessionEvent.Event && (event.frame.message as? GitChanged)?.let { it.repoRoot == repo.root && it.sessionId == ref.sessionId } == true
                if (changed || (event is SessionEvent.Resynced && event.gap)) checks.tryEmit(Unit)
            }
        }
        viewModelScope.launch {
            checks.debounce(CHECK_DEBOUNCE_MS).collect { checkFingerprint() }
        }
    }

    /** «Reintentar»: asks for the repositories again. */
    fun retry() {
        viewModelScope.launch { start() }
    }

    /** Shows [repo] (the picker, when the folder has several). */
    fun select(repo: GitRepo) {
        if (repo == _page.value.repo) return
        viewModelScope.launch {
            _page.update { it.copy(repo = repo, tree = Loadable.Loading, scope = GitScope.prefix(repo.root, folder)) }
            follow(repo)
        }
    }

    /** The folder chip: the session's folder, or the whole repo ([whole]); remembered for the folder. */
    fun setWholeRepo(whole: Boolean) {
        if (_page.value.wholeRepo == whole) return
        _page.update { it.copy(wholeRepo = whole) }
        val prefs = scopePrefs ?: return
        val path = folder ?: return
        viewModelScope.launch { prefs.setGitWholeRepo(GitScopePrefs.folder(ref.engineId, path), whole) }
    }

    fun openFile(file: GitFile) {
        openKey.value = file.key
        if (file.untracked && content.value[file.path]?.loaded !is ReadFile.Text) loadContent(file)
    }

    fun closeFile() {
        openKey.value = null
    }

    fun stage(file: GitFile) = act(GitActionKind.Stage, file.path)

    fun unstage(file: GitFile) = act(GitActionKind.Unstage, file.path)

    /** Back to the index version; an untracked file is deleted. The screen asks first. */
    fun discard(file: GitFile) = act(if (file.untracked) GitActionKind.RemoveUntracked else GitActionKind.Discard, file.path)

    /** Everything shown: only the folder's while the folder filter applies. */
    fun stageAll() = act(GitActionKind.StageAll, pathspec = shownFolder())

    fun unstageAll() = act(GitActionKind.UnstageAll, pathspec = shownFolder())

    /** Every unstaged change and untracked file shown. The screen asks first. */
    fun discardAll() = act(GitActionKind.DiscardAll, pathspec = shownFolder())

    fun setMessage(text: String) {
        _message.value = text
        _commitError.value = null
    }

    /** Whether «Commit» can go: something staged (in the whole repo: the index is one), a message, and an engine. */
    fun canCommit(page: GitPage, message: String): Boolean = page.canEdit && page.tree.loaded?.staged.orEmpty().isNotEmpty() && message.isNotBlank()

    /** Commits what is staged with the message; on success the message empties. */
    fun commit() {
        val page = _page.value
        val repo = page.repo ?: return
        val text = _message.value.trim()
        if (!canCommit(page, text)) return
        send(RpcMethods.GitCommit, GitCommitParams(sessionId = ref.sessionId, repoRoot = repo.root, message = text)) { result ->
            when (result) {
                is ActionResult.Done -> {
                    if (_message.value.trim() == text) _message.value = ""
                    reload()
                }
                else -> result.engineRefusal?.let { _commitError.value = it } ?: report(result)
            }
        }
    }

    override fun onCleared() {
        watched?.let { calls.post(engineId, RpcMethods.GitUnwatch, GitUnwatchParams(sessionId = ref.sessionId, repoRoot = it.root)) }
        watched = null
    }

    // --- Loading -------------------------------------------------------------------------------------

    /** The repositories, then the first one (or the one shown, when it is still there). */
    private suspend fun start() {
        if (_page.value.repo == null) _page.update { it.copy(tree = Loadable.Loading) }
        if (!scopeRead) {
            scopeRead = true
            val path = folder
            if (scopePrefs != null && path != null) {
                val whole = scopePrefs.gitWholeRepo(GitScopePrefs.folder(ref.engineId, path))
                _page.update { it.copy(wholeRepo = whole) }
            }
        }
        val repos = ask(RpcMethods.GitRepos, GitReposParams(sessionId = ref.sessionId))?.repos.orEmpty()
        val repo = repos.firstOrNull { it.root == _page.value.repo?.root } ?: repos.firstOrNull()
        if (repo == null) {
            _page.update { it.copy(tree = Loadable.Failed, repos = emptyList(), repo = null) }
            return
        }
        _page.update { it.copy(repos = repos, repo = repo, scope = GitScope.prefix(repo.root, folder)) }
        follow(repo)
    }

    /** Watches [repo] instead of the one watched, and loads it. */
    private suspend fun follow(repo: GitRepo) {
        val previous = watched
        if (previous != null && previous != repo) {
            watched = null
            request(RpcMethods.GitUnwatch, GitUnwatchParams(sessionId = ref.sessionId, repoRoot = previous.root))
        }
        if (watched != repo && request(RpcMethods.GitWatch, GitWatchParams(sessionId = ref.sessionId, repoRoot = repo.root)) is ActionResult.Done) {
            watched = repo
        }
        reload()
    }

    /** After a `git.changed`: loads only when the fingerprint moved. */
    private suspend fun checkFingerprint() {
        val repo = _page.value.repo ?: return
        val now = ask(RpcMethods.GitFingerprint, GitFingerprintParams(sessionId = ref.sessionId, repoRoot = repo.root))?.fingerprint
        if (now == null || now != fingerprint) reload()
    }

    /** The fingerprint, the branch and the changes of the repository shown. */
    private suspend fun reload() = loads.withLock {
        val repo = _page.value.repo ?: return@withLock
        fingerprint = ask(RpcMethods.GitFingerprint, GitFingerprintParams(sessionId = ref.sessionId, repoRoot = repo.root))?.fingerprint
        val branch = ask(RpcMethods.GitBranch, GitBranchParams(sessionId = ref.sessionId, repoRoot = repo.root))?.branch
        when (val changes = request(RpcMethods.GitChanges, GitChangesParams(sessionId = ref.sessionId, repoRoot = repo.root))) {
            is ActionResult.Done -> {
                val (staged, unstaged) = GitFile.sections(changes.value)
                if (_page.value.repo != repo) return@withLock
                // An untracked file's content may have changed: it is asked again when opened.
                content.update { held -> held.filterKeys { path -> unstaged.any { it.untracked && it.path == path } } }
                _page.update { it.copy(tree = Loadable.Loaded(GitTree(branch, staged, unstaged, truncated = changes.value.truncated == true))) }
                openKey.value?.let { key -> _page.value.file(key)?.takeIf { it.untracked }?.let(::loadContent) }
            }
            is ActionResult.Failed -> if (_page.value.tree !is Loadable.Loaded) _page.update { it.copy(tree = Loadable.Failed) }
            else -> Unit
        }
    }

    /** [method]'s result, or null when it was not done (nothing to report: the screen shows what it has). */
    private suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> ask(method: RpcMethod<P, R>, params: P): R? =
        (request(method, params) as? ActionResult.Done)?.value

    private fun loadContent(file: GitFile) {
        val repo = _page.value.repo ?: return
        viewModelScope.launch {
            val result = request(RpcMethods.GitContent, GitContentParams(sessionId = ref.sessionId, repoRoot = repo.root, path = file.path, kind = GitContentKind.Working))
            val loaded = when {
                result !is ActionResult.Done -> Loadable.Failed
                result.value.tooLarge == true -> Loadable.Loaded(ReadFile.TooLarge(null))
                else -> Loadable.Loaded(result.value.content?.let(ReadFile.Text::of) ?: ReadFile.Unreadable)
            }
            content.update { it + (file.path to loaded) }
        }
    }

    /** The folder the «all» actions are limited to (no final slash), while the folder filter applies. */
    private fun shownFolder(): String? = _page.value.takeIf { it.filtered }?.scope?.trimEnd('/')

    private fun act(action: GitActionKind, path: String? = null, pathspec: String? = null) {
        val repo = _page.value.repo ?: return
        send(RpcMethods.GitAction, GitActionParams(sessionId = ref.sessionId, repoRoot = repo.root, action = action, path = path, pathspec = pathspec)) { result ->
            report(result)
            // As the iPad: reloaded after every action, whatever came of it.
            reload()
        }
    }

    companion object {
        /** `git.changed` comes in bursts (switching branches touches many files): one check after the last. */
        const val CHECK_DEBOUNCE_MS = 200L

    }
}
