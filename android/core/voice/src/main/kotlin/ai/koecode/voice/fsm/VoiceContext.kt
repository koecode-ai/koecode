// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.fsm

/** How far a permission's prompt was read. Only [Heard] does what the user says answer it. */
enum class PermissionPrompt {
    /** Not at all, or cut before its end. */
    Unheard,
    Reading,

    /** To its end, or silenced by the user (the speaker muted, a skip). */
    Heard,
}

/**
 * What the voice table needs besides the state to decide a transition. Immutable: each `with…` returns a
 * changed copy. The mic and speaker mutes are not here: they are global and come in [VoiceSessionSnapshot].
 */
data class VoiceContext(
    /** Whether the agent is working. */
    val isAgentProcessing: Boolean = false,
    /** Whether a permission request is pending. */
    val isWaitingPermission: Boolean = false,
    /** The tool that asked for the permission. */
    val pendingPermissionTool: String? = null,
    /** The tool use that asked for the permission. */
    val pendingPermissionRequestId: String? = null,
    val pendingPermissionToolUseId: String? = null,
    /** How far the pending permission's prompt (of a question, the part it asks) was read aloud. */
    val permissionPrompt: PermissionPrompt = PermissionPrompt.Unheard,
    /**
     * Whether what the user is saying began as an answer to a prompt they had heard, and not as a dictation. If
     * another prompt takes that one's place meanwhile, the words are neither its answer nor a message.
     */
    val isAnsweringPrompt: Boolean = false,
    val mutedDuringTranscription: Boolean = false,
    /** Whether the session is suspended (the user is in another session). */
    val isSuspended: Boolean = false,
    /**
     * A [VoiceEffect.SpeakResponse] was asked for and its [VoiceEvent.TtsStartedSpeaking] has not come
     * yet. Without it, an [VoiceEvent.AgentProcessingFinished] slipping into that window (synthesis under
     * way, or the TTS event still queued) played the ready tone with the reply about to sound.
     */
    val isAwaitingTtsStart: Boolean = false,
    /** The last reply of the agent. */
    val lastAgentResponse: String? = null,
    /** The agent turn in progress was not opened by the user: it never takes the mic, and only its final reply is read, later. */
    val isBackgroundTurn: Boolean = false,
    /** Latest reply of the background turn; queued when the turn ends. */
    val backgroundTurnResponse: String? = null,
    /** Replies waiting for the user to be quiet, oldest first, read in order once listeningReady lasts. */
    val heldResponses: List<String> = emptyList(),
    val hasUnsentNotice: Boolean = false,
) {
    fun withSuspended(suspended: Boolean): VoiceContext = copy(isSuspended = suspended)

    fun withProcessing(isProcessing: Boolean): VoiceContext = copy(isAgentProcessing = isProcessing)

    fun withPermission(
        isWaiting: Boolean,
        tool: String? = null,
        requestId: String? = null,
        toolUseId: String? = null,
        prompt: PermissionPrompt = PermissionPrompt.Unheard,
    ): VoiceContext = copy(
        isWaitingPermission = isWaiting,
        pendingPermissionTool = tool,
        pendingPermissionRequestId = requestId,
        pendingPermissionToolUseId = toolUseId,
        permissionPrompt = prompt,
    )

    /** The pending permission's prompt was read as far as [prompt]. */
    fun withPermissionPrompt(prompt: PermissionPrompt): VoiceContext = copy(permissionPrompt = prompt)

    fun withUtterance(isAnswer: Boolean): VoiceContext = copy(isAnsweringPrompt = isAnswer, mutedDuringTranscription = false)

    fun withAgentResponse(text: String?): VoiceContext = copy(lastAgentResponse = text)

    fun withAwaitingTtsStart(awaiting: Boolean): VoiceContext = copy(isAwaitingTtsStart = awaiting)

    /** Marks the start of a turn the user did not open. */
    fun withBackgroundTurnStarted(): VoiceContext =
        copy(isBackgroundTurn = true, backgroundTurnResponse = null)

    /** Keeps the latest reply of the background turn (its final one wins). */
    fun withBackgroundTurnResponse(text: String): VoiceContext = copy(backgroundTurnResponse = text)

    /** Ends the background turn, queueing its final reply if it had one. */
    fun withBackgroundTurnEnded(): VoiceContext {
        val final = backgroundTurnResponse
        return copy(
            isBackgroundTurn = false,
            backgroundTurnResponse = null,
            heldResponses = if (final != null) appendHeld(heldResponses, final) else heldResponses,
        )
    }

    /** Queues a reply to read when the user is quiet. */
    fun withHeldResponse(text: String): VoiceContext = copy(heldResponses = appendHeld(heldResponses, text))

    /** Empties the queue after reading it. A background turn in progress keeps going. */
    fun withoutHeldResponses(): VoiceContext = copy(heldResponses = emptyList(), hasUnsentNotice = false)

    /**
     * Ends the background turn without queueing its reply, which is superseded (the user took part in the
     * turn, or the machine now waits for the agent). Held replies stay.
     */
    fun withBackgroundTurnDropped(): VoiceContext = copy(isBackgroundTurn = false, backgroundTurnResponse = null)

    /**
     * A turn of the agent starts: processing, no reply yet, and none awaiting its TTS. A previous turn may have left
     * that flag set (cancelled, or the session ended, with a reply about to be read): it would keep this turn, with
     * the speaker muted, waiting for a TTS that never starts.
     */
    fun withNewTurn(): VoiceContext = withProcessing(true).withAgentResponse(null).withAwaitingTtsStart(false)

    /**
     * Forgets held replies and the background turn: the session ended or was left, voice was turned off,
     * or the user sent a new prompt (the chat keeps the replies).
     */
    fun withHeldStateReset(): VoiceContext =
        copy(heldResponses = emptyList(), isBackgroundTurn = false, backgroundTurnResponse = null)

    /** For the debug log. */
    override fun toString(): String {
        val parts = buildList {
            if (isAgentProcessing) add("processing")
            if (isWaitingPermission) add("permission:${pendingPermissionTool ?: "?"}")
            if (isAwaitingTtsStart) add("awaitingTTS")
            if (isBackgroundTurn) add("backgroundTurn")
            if (heldResponses.isNotEmpty()) add("held:${heldResponses.size}")
        }
        return "Context[${parts.joinToString(", ")}]"
    }

    companion object {
        /** Safety cap: beyond it the oldest held replies are dropped (the chat keeps them). */
        const val MAX_HELD_RESPONSES = 30

        /** The empty context voice starts with. */
        val Initial = VoiceContext()

        private fun appendHeld(held: List<String>, text: String): List<String> = (held + text).takeLast(MAX_HELD_RESPONSES)
    }
}

