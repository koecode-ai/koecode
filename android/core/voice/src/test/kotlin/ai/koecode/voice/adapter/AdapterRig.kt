// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.adapter.FakeVoiceAudio.Companion.ES
import ai.koecode.voice.fsm.VoiceController
import ai.koecode.voice.fsm.VoiceEvent
import ai.koecode.voice.fsm.VoiceSessionSnapshot
import ai.koecode.voice.fsm.VoiceState
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.route.AudioRouteController
import ai.koecode.voice.route.AudioRouteEvent
import ai.koecode.voice.route.AudioRouteState
import java.util.concurrent.Executor
import kotlin.test.assertTrue

/** [VoiceAudioAdapter] with the real [VoiceController] and [AudioRouteController] over [FakeVoiceAudio]. */
class AdapterRig(
    var settings: VoiceAudioSettings = VoiceAudioSettings(locale = ES, permissionPhrases = listOf("sí", "no", "siempre")),
    recognizerAvailability: RecognizerAvailability = RecognizerAvailability.Ready,
    voiceExecutor: Executor? = null,
) : FakeVoiceAudio(recognizerAvailability, voiceExecutor) {
    val agent = RecordingAgent()
    val listener = RecordingListener()

    var session: VoiceSessionSnapshot = VoiceSessionSnapshot.None

    private val voiceTrace = mutableListOf<VoiceEvent>()
    private val routeTrace = mutableListOf<AudioRouteEvent>()

    val routeController = AudioRouteController(timers) { _, _, event -> routeTrace += event }
    val controller = VoiceController(session = { session }) { _, _, event -> voiceTrace += event }.apply { isEnabled = true }

    val adapter = VoiceAudioAdapter(
        routeController = routeController,
        services = services,
        threads = threads,
        clock = clock,
        timers = timers,
        agent = agent,
        settings = { settings },
        session = { session },
        listener = listener,
    ).also {
        it.attach(controller)
        it.activeController = controller
    }

    val state: VoiceState get() = controller.state.value
    val routeState: AudioRouteState get() = routeController.state.value

    override fun describe() = "voice=$state, route=$routeState"

    /** Every event the voice machine got, handled or ignored. */
    fun voiceEvents(): List<VoiceEvent> = voiceTrace.toList()

    /** Every event the route machine got, handled or ignored. */
    fun routeEvents(): List<AudioRouteEvent> = routeTrace.toList()

    /** Voice on, services loaded, ready tone played: listening with the capture running. */
    fun goToListening() {
        controller.send(VoiceEvent.UserActivatedVoice)
        drain()
        check(state == VoiceState.Initializing) { "not initializing: $state" }
        toneOutput.end(toneOutput.plays.lastIndex)
        drain()
        until("capture") { routeState == AudioRouteState.Capturing }
        check(state == VoiceState.ListeningReady) { "not listening: $state" }
    }
}

class RecordingAgent : AgentEffects {
    val calls = mutableListOf<String>()
    val controllers = mutableListOf<VoiceController>()

    override fun sendToAgent(controller: VoiceController, text: String) = record(controller, "send:$text")

    override fun keepDictation(controller: VoiceController, text: String) = record(controller, "keep:$text")

    override fun sendPermissionResponse(controller: VoiceController, granted: Boolean, always: Boolean, requestId: String?) =
        record(controller, "permission:$granted:$always:$requestId")

    override fun processPermissionTranscription(controller: VoiceController, text: String) =
        record(controller, "processPermission:$text")

    override fun cancelAgentOperation(controller: VoiceController) = record(controller, "cancel")

    override fun showError(controller: VoiceController, message: String) = record(controller, "error:$message")

    override fun permissionPrompt(controller: VoiceController, tool: String, allowAlways: Boolean): String {
        record(controller, "prompt:$tool:$allowAlways")
        return "¿Permites $tool?"
    }

    override fun compactingMessage(controller: VoiceController): String {
        record(controller, "compacting")
        return "Compactando la sesión."
    }

    private fun record(controller: VoiceController, call: String) {
        calls += call
        controllers += controller
    }
}

fun assertContainsEvent(events: List<Any>, expected: Any) =
    assertTrue(expected in events, "expected $expected in $events")
