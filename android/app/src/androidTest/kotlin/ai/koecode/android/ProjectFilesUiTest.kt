// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.testing.control.pollUntil
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.FilesTestTags
import android.content.ClipboardManager
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.performTouchInput
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The session's folder on the emulator, against the fake KoeWire engine playing
 * «demo» (its folder: the repository of testing/fake-engine FakeDomain.DEMO_FILES plus DEMO_OTHER_FILES).
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class ProjectFilesUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)

    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val graph = context.appGraph

    private fun tap(name: String) = ui.tap(FilesTestTags.row(name))

    @Test
    fun theFolderOpensFoldersTextAndImagesAndCopiesAPath() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        val root = graph.client.state.value.session(koecode)!!.fullPath
        ui.openPlace(ProjectPlace.Files)

        // The session's folder: its folders, then its files (the deleted docs/old.md is not there).
        ui.waitForTag(FilesTestTags.LIST)
        listOf("app", "assets", "LICENSE", "notas.txt", "README.md").forEach { ui.waitForTag(FilesTestTags.row(it)) }

        // Down two folders to a text file, shown by lines.
        tap("app")
        tap("src")
        tap("Main.kt")
        ui.waitForTag(FilesTestTags.TEXT)
        ui.waitFor(hasText("fun step6() = 60"))
        repeat(3) { app.back() }

        // The image, fitted, with its size.
        tap("assets")
        tap("logo.png")
        ui.waitForTag(FilesTestTags.IMAGE)
        ui.waitFor(hasTestTag(FilesTestTags.IMAGE_INFO) and hasText("48 × 32 px", substring = true))
        app.back()

        // A binary file is not shown.
        tap("voz.bin")
        ui.waitForTag(FilesTestTags.PLACEHOLDER)
        app.back()

        // A long press copies the whole path.
        ui.waitForTag(FilesTestTags.row("voz.bin"))
        compose.onNode(hasTestTag(FilesTestTags.row("voz.bin"))).performTouchInput { longClick() }
        ui.tap(FilesTestTags.COPY_PATH)
        ui.waitUntilGone(hasTestTag(FilesTestTags.COPY_PATH))
        var copied: CharSequence? = null
        pollUntil("the path in the clipboard", UI_TIMEOUT_MS, 200) {
            instrumentation.runOnMainSync {
                copied = context.getSystemService(ClipboardManager::class.java).primaryClip?.getItemAt(0)?.text
            }
            copied == "$root/assets/voz.bin"
        }
        assertEquals("$root/assets/voz.bin", copied)
    }

    private companion object {
        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
