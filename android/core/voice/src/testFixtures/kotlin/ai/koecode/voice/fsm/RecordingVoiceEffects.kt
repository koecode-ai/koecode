// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.fsm

/**
 * A [VoiceEffectHandler] that runs nothing and records everything, in order (Swift's
 * `MockVoiceConversationDelegate` of `VoiceFSMTests.swift`).
 */
class RecordingVoiceEffects : VoiceEffectHandler {
    /** One call of [onTransition]. */
    data class Transition(val from: VoiceState, val to: VoiceState, val event: VoiceEvent)

    /** The transitions reported, oldest first. */
    val transitions = mutableListOf<Transition>()

    /** The effects asked for, in the order they were run. */
    val executedEffects = mutableListOf<VoiceEffect>()

    /** The texts of the [VoiceEffect.SpeakResponse]s asked for, in order (Swift's `spokenTexts()`). */
    val spokenTexts: List<String>
        get() = executedEffects.filterIsInstance<VoiceEffect.SpeakResponse>().map { it.text }

    override fun onTransition(controller: VoiceController, oldState: VoiceState, newState: VoiceState, event: VoiceEvent) {
        transitions += Transition(oldState, newState, event)
    }

    override fun execute(controller: VoiceController, effect: VoiceEffect) {
        executedEffects += effect
    }
}
