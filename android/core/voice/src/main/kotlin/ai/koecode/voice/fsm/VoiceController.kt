// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.fsm

import ai.koecode.voice.trace.MachineTrace
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * The voice state machine of one session: it runs each event through [VoiceTransitions], keeps the state
 * and the context, reports each event to its [trace] and hands the effects to its [handler].
 *
 * Not thread-safe on purpose: every call comes from the voice thread.
 *
 * @param session what the table reads from the active session and the global mutes, read at each event.
 * @param handler runs the effects; null until the adapter sets it.
 * @param trace hears every event the machine takes, handled or ignored (the voice log).
 */
class VoiceController(
    private val session: () -> VoiceSessionSnapshot = { VoiceSessionSnapshot.None },
    var handler: VoiceEffectHandler? = null,
    private val trace: MachineTrace<VoiceState, VoiceEvent> = MachineTrace.none(),
) {
    private val _state = MutableStateFlow(VoiceState.Inactive)
    private val _context = MutableStateFlow(VoiceContext.Initial)

    /** The current state. */
    val state: StateFlow<VoiceState> = _state.asStateFlow()

    /** The current context. */
    val context: StateFlow<VoiceContext> = _context.asStateFlow()

    /** Whether this machine takes events: on while voice mode is on for its session. Off, [send] ignores all. */
    var isEnabled: Boolean = false

    /**
     * Runs [event] through the table. Returns true if there was a transition (self-transitions included),
     * false if the event was ignored or the machine is disabled.
     */
    fun send(event: VoiceEvent): Boolean {
        if (!isEnabled) return false

        val oldState = _state.value
        val oldContext = _context.value
        val result = VoiceTransitions.transition(oldState, event, oldContext, session())
        if (result == null) {
            // Not handled in this state: reported for diagnosis.
            trace.record(oldState, null, event)
            return false
        }

        val newState = result.newState
        _state.value = newState
        result.contextUpdate?.let { _context.value = it(oldContext) }

        trace.record(oldState, newState, event)

        handler?.onTransition(this, oldState, newState, event)
        if (result.effects.isNotEmpty()) handler?.executeEffects(this, result.effects)
        return true
    }

    // Shorthands, as Swift's convenience extension.

    /** The caller has already changed the global mute the session snapshot reads. */
    fun toggleMute(): Boolean = send(VoiceEvent.UserToggledMute)

    fun skipTTS(): Boolean = send(VoiceEvent.UserSkippedTts)

    fun cancel(): Boolean = send(VoiceEvent.UserCancelled)
}
