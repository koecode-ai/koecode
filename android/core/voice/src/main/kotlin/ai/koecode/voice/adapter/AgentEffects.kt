// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.fsm.VoiceController

/**
 * The agent and session half of the voice effects (the other half of Swift's `VoiceServicesAdapter`):
 * what [VoiceAudioAdapter] cannot do because it needs the sessions, the agent or the interface. Voice mode
 * in the app (`AgentEffectsImpl`) implements it.
 *
 * Called on the voice thread, from the effects of [controller]: the voice machine of one session. Never
 * send an event to [controller] from inside a call: post it to the voice thread (the controller is in the
 * middle of a transition). The adapter only forwards [sendToAgent] and [keepDictation] for a controller that is
 * not the active one (the phrase of a session left halfway, Swift's `onSpeechInterruptedBySessionSwitch`); every
 * other call comes from the active controller.
 */
interface AgentEffects {
    /** `SendToAgent`: the user's transcribed phrase goes to the agent of [controller]'s session. */
    fun sendToAgent(controller: VoiceController, text: String)

    /** `KeepDictation`: the user's transcribed phrase cannot go now; it waits in the text field of [controller]'s session. */
    fun keepDictation(controller: VoiceController, text: String)

    /** `SendPermissionResponse`: answer the permission [requestId] of [controller]'s session, and no other. */
    fun sendPermissionResponse(controller: VoiceController, granted: Boolean, always: Boolean, requestId: String?)

    /**
     * `ProcessPermissionTranscription`: [text] may answer the pending permission (yes, no, always, an
     * option of a question). The implementation parses it and posts the matching
     * `UserRespondedPermission` to [controller], or asks again.
     */
    fun processPermissionTranscription(controller: VoiceController, text: String)

    /** `CancelAgentOperation`: cancel what the agent of [controller]'s session is doing. */
    fun cancelAgentOperation(controller: VoiceController)

    /** `ShowError`: show [message] to the user. */
    fun showError(controller: VoiceController, message: String)

    /**
     * What `SpeakPermissionPrompt` reads aloud: the localized question for [tool], or the current question
     * of the agent with its numbered options (Swift: `VoiceLocalization.permissionMessage`).
     */
    fun permissionPrompt(controller: VoiceController, tool: String, allowAlways: Boolean): String

    /** What `SpeakCompactingMessage` reads aloud (Swift: `VoiceLocalization.compactingSession`). */
    fun compactingMessage(controller: VoiceController): String
}
