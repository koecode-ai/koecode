// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.koewire.VoiceOptions
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientDispatcher
import ai.koecode.state.PermissionDecision
import ai.koecode.state.SessionRef

/** What voice mode asks of the sessions: [ClientDispatcher] in the app, a fake in the tests. */
interface VoiceAgent {
    /** Sends the dictated [text] with [voice] (`session.send {voice}`); its `message_id`, or null when nothing was sent. */
    fun send(ref: SessionRef, text: String, voice: VoiceOptions): String?

    fun hasDraftNotice(ref: SessionRef): Boolean = false

    suspend fun dictate(ref: SessionRef, text: String, voice: VoiceOptions): String? = send(ref, text, voice)

    /** Leaves the dictated [text] in [ref]'s text field, after what is there. */
    suspend fun keepDictation(ref: SessionRef, text: String)

    suspend fun answerPermission(ref: SessionRef, requestId: String, decision: PermissionDecision): ActionResult<Unit>

    suspend fun answerQuestion(ref: SessionRef, requestId: String, questionIndex: Long, optionIndex: Long): ActionResult<Unit>

    suspend fun cancel(ref: SessionRef): ActionResult<Unit>

    /** Keeps the chats of [refs] live with no screen showing them ([ClientDispatcher.keepWatched]). */
    suspend fun keepWatched(refs: Set<SessionRef>)

    companion object {
        fun of(dispatcher: ClientDispatcher, pictures: ai.koecode.android.feature.chat.PictureStore? = null): VoiceAgent = object : VoiceAgent {
            override fun send(ref: SessionRef, text: String, voice: VoiceOptions) = dispatcher.send(ref, text, voice)
            override fun hasDraftNotice(ref: SessionRef) = pictures?.existing(ref)?.error?.let { it != 0 } == true
            override suspend fun dictate(ref: SessionRef, text: String, voice: VoiceOptions): String? =
                kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.Main.immediate) {
                    val draft = pictures?.existing(ref)
                    if (draft != null && (draft.busy || draft.draft.isNotEmpty())) draft.dictate(text, voice)
                    else send(ref, text, voice)
                }

            override suspend fun keepDictation(ref: SessionRef, text: String) =
                kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.Main.immediate) {
                    // Also with its chat not opened yet, or behind the terminal: it is there once it shows.
                    pictures?.get(ref)?.keepDictation(text) ?: Unit
                }

            override suspend fun answerPermission(ref: SessionRef, requestId: String, decision: PermissionDecision) =
                dispatcher.answerPermission(ref, requestId, decision)
            override suspend fun answerQuestion(ref: SessionRef, requestId: String, questionIndex: Long, optionIndex: Long) =
                dispatcher.answerQuestion(ref, requestId, questionIndex, optionIndex)
            override suspend fun cancel(ref: SessionRef) = dispatcher.cancel(ref)
            override suspend fun keepWatched(refs: Set<SessionRef>) = dispatcher.keepWatched(refs)
        }
    }
}
