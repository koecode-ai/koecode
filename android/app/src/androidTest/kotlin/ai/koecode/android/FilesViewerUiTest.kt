// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.feature.files.ViewerCopies
import ai.koecode.testing.control.pollUntil
import ai.koecode.testtags.FilesTestTags
import android.accessibilityservice.AccessibilityService
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.runner.lifecycle.ActivityLifecycleMonitorRegistry
import androidx.test.runner.lifecycle.Stage
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The files' viewer on the emulator, against the fake KoeWire engine playing «demo», which serves `files.read_range`
 * (testing/fake-engine FakeFiles) and has the viewer's files in assets/ (FakeDomain.DEMO_OTHER_FILES): a PDF of
 * three pages, an image over `files.read`'s 10 MB, a video, an audio and a Word document for «Abrir con…». Each
 * is downloaded into a copy in the app's cache (cache/viewer), and leaving the viewer deletes it.
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class FilesViewerUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose, VIEWER_TIMEOUT_MS)

    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val graph = context.appGraph
    private val copies = File(context.cacheDir, ViewerCopies.FOLDER)

    private fun tap(name: String) = ui.tap(FilesTestTags.row(name))

    /** The viewer's copies there are now. */
    private fun copiesThere(): List<File> = copies.walkTopDown().filter { it.isFile }.toList()

    /** One of the app's activities is in front (no chooser over it). */
    private fun appResumed(): Boolean {
        var resumed = false
        instrumentation.runOnMainSync {
            resumed = ActivityLifecycleMonitorRegistry.getInstance().getActivitiesInStage(Stage.RESUMED).isNotEmpty()
        }
        return resumed
    }

    /**
     * The copy goes when the viewer's screen leaves the back stack, at the end of its exit transition: the wait
     * advances the test's frame clock (compose.waitUntil), which a plain poll would leave stopped.
     */
    private fun noCopyLeft() = compose.waitUntil(VIEWER_TIMEOUT_MS) { copiesThere().isEmpty() }

    @Test
    fun aPdfALargeImageAndAWordDocumentOpenFromTheirCopies() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        ui.openPlace(ProjectPlace.Files)
        ui.waitForTag(FilesTestTags.LIST)
        tap("assets")

        // The PDF: its pages, one under the other, from the copy downloaded by ranges.
        tap("manual.pdf")
        ui.waitForTag(FilesTestTags.PDF)
        ui.waitForTag(FilesTestTags.pdfPage(0))
        assertEquals("one copy while the PDF is open", 1, copiesThere().size)
        app.back()
        noCopyLeft()

        // The image over 10 MB: downloaded, decoded fitted, with its real size.
        tap("plano.bmp")
        ui.waitForTag(FilesTestTags.IMAGE)
        ui.waitFor(hasTestTag(FilesTestTags.IMAGE_INFO) and hasText("2400 × 1600 px", substring = true))
        app.back()
        noCopyLeft()

        // The video and the audio: played from their copies with the system's player, released on leaving.
        tap("demo.mp4")
        ui.waitForTag(FilesTestTags.VIDEO)
        assertEquals("one copy while the video is open", 1, copiesThere().size)
        app.back()
        noCopyLeft()
        tap("voz.m4a")
        ui.waitForTag(FilesTestTags.AUDIO)
        assertEquals("one copy while the audio is open", 1, copiesThere().size)
        app.back()
        noCopyLeft()

        // A Word document is not shown inside: «Abrir con…» downloads it and hands it to the system (the chooser,
        // or the message that no app opens it). Its copy is the whole file: the download writes a partial file and
        // gives it the document's name only when it is complete.
        tap("informe.docx")
        ui.waitForTag(FilesTestTags.PLACEHOLDER)
        ui.tap(FilesTestTags.OPEN_WITH)
        pollUntil("the document's copy", VIEWER_TIMEOUT_MS, 200) { copiesThere().singleOrNull()?.name == "informe.docx" }
        assertTrue("the whole document", copiesThere().single().length() > 0)
        val noApp = context.getString(R.string.files_open_with_none)
        var chooser = false
        pollUntil("the chooser or the message that no app opens it", VIEWER_TIMEOUT_MS, 200) {
            chooser = !appResumed()
            chooser || compose.onAllNodes(hasText(noApp, substring = true)).fetchSemanticsNodes().isNotEmpty()
        }
        if (chooser) {
            // The system's chooser over the app goes with a back; the copy stays while the viewer is open.
            instrumentation.uiAutomation.performGlobalAction(AccessibilityService.GLOBAL_ACTION_BACK)
            pollUntil("the app back from the chooser", VIEWER_TIMEOUT_MS, 200) { appResumed() }
            assertEquals(1, copiesThere().size)
        }
        app.back()
        noCopyLeft()
    }

    private companion object {
        /** Downloads of several megabytes through the emulator's network. */
        const val VIEWER_TIMEOUT_MS = 60_000L

        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