/**
 * What the voice table and its controller read from the app (Swift's `SessionSnapshot` of the active
 * session and the mutes of `AppState`), passed in explicitly.
 *
 * Unlike Swift's `session: SessionSnapshot?`, it is never null: the mutes are global and must reach the
 * table with no active session, and the defaults are exactly what Swift reads from a nil session
 * (`session?.isProcessing ?? false`, `session?.pendingPermissionAllowAlways ?? true`…). [None] is "no
 * active session, nothing muted".
 */
data class VoiceSessionSnapshot(
    /** The active session's agent is working. */
    val isProcessing: Boolean = false,
    /** The active session has a pending permission. */
    val isWaitingPermission: Boolean = false,
    /** The active session waits on a request, also one voice does not ask because Koe has it: nothing dictated goes. */
    val hasPendingRequest: Boolean = false,
    /** The tool of the pending permission. */
    val pendingPermissionTool: String? = null,
    /** The tool use of the pending permission. */
    val pendingPermissionRequestId: String? = null,
    val pendingPermissionToolUseId: String? = null,
    /** Whether the pending permission offers "always". */
    val pendingPermissionAllowAlways: Boolean = true,
    /** The mic is muted (global). For [VoiceEvent.UserToggledMute] it is already the new value. */
    val isMicMuted: Boolean = false,
    /** The speaker is muted (global). */
    val isSpeakerMuted: Boolean = false,
    /** A call or another app has the audio until [VoiceEvent.AudioRecovered] (global): no permission is read meanwhile. */
    val isAudioInterrupted: Boolean = false,
) {
    companion object {
        val None = VoiceSessionSnapshot()
    }
}
