// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.terminal

import ai.koecode.android.R
import ai.koecode.testtags.TerminalTestTags
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.inputmethod.InputMethodManager
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import com.termux.terminal.KeyHandler
import com.termux.terminal.RemoteTerminalSession
import com.termux.terminal.TerminalSession
import com.termux.view.TerminalView
import com.termux.view.TerminalViewClient
import kotlin.math.roundToInt

/** The terminal's colours (the iPhone's): background #1a1a1e, text #e5e5e5. */
val TerminalBackground = Color(RemoteTerminalSession.BACKGROUND_COLOR)
val TerminalForeground = Color(RemoteTerminalSession.FOREGROUND_COLOR)

/**
 * A terminal on screen: Termux's [TerminalView] showing [screen], monospaced on
 * the app's colours. A tap opens the link under the finger
 * ([onLink]) or shows the keyboard; a long press
 * hides it (and selects text to copy). With [input], a row of the keys a terminal needs and the system
 * keyboard lacks: Esc, Tab, Ctrl (for the next key) and the arrows. [overlay] is drawn over the terminal's text, above
 * the key row, which it never covers.
 */
@Composable
fun TerminalPane(
    screen: EmulatorScreen,
    input: Boolean,
    onLink: (String) -> Unit,
    modifier: Modifier = Modifier,
    overlay: @Composable BoxScope.() -> Unit = {},
) {
    val keys = remember { TerminalKeys() }
    val link by rememberUpdatedState(onLink)
    val textSize = with(LocalDensity.current) { TEXT_SIZE.toPx() }.roundToInt()
    var view by remember { mutableStateOf<TerminalView?>(null) }

    Column(modifier.background(TerminalBackground)) {
        Box(Modifier.weight(1f).fillMaxWidth()) {
            AndroidView(
                factory = { context ->
                    TerminalView(context, null).apply {
                        setTextSize(textSize)
                        setBackgroundColor(RemoteTerminalSession.BACKGROUND_COLOR)
                        isFocusable = true
                        isFocusableInTouchMode = true
                        // No grey focus overlay once keys (not touch) moved the focus: the background stays #1a1a1e.
                        defaultFocusHighlightEnabled = false
                        setTerminalViewClient(ViewClient(this, keys, screen::pasteImages) { url -> link(url) })
                        attachSession(screen.session)
                        screen.view = this
                        view = this
                    }
                },
                onRelease = { released ->
                    if (screen.view === released) screen.view = null
                    view = null
                },
                modifier = Modifier.fillMaxSize().padding(start = 6.dp).testTag(TerminalTestTags.VIEW),
            )
            overlay()
        }
        // Laid out from the first frame, not once the view exists: the terminal opens at the size it keeps,
        // not 4 rows taller and resized 150 ms later.
        if (input) KeyRow({ view }, keys)
    }
}

/** The row of keys under the terminal; [view] once it exists. */
@Composable
private fun KeyRow(view: () -> TerminalView?, keys: TerminalKeys) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(MaterialTheme.colorScheme.surfaceContainer)
            .horizontalScroll(rememberScrollState())
            .padding(horizontal = 4.dp),
    ) {
        TerminalKey(stringResource(R.string.terminal_key_esc), Modifier.testTag(TerminalTestTags.KEY_ESC)) { keys.press(view, KeyEvent.KEYCODE_ESCAPE) }
        TerminalKey(stringResource(R.string.terminal_key_tab)) { keys.press(view, KeyEvent.KEYCODE_TAB) }
        TerminalKey(stringResource(R.string.terminal_key_ctrl), Modifier.testTag(TerminalTestTags.KEY_CTRL), selected = keys.ctrl) { keys.ctrl = !keys.ctrl }
        ArrowKey(-90f, R.string.terminal_key_left) { keys.press(view, KeyEvent.KEYCODE_DPAD_LEFT) }
        ArrowKey(0f, R.string.terminal_key_up) { keys.press(view, KeyEvent.KEYCODE_DPAD_UP) }
        ArrowKey(180f, R.string.terminal_key_down) { keys.press(view, KeyEvent.KEYCODE_DPAD_DOWN) }
        ArrowKey(90f, R.string.terminal_key_right) { keys.press(view, KeyEvent.KEYCODE_DPAD_RIGHT) }
    }
}

@Composable
private fun TerminalKey(label: String, modifier: Modifier = Modifier, selected: Boolean = false, onClick: () -> Unit) {
    TextButton(
        onClick = onClick,
        contentPadding = KEY_PADDING,
        modifier = modifier.heightIn(min = 40.dp),
    ) {
        Text(
            text = label,
            fontFamily = FontFamily.Monospace,
            fontWeight = if (selected) FontWeight.Bold else FontWeight.Normal,
            color = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
        )
    }
}

