// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.route

/**
 * An [AudioRouteEffectHandler] that runs nothing and records everything, in order (Swift's
 * `MockAudioRouteDelegate` of `AudioRouteFSMTests.swift`).
 *
 * Like Swift's mock, a fired timer is only recorded: the test sends the timer's event itself. To let the
 * timers drive the machine instead (with `FakeTimerScheduler.advanceBy`), set [timerEvent].
 */
class RecordingAudioRouteEffects : AudioRouteEffectHandler {
    /** The effects handed over, in the order they were run. */
    val executedEffects = mutableListOf<AudioRouteEffect>()

    /** The timers that fired, in order. */
    val firedTimers = mutableListOf<AudioRouteTimer>()

    /** What [bluetoothInputIds] answers (Swift's `bluetoothUIDs`). */
    var bluetoothIds: Set<String> = emptySet()

    /** The event sent back to the controller when a timer fires; null sends nothing (Swift's mock). */
    var timerEvent: (AudioRouteTimer) -> AudioRouteEvent? = { null }

    override fun execute(controller: AudioRouteController, effect: AudioRouteEffect) {
        executedEffects += effect
    }

    override fun onTimerFired(controller: AudioRouteController, timer: AudioRouteTimer) {
        firedTimers += timer
        timerEvent(timer)?.let(controller::send)
    }

    override fun bluetoothInputIds(controller: AudioRouteController): Set<String> = bluetoothIds

    /** Forgets the effects and timers recorded so far. */
    fun reset() {
        executedEffects.clear()
        firedTimers.clear()
    }

    /** How many times [effect] was run (for the count checks). */
    fun count(effect: AudioRouteEffect): Int = executedEffects.count { it == effect }
}
