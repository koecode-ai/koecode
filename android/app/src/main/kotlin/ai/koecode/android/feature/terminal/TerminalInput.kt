// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.terminal

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/**
 * What the user types and pastes in one terminal, in the order they did it: images take a while to reach the engine, so
 * what comes behind them waits, more images included. It belongs to the terminal, not to a screen of it: images go on in
 * [scope] when the screen leaves, and what was typed behind them still arrives. Main thread only.
 *
 * When images fail, [onProblem] says why and nothing behind them goes: an Enter would send the message without them.
 */
class TerminalInput(
    private val scope: CoroutineScope,
    /** Types in the terminal, whether or not a screen follows it. */
    private val write: (ByteArray) -> Unit,
    private val onProblem: (ImagePasteProblem) -> Unit,
) {
    private val waiting = ArrayDeque<suspend () -> ImagePasteProblem?>()

    private val _pastingImages = MutableStateFlow(false)

    /** Images are on their way to the terminal. */
    val pastingImages: StateFlow<Boolean> = _pastingImages.asStateFlow()

    fun type(bytes: ByteArray) {
        if (!_pastingImages.value) {
            write(bytes)
            return
        }
        waiting += {
            write(bytes)
            null
        }
    }

    /**
     * The terminal opened on another device: nothing that waits goes. Images already on their way bring the terminal back
     * when they arrive, so looking where it is open before each paste is not enough.
     */
    fun openedElsewhere() = waiting.clear()

    /** The user pasted images: [send] takes them to the terminal when their turn comes, and says what went wrong. */
    fun pasteImages(send: suspend () -> ImagePasteProblem?) {
        waiting += send
        if (_pastingImages.value) return
        _pastingImages.value = true
        scope.launch {
            try {
                while (waiting.isNotEmpty()) {
                    val problem = waiting.removeFirst()() ?: continue
                    waiting.clear()
                    onProblem(problem)
                }
            } finally {
                waiting.clear()
                _pastingImages.value = false
            }
        }
    }
}
