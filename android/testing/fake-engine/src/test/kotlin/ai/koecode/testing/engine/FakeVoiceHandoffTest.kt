// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionEvent
import ai.koecode.connection.call
import ai.koecode.connection.testing.next
import ai.koecode.connection.testing.waitUntil
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KoeJson
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionSendParams
import ai.koecode.koewire.VoiceHandoff
import ai.koecode.koewire.VoiceHandoffHandoff
import ai.koecode.koewire.VoiceOptions
import java.net.HttpURLConnection
import java.net.URI
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext

/**
 * The fake engine's voice handoff: a client's `voice.handoff` is relayed to the
 * other clients, and another device's `request` is played from the tests ([FakeEngine.requestVoice]) and
 * from the remote control (`voice_request`), answered by the client's `response`.
 */
class FakeVoiceHandoffTest {
    private val harnesses = mutableListOf<EngineHarness>()

    @AfterTest
    fun tearDown() = harnesses.forEach { it.close() }

    private suspend fun paired(): EngineHarness = EngineHarness(FakeEngine().start()).also {
        harnesses += it
        it.pairByPin()
    }

    private fun FakeEngine.welcomed(count: Int) = connections.count { it.isOpen && it.welcomed && it.authenticated } == count

    @Test
    fun aClientsHandoffIsRelayedToTheOthersOnly() = runBlocking {
        val h = paired()
        val phone = h.open()
        val tablet = h.open(continuity = SessionContinuity())
        val phoneEvents = h.collect(phone)
        val tabletEvents = h.collect(tablet)
        waitUntil(what = "both clients welcomed") { h.engine.welcomed(2) }

        phone.send(Frame(VoiceHandoff(handoff = VoiceHandoffHandoff.Request)))
        assertEquals(VoiceHandoff(handoff = VoiceHandoffHandoff.Request), tabletEvents.nextHandoff())

        tablet.send(Frame(VoiceHandoff(handoff = VoiceHandoffHandoff.Response)))
        // The engine has no voice of its own: the only handoff the phone gets is the tablet's answer.
        assertEquals(VoiceHandoff(handoff = VoiceHandoffHandoff.Response), phoneEvents.nextHandoff())
    }

    @Test
    fun anotherDevicesRequestIsAnsweredByTheClient() = runBlocking {
        val h = paired()
        val phone = h.open()
        val events = h.collect(phone)
        waitUntil(what = "the client welcomed") { h.engine.welcomed(1) }

        val answered = async(Dispatchers.IO) { h.engine.requestVoice(timeoutMs = 5_000) }
        assertEquals(VoiceHandoff(handoff = VoiceHandoffHandoff.Request), events.nextHandoff())
        phone.send(Frame(VoiceHandoff(handoff = VoiceHandoffHandoff.Response)))
        assertEquals(true, answered.await())

        h.engine.announceVoiceActive()
        assertEquals(VoiceHandoff(active = true), events.nextHandoff())
    }

    @Test
    fun aRequestNobodyAnswersFails() = runBlocking {
        val h = paired()
        h.open()
        waitUntil(what = "the client welcomed") { h.engine.welcomed(1) }
        assertFalse(withContext(Dispatchers.IO) { h.engine.requestVoice(timeoutMs = 300) })
    }

    @Test
    fun theRemoteControlRequestsTheVoice() = runBlocking {
        val h = paired()
        val phone = h.open()
        val events = h.collect(phone)
        waitUntil(what = "the client welcomed") { h.engine.welcomed(1) }
        val control = assertNotNull(startControl(EngineOptions(arrayOf("--control-port", "0")), h.engine, null, ConnectionLogger.NONE))

        val answer = async(Dispatchers.IO) {
            val http = URI("http://127.0.0.1:${control.port}/voice_request").toURL().openConnection() as HttpURLConnection
            http.responseCode to http.inputStream.use { it.readBytes().decodeToString() }
        }
        assertEquals(VoiceHandoff(handoff = VoiceHandoffHandoff.Request), events.nextHandoff())
        phone.send(Frame(VoiceHandoff(handoff = VoiceHandoffHandoff.Response)))
        assertEquals(200 to "response\n", answer.await())
        control.close()
    }

    @Test
    fun theRemoteControlListsThePromptsWithTheirVoice() = runBlocking {
        val h = paired()
        val phone = h.open()
        phone.call(RpcMethods.SessionSend, SessionSendParams(sessionId = "s1", messageId = "m-1", text = "escrito"))
        phone.call(RpcMethods.SessionSend, SessionSendParams(sessionId = "s1", messageId = "m-2", text = "dictado", voice = VoiceOptions(language = "es-ES")))
        assertEquals(
            listOf(ReceivedPrompt("s1", "escrito", voice = false), ReceivedPrompt("s1", "dictado", voice = true, language = "es-ES")),
            h.engine.prompts(),
        )

        val control = assertNotNull(startControl(EngineOptions(arrayOf("--control-port", "0")), h.engine, null, ConnectionLogger.NONE))
        val answer = withContext(Dispatchers.IO) {
            URI("http://127.0.0.1:${control.port}/prompts").toURL().openStream().use { it.readBytes().decodeToString() }
        }
        control.close()
        assertEquals(h.engine.prompts().map { it.toValue() }, KoeJson.read(answer).asList)
    }

    private suspend fun Channel<SessionEvent>.nextHandoff(): VoiceHandoff {
        while (true) {
            val event = next()
            if (event is SessionEvent.Stream) (event.frame.message as? VoiceHandoff)?.let { return it }
        }
    }
}
