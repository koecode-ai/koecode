// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.GitTestTags
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The session's repository on the emulator, against the fake KoeWire engine playing
 * «demo» (its repository: testing/fake-engine FakeDomain.DEMO_FILES).
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class ProjectGitUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)

    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val graph = context.appGraph

    @Test
    fun theRepositoryShowsItsChangesStagesDiffsDiscardsAndCommits() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        ui.openPlace(ProjectPlace.Git)

        // The demo's changes: README staged; Main.kt, old.md and notas.txt not.
        ui.waitForTag(GitTestTags.LIST)
        ui.waitFor(hasText("main"))
        listOf("staged:README.md", "changes:app/src/Main.kt", "changes:docs/old.md", "changes:notas.txt").forEach { ui.waitForTag(GitTestTags.row(it)) }

        // A file's diff, inline, and back to the list.
        compose.onNode(hasTestTag(GitTestTags.row("changes:app/src/Main.kt"))).performClick()
        ui.waitForTag(GitTestTags.DIFF)
        ui.waitFor(hasText("+fun step6() = 60"))
        ui.waitFor(hasText("-fun step6() = 6"))
        app.back()
        ui.waitForTag(GitTestTags.LIST)

        // Staging the untracked file moves it to «Preparados».
        compose.onNode(hasTestTag(GitTestTags.stage("changes:notas.txt"))).performClick()
        ui.waitForTag(GitTestTags.row("staged:notas.txt"))
        ui.waitUntilGone(hasTestTag(GitTestTags.row("changes:notas.txt")))

        // Discarding asks first; confirmed, the deleted file comes back and leaves the list.
        compose.onNode(hasTestTag(GitTestTags.discard("changes:docs/old.md"))).performClick()
        ui.waitForTag(GitTestTags.CONFIRM)
        compose.onNode(hasText(context.getString(R.string.git_discard_changes)) and hasAnyAncestor(hasTestTag(GitTestTags.CONFIRM))).performClick()
        ui.waitUntilGone(hasTestTag(GitTestTags.row("changes:docs/old.md")))

        // A commit takes what is staged: «Preparados» empties, Main.kt is still changed.
        compose.onNode(hasTestTag(GitTestTags.MESSAGE)).performTextInput("Demo desde Android")
        compose.onNode(hasTestTag(GitTestTags.COMMIT)).performClick()
        ui.waitUntilGone(hasTestTag(GitTestTags.row("staged:README.md")))
        ui.waitUntilGone(hasTestTag(GitTestTags.COMMIT))
        ui.waitForTag(GitTestTags.row("changes:app/src/Main.kt"))
    }

    private companion object {
        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
