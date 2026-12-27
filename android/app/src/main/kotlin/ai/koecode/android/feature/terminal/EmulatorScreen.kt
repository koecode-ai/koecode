// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.terminal

import ai.koecode.android.R
import ai.koecode.android.feature.chat.pastedImages
import ai.koecode.android.feature.chat.promptImage
import android.content.ClipData
import android.content.ClipboardManager
import android.os.Build
import android.util.Log
import android.widget.Toast
import com.termux.terminal.RemoteTerminalSession
import com.termux.terminal.TerminalSession
import com.termux.terminal.TerminalSessionClient
import com.termux.view.TerminalView
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * The app's [TerminalScreen]: Termux's emulator through [RemoteTerminalSession]
 * (third_party/termux-terminal/README.md). It belongs to the view model, so the screen survives a
 * rotation; the [TerminalView] showing it attaches itself in [view] while it is on screen.
 */
class EmulatorScreen(private val input: TerminalScreen.Input) : TerminalScreen {
    private val client = Client()

    val session = RemoteTerminalSession(
        INITIAL_COLS,
        INITIAL_ROWS,
        null,
        client,
        object : RemoteTerminalSession.Listener {
            override fun onInput(bytes: ByteArray) = input.typed(bytes)

            override fun onViewSizeChanged(columns: Int, rows: Int) = input.viewMeasured(columns, rows)
        },
    )

    /** The view showing [session], while there is one. */
    var view: TerminalView? = null

    override fun append(bytes: ByteArray) = session.append(bytes)

    override fun clear() = session.clear()

    override fun pin(cols: Int, rows: Int) = session.updateSize(cols, rows)

    override fun followView() = session.followViewSize()

    /** Pastes the clipboard's images, where the terminal takes them; false when it holds none: the paste is its text's. */
    fun pasteImages(): Boolean {
        val context = view?.context?.applicationContext
        if (!input.takesImages || context == null) return false
        val images = context.getSystemService(ClipboardManager::class.java)?.primaryClip?.pastedImages(context).orEmpty()
        if (images.isEmpty()) return false
        input.pasted(images.size) { withContext(Dispatchers.IO) { images.map(context.contentResolver::promptImage) } }
        return true
    }

    /** What the emulator asks of the app: repaint, the clipboard. */
    private inner class Client : TerminalSessionClient {
        override fun onTextChanged(changedSession: TerminalSession) {
            view?.onScreenUpdated()
        }

        /** A selection copied by the user, or a program's OSC 52 ([TerminalCopy]). */
        override fun onCopyTextToClipboard(session: TerminalSession, text: String?) {
            val view = view ?: return
            val copy = TerminalCopy.of(text, view.hasWindowFocus(), Build.VERSION.SDK_INT)
            if (copy == TerminalCopy.Refused) return
            val context = view.context
            context.getSystemService(ClipboardManager::class.java)?.setPrimaryClip(ClipData.newPlainText(null, text)) ?: return
            if (copy == TerminalCopy.CopiedWithNotice) Toast.makeText(context, R.string.terminal_copied, Toast.LENGTH_SHORT).show()
        }

        override fun onPasteTextFromClipboard(session: TerminalSession?) {
            if (pasteImages()) return
            val context = view?.context ?: return
            val text = context.getSystemService(ClipboardManager::class.java)?.primaryClip?.getItemAt(0)?.coerceToText(context)
            if (!text.isNullOrEmpty()) this@EmulatorScreen.session.emulator?.paste(text.toString())
        }

        override fun onTitleChanged(changedSession: TerminalSession) = Unit

        override fun onSessionFinished(finishedSession: TerminalSession) = Unit

        override fun onBell(session: TerminalSession) = Unit

        override fun onColorsChanged(session: TerminalSession) {
            view?.invalidate()
        }

        override fun onTerminalCursorStateChange(state: Boolean) = Unit

        override fun getTerminalCursorStyle(): Int? = null

        override fun logError(tag: String?, message: String?) {
            Log.e(tag ?: TAG, message.orEmpty())
        }

        override fun logWarn(tag: String?, message: String?) {
            Log.w(tag ?: TAG, message.orEmpty())
        }

        override fun logInfo(tag: String?, message: String?) = Unit

        override fun logDebug(tag: String?, message: String?) = Unit

        override fun logVerbose(tag: String?, message: String?) = Unit

        override fun logStackTraceWithMessage(tag: String?, message: String?, e: Exception?) {
            Log.e(tag ?: TAG, message.orEmpty(), e)
        }

        override fun logStackTrace(tag: String?, e: Exception?) {
            Log.e(tag ?: TAG, "", e)
        }
    }

    private companion object {
        const val TAG = "KoeTerminal"

        /** The emulator's size until the view measures itself. */
        const val INITIAL_COLS = 80
        const val INITIAL_ROWS = 24
    }
}
