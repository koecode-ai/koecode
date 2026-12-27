// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.terminal.EmulatorScreen
import ai.koecode.android.feature.terminal.ImagePasteProblem
import ai.koecode.android.feature.terminal.RemoteTerminal
import ai.koecode.android.feature.terminal.TerminalFollower
import ai.koecode.android.feature.terminal.TerminalInput
import ai.koecode.koewire.PromptImage
import ai.koecode.state.ClientState
import ai.koecode.state.terminals.TerminalFeed
import ai.koecode.state.terminals.TerminalFrame
import ai.koecode.state.terminals.TerminalKey
import ai.koecode.testtags.RemoteTerminalTestTags
import ai.koecode.ui.theme.KoeCodeTheme
import android.content.ClipData
import android.content.ClipboardManager
import android.graphics.Bitmap
import android.view.KeyCharacterMap
import android.view.KeyEvent
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.core.content.FileProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.receiveAsFlow
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Ctrl+V in the agent's terminal with the system's clipboard and view: an image goes to the engine, anything else is the key. */
@RunWith(AndroidJUnit4::class)
class TerminalImagePasteTest {

    @get:Rule
    val compose = createComposeRule()

    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val clipboard = context.getSystemService(ClipboardManager::class.java)
    private val scope = MainScope()
    private val typed = mutableListOf<Byte>()
    private val pasted = mutableListOf<List<PromptImage>>()
    private val answer = CompletableDeferred<ImagePasteProblem?>()
    private var dark by mutableStateOf(false)

    @After
    fun end() {
        scope.cancel()
        instrumentation.runOnMainSync { clipboard.clearPrimaryClip() }
        picture().delete()
    }

    @Test
    fun ctrlVPastesTheClipboardsImageAndHoldsTheKeysUntilItArrives() {
        val terminal = show()
        copy(ClipData.newUri(context.contentResolver, "image", imageUri()))

        press(terminal, KeyEvent.KEYCODE_V, KeyEvent.META_CTRL_ON or KeyEvent.META_CTRL_LEFT_ON)
        press(terminal, KeyEvent.KEYCODE_A)
        compose.waitUntil(5_000) { pasted.isNotEmpty() }
        compose.waitUntil(5_000) { compose.onAllNodesWithTag(RemoteTerminalTestTags.PASTING).fetchSemanticsNodes().isNotEmpty() }
        assertEquals("the image, as the engine takes it", 1, pasted.single().size)
        assertEquals(emptyList<Byte>(), typed)
        capture("pasting")

        answer.complete(null)
        compose.waitUntil(5_000) { typed.isNotEmpty() }
        assertEquals(listOf('a'.code.toByte()), typed)
    }

    @Test
    fun ctrlVIsTheKeyWithTextOnTheClipboard() {
        val terminal = show()
        copy(ClipData.newPlainText("text", "some text"))

        press(terminal, KeyEvent.KEYCODE_V, KeyEvent.META_CTRL_ON or KeyEvent.META_CTRL_LEFT_ON)
        compose.waitForIdle()

        assertEquals(listOf(0x16.toByte()), typed)
        assertEquals(emptyList<List<PromptImage>>(), pasted)
    }

    private fun show(): TerminalFollower<EmulatorScreen> {
        val feed = Feed()
        val input = TerminalInput(scope, write = feed::type, onProblem = {})
        lateinit var terminal: TerminalFollower<EmulatorScreen>
        instrumentation.runOnMainSync {
            terminal = TerminalFollower(
                scope = scope,
                client = MutableStateFlow(ClientState()),
                engineId = "engine",
                screenOf = ::EmulatorScreen,
                subscribe = { _, _, _ -> feed },
                input = input,
                pasteImages = { _, load ->
                    input.pasteImages {
                        pasted += load()
                        answer.await()
                    }
                },
            )
        }
        compose.setContent {
            KoeCodeTheme(darkTheme = dark) { RemoteTerminal(terminal, onLeave = {}, modifier = Modifier.fillMaxSize()) }
        }
        compose.waitUntil(5_000) { terminal.state.value.ready }
        return terminal
    }

    private fun picture() = File(context.cacheDir, "viewer/pasted.png")

    private fun imageUri() = picture().let { file ->
        file.parentFile!!.mkdirs()
        file.outputStream().use { Bitmap.createBitmap(40, 40, Bitmap.Config.ARGB_8888).compress(Bitmap.CompressFormat.PNG, 100, it) }
        FileProvider.getUriForFile(context, "${context.packageName}.viewer", file)
    }

    private fun copy(clip: ClipData) = instrumentation.runOnMainSync { clipboard.setPrimaryClip(clip) }

    /** The key, given to the terminal's view as the system gives a keyboard's. */
    private fun press(terminal: TerminalFollower<EmulatorScreen>, code: Int, meta: Int = 0) = instrumentation.runOnMainSync {
        val view = terminal.screen.view!!
        for (action in listOf(KeyEvent.ACTION_DOWN, KeyEvent.ACTION_UP)) {
            view.dispatchKeyEvent(KeyEvent(0, 0, action, code, 0, meta, KeyCharacterMap.VIRTUAL_KEYBOARD, 0))
        }
    }

    /** Writes the screen, light and dark, in the folder `koecodeScreenshots` names; nothing without it. */
    private fun capture(name: String) {
        val folder = InstrumentationRegistry.getArguments().getString("koecodeScreenshots") ?: return
        for (theme in listOf(false, true)) {
            dark = theme
            compose.waitForIdle()
            val file = File(context.getExternalFilesDir(null), "$folder/terminal-image-$name-${if (theme) "dark" else "light"}.png")
            file.parentFile!!.mkdirs()
            file.outputStream().use { instrumentation.uiAutomation.takeScreenshot().compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
    }

    private inner class Feed : TerminalFeed {
        private val sent = Channel<TerminalFrame>(Channel.UNLIMITED).apply { trySend(TerminalFrame.Output("$ ".toByteArray())) }
        override val key = TerminalKey("session", TerminalKey.AGENT)
        override val frames = sent.receiveAsFlow()

        override fun type(bytes: ByteArray) {
            typed += bytes.toList()
        }

        override fun resize(cols: Int, rows: Int) = Unit
        override fun drive(cols: Int, rows: Int) = Unit
        override fun close() = Unit
    }
}
