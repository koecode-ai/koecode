// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.state.SessionRef
import kotlinx.coroutines.Deferred

/**
 * What the chat bar asks of voice mode ([VoiceCoordinator] in the app, a fake in the tests). Every action
 * can be called from any thread.
 */
interface VoiceModeControls {
    /** Turns voice on for [ref] (the wave button). The microphone permission is asked before. */
    fun activate(ref: SessionRef)

    /** Turns voice off («Terminar»). */
    fun deactivate()

    fun toggleMicMute()

    fun toggleSpeakerMute()

    /** Skips the reply being read. */
    fun skip()

    /** Cancels what the agent is doing. */
    fun cancel()

    /**
     * The answer to [ref]'s prompt [requestId] was tapped on its card (it already went), [granted] or not. If the
     * engine did not take it ([taken]), the prompt is asked again.
     */
    fun permissionTapped(ref: SessionRef, requestId: String, granted: Boolean, taken: Deferred<Boolean>)

    /** An option of [ref]'s question card [requestId] was tapped (the answer already went), part [questionIndex]; [taken] as above. */
    fun questionTapped(ref: SessionRef, requestId: String, questionIndex: Long, taken: Deferred<Boolean>)

    /** The error shown was seen. */
    fun dismissError()
}
