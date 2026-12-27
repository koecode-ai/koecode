// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.testing.control.pollUntil
import android.view.View
import android.view.ViewGroup
import android.view.inputmethod.InputMethodManager
import androidx.compose.ui.test.junit4.ComposeTestRule
import androidx.test.platform.app.InstrumentationRegistry
import com.termux.view.TerminalView

/**
 * The remote terminal on screen in the UI tests (a process's, an agent's): Termux's TerminalView, outside
 * Compose's semantics, so what it shows is read from its emulator's transcript and what is typed goes as
 * key events, as a keyboard sends them.
 */
class TerminalOnScreen(private val app: FakeHostsRule, private val compose: ComposeTestRule) {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()

    /** [text] as key events into the focused terminal, as a keyboard sends them (Enter as `\n`). */
    fun type(text: String) {
        pollUntil("the terminal focused", UI_TIMEOUT_MS, 100) { view()?.hasFocus() == true }
        instrumentation.sendStringSync(text)
    }

    /** Hides the soft keyboard (it covers the screen's lower part, and the chat bar). */
    fun hideKeyboard() {
        app.activity?.onActivity { activity ->
            val view = activity.window.decorView
            activity.getSystemService(InputMethodManager::class.java)?.hideSoftInputFromWindow(view.windowToken, 0)
        }
        compose.waitForIdle()
    }

    /** Waits until the terminal on screen shows [text] (anywhere in its transcript). */
    fun waitFor(text: String) {
        var shown = ""
        runCatching {
            pollUntil("«$text» in the terminal", UI_TIMEOUT_MS, 100) {
                shown = transcript().orEmpty()
                text in shown
            }
        }.onFailure { throw AssertionError("«$text» not in the terminal, which shows:\n$shown", it) }
    }

    /** What the terminal on screen shows, its scrollback included; null without one. */
    fun transcript(): String? {
        var text: String? = null
        instrumentation.runOnMainSync { text = view()?.mEmulator?.screen?.transcriptText }
        return text
    }

    /** The TerminalView on screen (inside Compose's AndroidView), if any. Main thread only for its state. */
    fun view(): TerminalView? {
        var found: TerminalView? = null
        app.activity?.onActivity { found = find(it.window.decorView) }
        return found
    }

    private fun find(view: View): TerminalView? = when (view) {
        is TerminalView -> view
        is ViewGroup -> (0 until view.childCount).firstNotNullOfOrNull { find(view.getChildAt(it)) }
        else -> null
    }
}
