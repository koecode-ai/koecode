// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.terminal

import ai.koecode.koewire.PromptImage

/**
 * What a terminal's view model paints on: the emulator of the screen
 * ([EmulatorScreen], Termux's, in the app; a recording in the tests). Main thread only.
 */
interface TerminalScreen {
    /** The engine's output, in order. */
    fun append(bytes: ByteArray)

    /** Wipes the screen and the scrollback: the engine is about to send its whole buffer again. */
    fun clear()

    /**
     * Paints at [cols]×[rows] whatever the view's size (another device drives, until the user touches or types
     * in it): sideways scroll if wider.
     */
    fun pin(cols: Int, rows: Int)

    /** Takes the view's size again, now and when it changes (this device drives). */
    fun followView()

    /** What the screen tells its view model. */
    interface Input {
        /** The view's size in cells, each time it measures a different one. */
        fun viewMeasured(cols: Int, rows: Int)

        /**
         * Bytes for the remote terminal: what the user typed or pasted, or the emulator's own answer to a
         * query in the output (DSR, DA), which arrives while [append] runs.
         */
        fun typed(bytes: ByteArray)

        /** Whether the terminal takes images ([pasted]): a session's, whose programs cannot read this device's clipboard. */
        val takesImages: Boolean

        /** The user pasted [count] images, which [load] reads. */
        fun pasted(count: Int, load: suspend () -> List<PromptImage>)
    }
}
