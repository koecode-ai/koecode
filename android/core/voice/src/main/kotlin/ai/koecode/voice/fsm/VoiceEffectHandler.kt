// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.fsm

/**
 * Who runs what the voice machine asks for (Swift's `VoiceConversationDelegate`): the adapter of the app,
 * or a recorder in the tests. Called by [VoiceController] on its thread, after each transition: first
 * [onTransition], then [executeEffects] when there are effects.
 *
 * Swift's `didEncounterError` is not ported: the controller never calls it.
 */
interface VoiceEffectHandler {
    /** The machine moved from [oldState] to [newState] (maybe the same one) on [event]. */
    fun onTransition(controller: VoiceController, oldState: VoiceState, newState: VoiceState, event: VoiceEvent)

    /** Runs one effect. */
    fun execute(controller: VoiceController, effect: VoiceEffect)

    /** Runs the effects of a transition, in order. By default one by one with [execute], as in Swift. */
    fun executeEffects(controller: VoiceController, effects: List<VoiceEffect>) {
        for (effect in effects) execute(controller, effect)
    }
}
