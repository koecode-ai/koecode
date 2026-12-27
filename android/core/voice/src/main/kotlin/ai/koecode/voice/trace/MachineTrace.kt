// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.trace

/**
 * What a state machine controller reports of each event as it runs it: the app writes the names to the
 * voice log, the tests keep the events. The controllers keep no history themselves, so nothing an event
 * carries (an utterance's audio) outlives its transition.
 */
fun interface MachineTrace<S, E> {
    /** [event] moved the machine from [from] to [to] (maybe the same state), or was ignored in [from] ([to] null). */
    fun record(from: S, to: S?, event: E)

    companion object {
        /** Reports nothing. */
        fun <S, E> none(): MachineTrace<S, E> = MachineTrace { _, _, _ -> }
    }
}
