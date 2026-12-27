// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.fsm.VoiceController
import ai.koecode.voice.fsm.VoiceEffectHandler
import ai.koecode.voice.fsm.VoiceEvent
import ai.koecode.voice.fsm.VoiceState
import ai.koecode.voice.route.AudioRouteController
import ai.koecode.voice.route.AudioRouteEffect
import ai.koecode.voice.route.AudioRouteEffectHandler
import ai.koecode.voice.route.AudioRouteState
import java.util.Collections
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlin.test.fail

/**
 * The adapter with a real voice thread: the capture thread, the outputs and the recognizer call back from
 * their own threads, and every transition of both machines still happens on the voice thread.
 */
class VoiceThreadTest {
    @Test
    fun `every callback reaches the controllers on the voice thread`() {
        val voiceThread = Executors.newSingleThreadExecutor { Thread(it, VOICE) }
        val rig = AdapterRig(voiceExecutor = voiceThread)
        val threads = Collections.synchronizedSet(mutableSetOf<String>())
        try {
            rig.controller.handler = object : VoiceEffectHandler by rig.adapter {
                override fun onTransition(controller: VoiceController, oldState: VoiceState, newState: VoiceState, event: VoiceEvent) {
                    threads += Thread.currentThread().name
                    rig.adapter.onTransition(controller, oldState, newState, event)
                }
            }
            rig.routeController.handler = object : AudioRouteEffectHandler by rig.adapter {
                override fun execute(controller: AudioRouteController, effect: AudioRouteEffect) {
                    threads += Thread.currentThread().name
                    rig.adapter.execute(controller, effect)
                }
            }
            fun <T> onVoice(block: () -> T): T = voiceThread.submit<T>(block).get(5, TimeUnit.SECONDS)
            fun waitFor(what: String, condition: () -> Boolean) {
                val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(5)
                while (!onVoice(condition)) {
                    if (System.nanoTime() > deadline) fail("timed out waiting for $what")
                    Thread.sleep(2)
                }
            }

            onVoice { rig.controller.send(VoiceEvent.UserActivatedVoice) }
            waitFor("ready tone") { rig.toneOutput.plays.isNotEmpty() }
            // The output's thread (here the test's) reports the end of the tone.
            onVoice { rig.toneOutput.plays[0] }.let { rig.toneOutput.end(0) }
            waitFor("capture") { rig.routeState == AudioRouteState.Capturing }
            onVoice { rig.timers.advanceBy(500) }

            rig.speak()
            waitFor("transcribing") { rig.state == VoiceState.Transcribing }
            // The recognizer answers from its own thread.
            val answerer = Thread { rig.recognizer.sessions.single().answer("desde otro hilo") }
            answerer.start()
            answerer.join()
            waitFor("sent") { rig.state == VoiceState.WaitingForAgent }

            assertEquals(listOf("send:desde otro hilo"), onVoice { rig.agent.calls.toList() })
            assertTrue(threads.isNotEmpty())
            assertEquals(setOf(VOICE), threads.toSet())
        } finally {
            rig.close()
            voiceThread.shutdownNow()
        }
    }

    private companion object {
        const val VOICE = "koe-voice-test"
    }
}
