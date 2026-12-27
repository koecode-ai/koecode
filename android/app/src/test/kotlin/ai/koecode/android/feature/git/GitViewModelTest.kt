// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.git

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.EngineRefusal
import ai.koecode.android.held
import ai.koecode.connection.CallException
import ai.koecode.connection.SessionEvent
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.ReadFile
import ai.koecode.koewire.Frame
import ai.koecode.koewire.GitActionKind
import ai.koecode.koewire.GitActionParams
import ai.koecode.koewire.GitActionResult
import ai.koecode.koewire.GitBranchResult
import ai.koecode.koewire.GitChanged
import ai.koecode.koewire.GitChangesResult
import ai.koecode.koewire.GitCommitParams
import ai.koecode.koewire.GitCommitResult
import ai.koecode.koewire.GitContentResult
import ai.koecode.koewire.GitFingerprintResult
import ai.koecode.koewire.GitRepo
import ai.koecode.koewire.GitReposResult
import ai.koecode.koewire.GitUnwatchParams
import ai.koecode.koewire.GitUnwatchResult
import ai.koecode.koewire.GitWatchParams
import ai.koecode.koewire.GitWatchResult
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Text
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.SessionRef
import ai.koecode.state.git.GitChangeKind
import androidx.lifecycle.ViewModelStore
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.launchIn
import kotlinx.coroutines.flow.onEach
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** The git screen's loading, watching, actions, commit and open file. */
@OptIn(ExperimentalCoroutinesApi::class)
class GitViewModelTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private val ref = SessionRef("e1", "s1")
    private val repo = GitRepo(name = "koecode", root = "/code/koecode")
    private val calls = FakeEngineCalls().apply {
        answer(RpcMethods.GitRepos, GitReposResult(listOf(repo)))
        answer(RpcMethods.GitWatch, GitWatchResult())
        answer(RpcMethods.GitUnwatch, GitUnwatchResult())
        answer(RpcMethods.GitFingerprint, GitFingerprintResult("f1"))
        answer(RpcMethods.GitBranch, GitBranchResult("main"))
        answer(RpcMethods.GitChanges, CHANGES)
        answer(RpcMethods.GitAction, GitActionResult())
    }

    private fun client(status: EngineStatus = EngineStatus.Connected) = ClientState(
        listOf(TestFixtures.engine("e1", status = status, sessions = listOf(TestFixtures.session("s1")))),
    )

    private fun changed(root: String = repo.root, sessionId: String = "s1") = SessionEvent.Event(Frame(GitChanged(sessionId = sessionId, repoRoot = root), 1))

    @Test
    fun `it watches the first repository and shows its branch, staged changes and the rest`() {
        val viewModel = GitViewModel(MutableStateFlow(client()), calls, ref)
        val page = viewModel.page.value
        assertEquals(listOf("git.repos", "git.watch", "git.fingerprint", "git.branch", "git.changes"), calls.names())
        assertEquals(GitWatchParams(sessionId = "s1", repoRoot = repo.root), calls.calls[1].second)
        val tree = page.tree.loaded!!
        assertEquals("main", tree.branch)
        assertTrue(page.canEdit)
        assertEquals(listOf("README.md"), page.tree.loaded!!.staged.map { it.path })
        assertEquals(
            "unstaged first, then untracked",
            listOf("a.go" to GitChangeKind.Modified, "nuevo.txt" to GitChangeKind.Untracked),
            page.tree.loaded!!.changes.map { it.path to it.kind },
        )
        assertEquals("" to "README.md", page.tree.loaded!!.staged[0].folder to page.tree.loaded!!.staged[0].name)
    }

    @Test
    fun `no repository, or none answered, offers to retry`() {
        calls.answer(RpcMethods.GitRepos, GitReposResult(emptyList()))
        val viewModel = GitViewModel(MutableStateFlow(client()), calls, ref)
        assertEquals(Loadable.Failed, viewModel.page.value.tree)
        assertEquals(listOf("git.repos"), calls.names())

        calls.answer(RpcMethods.GitRepos, GitReposResult(listOf(repo)))
        viewModel.retry()
        assertTrue(viewModel.page.value.tree is Loadable.Loaded)
    }

    @Test
    fun `an engine that is away is not asked`() {
        val viewModel = GitViewModel(MutableStateFlow(client(status = EngineStatus.Disconnected)), calls, ref)
        assertEquals(emptyList<String>(), calls.names())
        assertFalse(viewModel.page.value.canEdit)
    }

    @Test
    fun `git changed checks the fingerprint after a pause and reloads only when it moved`() = runTest(dispatcher) {
        GitViewModel(MutableStateFlow(client()), calls, ref)
        calls.calls.clear()

        calls.events.emit(changed(root = "/other"))
        calls.events.emit(changed(sessionId = "s2"))
        advanceTimeBy(GitViewModel.CHECK_DEBOUNCE_MS + 1)
        assertEquals("another repository's or session's: nothing", emptyList<String>(), calls.names())

        repeat(3) { calls.events.emit(changed()) }
        advanceTimeBy(GitViewModel.CHECK_DEBOUNCE_MS + 1)
        assertEquals("a burst, one check; same fingerprint", listOf("git.fingerprint"), calls.names())

        calls.calls.clear()
        calls.answer(RpcMethods.GitFingerprint, GitFingerprintResult("f2"))
        calls.events.emit(SessionEvent.Resynced(lastSeq = 9, replayed = 0, gap = true))
        advanceTimeBy(GitViewModel.CHECK_DEBOUNCE_MS + 1)
        assertEquals(listOf("git.fingerprint", "git.fingerprint", "git.branch", "git.changes"), calls.names())
    }

    @Test
    fun `each action is its git action, then a reload, and a failure is reported`() = runTest(dispatcher) {
        val viewModel = GitViewModel(MutableStateFlow(client()), calls, ref)
        val page = viewModel.page.value
        calls.calls.clear()
        fun action(kind: GitActionKind, path: String? = null) = GitActionParams(sessionId = "s1", repoRoot = repo.root, action = kind, path = path)

        viewModel.unstage(page.tree.loaded!!.staged[0])
        viewModel.stage(page.tree.loaded!!.changes[0])
        viewModel.discard(page.tree.loaded!!.changes[0])
        viewModel.discard(page.tree.loaded!!.changes[1])
        viewModel.stageAll()
        viewModel.unstageAll()
        viewModel.discardAll()
        assertEquals(
            listOf(
                action(GitActionKind.Unstage, "README.md"),
                action(GitActionKind.Stage, "a.go"),
                action(GitActionKind.Discard, "a.go"),
                action(GitActionKind.RemoveUntracked, "nuevo.txt"),
                action(GitActionKind.StageAll),
                action(GitActionKind.UnstageAll),
                action(GitActionKind.DiscardAll),
            ),
            calls.calls.filter { it.first == "git.action" }.map { it.second },
        )
        assertEquals(7, calls.names().count { it == "git.changes" })

        val problems = mutableListOf<ActionProblem>()
        viewModel.problems.onEach { problems += it }.launchIn(backgroundScope)
        calls.answers[RpcMethods.GitAction.name] = { ActionResult.Failed(CallException.Remote("git.action", RpcError(RpcErrorCode.Conflict, "locked"))) }
        viewModel.stageAll()
        assertEquals("the engine's reason, in the snackbar", listOf(ActionProblem.Failed(EngineRefusal.Message("locked"))), problems)
    }

    @Test
    fun `a commit needs something staged and a message, empties it when done and shows git's error`() = runTest(dispatcher) {
        val viewModel = GitViewModel(MutableStateFlow(client()), calls, ref)
        assertFalse(viewModel.canCommit(viewModel.page.value, "  "))
        viewModel.commit()
        assertTrue("no message: not sent", calls.names().none { it == "git.commit" })

        calls.answers[RpcMethods.GitCommit.name] = { ActionResult.Failed(CallException.Remote("git.commit", RpcError(RpcErrorCode.Conflict, "nothing to commit"))) }
        viewModel.setMessage("  Arreglo  ")
        viewModel.commit()
        assertEquals(GitCommitParams(sessionId = "s1", repoRoot = repo.root, message = "Arreglo"), calls.calls.last { it.first == "git.commit" }.second)
        assertEquals(EngineRefusal.Message("nothing to commit"), viewModel.commitError.value)
        assertEquals("  Arreglo  ", viewModel.message.value)
        viewModel.setMessage("Arreglo")
        assertNull("an edit clears it", viewModel.commitError.value)

        // With a detail: the detail (shown translated), not the message.
        val detail = Text(code = "project_not_found", args = mapOf("project" to KoeValue.Str("api")), text = "Project api does not exist")
        calls.answers[RpcMethods.GitCommit.name] = {
            ActionResult.Failed(CallException.Remote("git.commit", RpcError(RpcErrorCode.NotFound, "not_found", detail = detail)))
        }
        viewModel.commit()
        assertEquals(EngineRefusal.Detail(detail), viewModel.commitError.value)
        viewModel.setMessage("Arreglo")

        // A refusal that says nothing (no detail, a blank message): no empty error, the failure is reported.
        val problems = mutableListOf<ActionProblem>()
        viewModel.problems.onEach { problems += it }.launchIn(backgroundScope)
        calls.answers[RpcMethods.GitCommit.name] = { ActionResult.Failed(CallException.Remote("git.commit", RpcError(RpcErrorCode.Internal, " "))) }
        viewModel.commit()
        assertNull(viewModel.commitError.value)
        assertEquals(listOf(ActionProblem.Failed()), problems)

        calls.answer(RpcMethods.GitCommit, GitCommitResult("abc123"))
        calls.calls.clear()
        viewModel.commit()
        assertEquals("", viewModel.message.value)
        assertEquals(listOf("git.commit", "git.fingerprint", "git.branch", "git.changes"), calls.names())
    }

    @Test
    fun `an untracked file opens whole from its content, a tracked one from its diff, and a file gone closes`() {
        val viewModel = GitViewModel(MutableStateFlow(client()), calls, ref)
        val page = viewModel.page.value
        calls.answer(RpcMethods.GitContent, GitContentResult(content = "uno\ndos\n"))

        viewModel.openFile(page.tree.loaded!!.changes[1])
        val untracked = viewModel.open.value!!
        assertEquals(Loadable.Loaded(ReadFile.Text(listOf("uno", "dos"), 3)), untracked.content)
        assertEquals(listOf("+uno", "+dos"), untracked.hunks.single().lines)
        assertTrue(untracked.isNew)
        assertEquals(2 to 0, untracked.additions to untracked.deletions)

        viewModel.openFile(page.tree.loaded!!.changes[0])
        assertNull(viewModel.open.value?.content)
        assertEquals(1 to 1, viewModel.open.value?.let { it.additions to it.deletions })

        calls.answers[RpcMethods.GitContent.name] = { ActionResult.Done(GitContentResult(tooLarge = true)) }
        viewModel.openFile(page.tree.loaded!!.changes[1])
        assertEquals("loaded once while it is unchanged", Loadable.Loaded(ReadFile.Text(listOf("uno", "dos"), 3)), viewModel.open.value?.content)

        calls.answer(RpcMethods.GitChanges, GitChangesResult(stagedDiff = "", unstagedDiff = "", untracked = emptyList()))
        viewModel.stageAll()
        assertNull(viewModel.open.value)
        assertTrue(viewModel.page.value.tree.loaded!!.clean)
    }

    @Test
    fun `it watches again after a reconnection and unwatches when it goes`() {
        val state = MutableStateFlow(client())
        val store = ViewModelStore()
        store.held { GitViewModel(state, calls, ref) }
        state.value = client(status = EngineStatus.Reconnecting)
        state.value = client()
        assertEquals(2, calls.names().count { it == "git.watch" })

        store.clear()
        assertEquals(listOf("git.unwatch" to GitUnwatchParams(sessionId = "s1", repoRoot = repo.root)), calls.posted)
    }

    private companion object {
        val CHANGES = GitChangesResult(
            stagedDiff = "diff --git a/README.md b/README.md\n--- a/README.md\n+++ b/README.md\n@@ -1 +1,2 @@\n # KoeCode\n+Voz.\n",
            unstagedDiff = "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,1 +1,1 @@\n-a\n+b\n",
            untracked = listOf("nuevo.txt"),
        )
    }
}
