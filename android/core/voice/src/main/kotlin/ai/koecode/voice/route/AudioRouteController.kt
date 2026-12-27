// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.route

import ai.koecode.voice.time.TimerScheduler
import ai.koecode.voice.trace.MachineTrace
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * The audio route machine: it runs each event through [AudioRouteTransitions], keeps the state, the
 * context and the timers, reports each event to its [trace] and hands the other effects to its [handler].
 *
 * The timer rule: every timer armed is cancelled when the state changes. That single rule replaces the
 * generation counters and their guards: a zombie restart cannot fire because its timer died when the state
 * that armed it was left.
 *
 * Not thread-safe on purpose: every call comes from the voice thread, and the [timers] fire on it.
 *
 * @param timers where the timers are armed. It may be shared: this controller only touches its own keys.
 * @param handler runs the effects; null until the capture service sets it.
 * @param trace hears every event the machine takes, handled or ignored (the voice log).
 */
class AudioRouteController(
    private val timers: TimerScheduler,
    var handler: AudioRouteEffectHandler? = null,
    private val trace: MachineTrace<AudioRouteState, AudioRouteEvent> = MachineTrace.none(),
) {
    private val _state = MutableStateFlow<AudioRouteState>(AudioRouteState.Idle)
    private val _context = MutableStateFlow(AudioRouteContext.Initial)

    /** The current state. */
    val state: StateFlow<AudioRouteState> = _state.asStateFlow()

    /** The current context. */
    val context: StateFlow<AudioRouteContext> = _context.asStateFlow()

    /** The timers armed and not yet fired, by [AudioRouteTimer.kindKey]. */
    private val pendingTimers = mutableMapOf<String, ArmedTimer>()

    /** One arming of a timer: the callback fires only if its arming is still the pending one. */
    private class ArmedTimer(val timer: AudioRouteTimer)

    /** The [AudioRouteTimer.kindKey]s of the timers armed, for tests and diagnosis. */
    val activeTimerKinds: Set<String> get() = pendingTimers.keys.toSet()

    /** Runs [event] through the table. Returns true if there was a transition (staying included), false if ignored. */
    fun send(event: AudioRouteEvent): Boolean {
        val oldState = _state.value
        val result = AudioRouteTransitions.transition(oldState, event, _context.value)
        if (result == null) {
            trace.record(oldState, null, event)
            return false
        }

        val newState = result.newState ?: oldState

        // The rule: changing state kills every timer of the previous one.
        if (newState != oldState) cancelAllTimers()

        _state.value = newState
        result.contextUpdate?.let { updateContext(it) }

        trace.record(oldState, newState, event)

        for (effect in result.effects) execute(effect)
        return true
    }

    /** Timers and snapshot are handled here; the rest go to the handler in the table's order. */
    private fun execute(effect: AudioRouteEffect) {
        when (effect) {
            is AudioRouteEffect.ArmTimer -> armTimer(effect.timer)
            AudioRouteEffect.SnapshotBluetoothInputs -> updateContext {
                it.copy(knownBluetoothInputIds = handler?.bluetoothInputIds(this).orEmpty())
            }
            else -> handler?.execute(this, effect)
        }
    }

    private inline fun updateContext(update: (AudioRouteContext) -> AudioRouteContext) {
        _context.value = update(_context.value)
    }

    private fun armTimer(timer: AudioRouteTimer) {
        val key = timer.kindKey
        val armed = ArmedTimer(timer)
        pendingTimers[key] = armed
        // The scheduler replaces a pending timer with the same key: arming Retry(2) replaces Retry(1).
        timers.schedule(schedulerKey(key), timer.delayMs) {
            // Not fired if it was cancelled or re-armed after its callback was queued: a stale Retry(1)
            // must not consume the pending Retry(2) and fire early.
            if (pendingTimers[key] !== armed) return@schedule
            pendingTimers.remove(key)
            handler?.onTimerFired(this, timer)
        }
    }

    private fun cancelAllTimers() {
        for (key in pendingTimers.keys) timers.cancel(schedulerKey(key))
        pendingTimers.clear()
    }

    private companion object {
        /** Keys on the shared scheduler are namespaced so they never clash with other users of it. */
        fun schedulerKey(kindKey: String) = "audioRoute.$kindKey"
    }
}
