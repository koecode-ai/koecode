// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.git

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.TestFixtures
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.settings.GitScopePrefs
import ai.koecode.koewire.GitActionKind
import ai.koecode.koewire.GitActionParams
import ai.koecode.koewire.GitActionResult
import ai.koecode.koewire.GitBranchResult
import ai.koecode.koewire.GitChangesResult
import ai.koecode.koewire.GitFingerprintResult
import ai.koecode.koewire.GitRepo
import ai.koecode.koewire.GitReposResult
import ai.koecode.koewire.GitWatchResult
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.state.git.GitChangeKind
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/** The git screen's filter by the session's folder: the rule, and the choice remembered per folder. */
@OptIn(ExperimentalCoroutinesApi::class)
class GitScopeTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    // --- The rule ---------------------------------------------------------------------------------------

    @Test
    fun `a subfolder of the repository is a scope, with its final slash`() {
        assertEquals("android/", GitScope.prefix("/code/koecode", "/code/koecode/android"))
        assertEquals("android/app/", GitScope.prefix("/code/koecode/", "/code/koecode/android/app/"))
    }

    @Test
    fun `the repository's root, a folder outside it or no folder is no scope`() {
        assertNull("root: no chip", GitScope.prefix("/code/koecode", "/code/koecode"))
        assertNull(GitScope.prefix("/code/koecode", "/code/koecode/"))
        assertNull("a sibling repository", GitScope.prefix("/code/koecode", "/code/other"))
        assertNull("a name that only starts the same", GitScope.prefix("/code/koecode", "/code/koecode-site/src"))
        assertNull(GitScope.prefix("/code/koecode", null))
    }

    @Test
    fun `a path matches the folder itself and what is under it`() {
        assertTrue(GitScope.matches("android/app/build.gradle.kts", "android/"))
        assertTrue("the folder as a path (a submodule)", GitScope.matches("android", "android/"))
        assertFalse(GitScope.matches("androidx/a.kt", "android/"))
        assertFalse(GitScope.matches("App/a.swift", "android/"))
    }

    @Test
    fun `the filter keeps the folder's changes and shows them relative to it`() {
        val shown = GitScope.filter(TREE, "android/")
        assertEquals(listOf("android/app/A.kt"), shown.staged.map { it.path })
        assertEquals(listOf("android/README.md"), shown.changes.map { it.path })
        assertEquals("app" to "A.kt", shown.staged[0].folder to shown.staged[0].name)
        assertEquals("at the folder's top: the root mark", "", shown.changes[0].folder)
        assertEquals("the key stays the repository's path", "staged:android/app/A.kt", shown.staged[0].key)
        assertEquals(1, GitScope.stagedOutside(TREE, "android/"))
    }

    @Test
    fun `the page filters only while the folder is chosen`() {
        val page = GitPage(tree = Loadable.Loaded(TREE), scope = "android/")
        assertTrue(page.filtered)
        assertEquals(2, page.shown!!.staged.size + page.shown!!.changes.size)
        assertEquals(1, page.stagedOutside)

        val whole = page.copy(wholeRepo = true)
        assertFalse(whole.filtered)
        assertEquals(TREE, whole.shown)
        assertEquals("no warning on the whole repo", 0, whole.stagedOutside)

        val root = GitPage(tree = Loadable.Loaded(TREE))
        assertEquals(TREE, root.shown)
        assertEquals(0, root.stagedOutside)
    }

    // --- The screen -------------------------------------------------------------------------------------

    private val ref = SessionRef("e1", "s1")
    private val repo = GitRepo(name = "koecode", root = "/code/koecode")
    private val calls = FakeEngineCalls().apply {
        answer(RpcMethods.GitRepos, GitReposResult(listOf(repo)))
        answer(RpcMethods.GitWatch, GitWatchResult())
        answer(RpcMethods.GitFingerprint, GitFingerprintResult("f1"))
        answer(RpcMethods.GitBranch, GitBranchResult("main"))
        answer(RpcMethods.GitChanges, CHANGES)
        answer(RpcMethods.GitAction, GitActionResult())
    }

    private fun client(folder: String) = MutableStateFlow(
        ClientState(listOf(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s1").copy(fullPath = folder))))),
    )

    private class Prefs : GitScopePrefs {
        val whole = mutableSetOf<String>()

        override suspend fun gitWholeRepo(folder: String) = folder in whole

        override suspend fun setGitWholeRepo(folder: String, whole: Boolean) {
            if (whole) this.whole += folder else this.whole -= folder
        }
    }

    @Test
    fun `a session in a subfolder shows the folder's changes, and the all actions keep to it`() {
        val viewModel = GitViewModel(client("/code/koecode/android"), calls, ref, Prefs())
        val page = viewModel.page.value
        assertEquals("android/", page.scope)
        assertEquals(listOf("android/app/A.kt"), page.shown!!.staged.map { it.path })
        assertEquals(1, page.stagedOutside)

        viewModel.stageAll()
        assertEquals("android", (calls.calls.last { it.first == "git.action" }.second as GitActionParams).pathspec)
        viewModel.setWholeRepo(true)
        viewModel.unstageAll()
        val params = calls.calls.last { it.first == "git.action" }.second as GitActionParams
        assertEquals(GitActionKind.UnstageAll to null, params.action to params.pathspec)
    }

    @Test
    fun `the choice is remembered per folder`() {
        val prefs = Prefs()
        GitViewModel(client("/code/koecode/android"), calls, ref, prefs).setWholeRepo(true)
        assertEquals(setOf(GitScopePrefs.folder("e1", "/code/koecode/android")), prefs.whole)

        val again = GitViewModel(client("/code/koecode/android"), calls, ref, prefs).page.value
        assertTrue("the same folder: the whole repo again", again.wholeRepo)
        assertFalse(again.filtered)

        val other = GitViewModel(client("/code/koecode/App"), calls, ref, prefs).page.value
        assertTrue("another folder starts on the folder", other.filtered)
    }

    @Test
    fun `a session at the repository's root has no scope`() {
        val page = GitViewModel(client("/code/koecode"), calls, ref, Prefs()).page.value
        assertNull(page.scope)
        assertFalse(page.filtered)
        assertEquals(page.tree.loaded, page.shown)
    }

    private companion object {
        fun file(path: String, staged: Boolean) = GitFile(path, null, GitChangeKind.Modified, staged, emptyList())

        val TREE = GitTree(
            branch = "main",
            staged = listOf(file("android/app/A.kt", staged = true), file("App/B.swift", staged = true)),
            changes = listOf(file("android/README.md", staged = false), file("daemon/main.go", staged = false)),
        )

        val CHANGES = GitChangesResult(
            stagedDiff = "diff --git a/android/app/A.kt b/android/app/A.kt\n--- a/android/app/A.kt\n+++ b/android/app/A.kt\n@@ -1 +1 @@\n-a\n+b\n" +
                "diff --git a/App/B.swift b/App/B.swift\n--- a/App/B.swift\n+++ b/App/B.swift\n@@ -1 +1 @@\n-a\n+b\n",
            unstagedDiff = "",
            untracked = listOf("daemon/new.go"),
        )
    }
}
