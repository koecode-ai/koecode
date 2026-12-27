// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.terminal

import android.os.Build

/**
 * What a terminal may do with the device's clipboard, as the usual terminals do (kitty, Alacritty, WezTerm, Windows
 * Terminal): a program on the engine may write it (OSC 52, how vim, tmux or an agent copy through a remote shell),
 * never read it (the emulator has no OSC 52 query), and Termux's emulator caps the sequence at 8192 characters.
 * Proportionate to a phone, where the clipboard is the user's across apps:
 * - only while the terminal is on screen and its window has the focus: output that arrives in the background, or
 *   under a dialog, never replaces what the user copied elsewhere;
 * - never silently: Android 13 and later show their own notice of every copy, and on Android 12 and 12L the app
 *   says it ([CopiedWithNotice], Android's guidance for copy feedback).
 * The user's own copy of a selection goes the same way.
 */
enum class TerminalCopy {
    Refused,
    Copied,
    CopiedWithNotice,
    ;

    companion object {
        /** What becomes of [text] copied by a terminal whose window has the focus ([focused]) on Android [sdk]. */
        fun of(text: String?, focused: Boolean, sdk: Int): TerminalCopy = when {
            text.isNullOrEmpty() || !focused -> Refused
            sdk <= Build.VERSION_CODES.S_V2 -> CopiedWithNotice
            else -> Copied
        }
    }
}