/** An arrow: the «up» icon turned [degrees] (not mirrored right to left: a terminal's arrows are fixed). */
@Composable
private fun ArrowKey(degrees: Float, description: Int, onClick: () -> Unit) {
    TextButton(onClick = onClick, contentPadding = KEY_PADDING, modifier = Modifier.heightIn(min = 40.dp)) {
        Icon(
            Icons.Filled.KeyboardArrowUp,
            contentDescription = stringResource(description),
            tint = MaterialTheme.colorScheme.onSurface,
            modifier = Modifier.rotate(degrees),
        )
    }
}

/** The key row's state: Ctrl, held for the next key (from the row or the keyboard). */
private class TerminalKeys {
    var ctrl by mutableStateOf(false)

    /** A key of the row into [view]'s terminal, with Ctrl if it was on. */
    fun press(view: () -> TerminalView?, keyCode: Int) {
        val terminal = view() ?: return
        val modifiers = if (ctrl) KeyHandler.KEYMOD_CTRL else 0
        ctrl = false
        terminal.handleKeyCode(keyCode, modifiers)
    }
}

/** What [TerminalView] asks the app: the keyboard, Ctrl, taps and long presses. */
private class ViewClient(
    private val view: TerminalView,
    private val keys: TerminalKeys,
    private val pasteImages: () -> Boolean,
    private val onLink: (String) -> Unit,
) : TerminalViewClient {
    private val keyboard get() = view.context.getSystemService(InputMethodManager::class.java)

    override fun onSingleTapUp(e: MotionEvent) {
        val url = linkAt(e)
        if (url != null) {
            onLink(url)
            return
        }
        view.requestFocus()
        keyboard?.showSoftInput(view, 0)
    }

    override fun onLongPress(event: MotionEvent): Boolean {
        keyboard?.hideSoftInputFromWindow(view.windowToken, 0)
        // false: the view goes on to select text (to copy it).
        return false
    }

    override fun readControlKey(): Boolean = keys.ctrl

    /**
     * A character went in: Ctrl from the row applied to it, and is off again. Ctrl+V is an agent's own key for the
     * clipboard's image, which it would look for on its computer: this device's goes instead, and the key only without one.
     */
    override fun onCodePoint(codePoint: Int, ctrlDown: Boolean, session: TerminalSession?): Boolean {
        if (keys.ctrl) keys.ctrl = false
        return ctrlDown && codePoint == 'v'.code && pasteImages()
    }

    /** The link (http/https) in the word under [e], if any. */
    private fun linkAt(e: MotionEvent): String? {
        val emulator = view.mEmulator ?: return null
        val (column, row) = view.getColumnAndRow(e, true).let { it[0] to it[1] }
        val word = runCatching { emulator.screen.getWordAtLocation(column, row) }.getOrNull() ?: return null
        return LINK.find(word)?.value?.trimEnd(*LINK_TRAILING)
    }

    override fun onScale(scale: Float): Float = 1f

    override fun shouldBackButtonBeMappedToEscape(): Boolean = false

    // Character input, as Termux does: no suggestions or composing in the keyboard.
    override fun shouldEnforceCharBasedInput(): Boolean = true

    override fun shouldUseCtrlSpaceWorkaround(): Boolean = false

    override fun isTerminalViewSelected(): Boolean = true

    override fun copyModeChanged(copyMode: Boolean) = Unit

    override fun onKeyDown(keyCode: Int, e: KeyEvent?, session: TerminalSession?): Boolean = false

    override fun onKeyUp(keyCode: Int, e: KeyEvent?): Boolean = false

    override fun readAltKey(): Boolean = false

    override fun readShiftKey(): Boolean = false

    override fun readFnKey(): Boolean = false

    override fun onEmulatorSet() = Unit

    override fun logError(tag: String?, message: String?) = Unit

    override fun logWarn(tag: String?, message: String?) = Unit

    override fun logInfo(tag: String?, message: String?) = Unit

    override fun logDebug(tag: String?, message: String?) = Unit

    override fun logVerbose(tag: String?, message: String?) = Unit

    override fun logStackTraceWithMessage(tag: String?, message: String?, e: Exception?) = Unit

    override fun logStackTrace(tag: String?, e: Exception?) = Unit
}

/** The terminal's font size. */
private val TEXT_SIZE = 12.sp

private val KEY_PADDING = PaddingValues(horizontal = 10.dp, vertical = 4.dp)

/** A link in a word of the terminal. */
private val LINK = Regex("""https?://[^\s<>"'`]+""")

/** What ends a sentence after a link rather than belonging to it. */
private val LINK_TRAILING = charArrayOf('.', ',', ';', ':', ')', ']', '}', '>', '!', '?', '\'', '"')
