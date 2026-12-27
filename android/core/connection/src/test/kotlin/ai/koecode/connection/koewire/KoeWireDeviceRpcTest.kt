// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.koewire

import ai.koecode.connection.DeviceAnswer
import ai.koecode.connection.DeviceRpcResponder
import ai.koecode.connection.SessionEvent
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.testing.FramePipe
import ai.koecode.koewire.Capability
import ai.koecode.koewire.DeviceCapability
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Rpc
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcResult
import ai.koecode.koewire.SessionRemoved
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout

/** The engine's calls to the device: announced, answered off the reader, limited. */
class KoeWireDeviceRpcTest {
    private suspend fun TestScope.open(pipe: FramePipe, deviceRpc: DeviceRpcResponder, engineId: String? = ENGINE_ID): KoeWireSession {
        val engine = launch { pipe.acceptHello() }
        val session = KoeWireSession.open(pipe.client, authStatus(), sessionContext(deviceRpc = deviceRpc, engineId = engineId))
        engine.join()
        return session
    }

    private suspend fun FramePipe.answerTo(rpc: Rpc): RpcResult {
        send(rpc)
        return assertIs<RpcResult>(receive().message)
    }

    @Test
    fun helloAnnouncesDeviceRpcAndTheDeviceCapabilities() = runTest {
        val pipe = FramePipe()
        val client = CLIENT.copy(
            capabilities = listOf(Capability.DeviceRpc),
            deviceCapabilities = listOf(DeviceCapability.Webview, DeviceCapability.Clipboard, DeviceCapability.OpenUrl),
        )
        val engine = async { pipe.acceptHello() }
        val session = KoeWireSession.open(pipe.client, authStatus(), sessionContext(client = client))
        val hello = engine.await()
        assertEquals(listOf(Capability.DeviceRpc), hello.capabilities)
        assertEquals(listOf(DeviceCapability.Webview, DeviceCapability.Clipboard, DeviceCapability.OpenUrl), hello.deviceCapabilities)
        session.close()
    }

    @Test
    fun aResultGoesBackAsTheRpcResultWithTheEngineMethodAndParams() = runTest {
        val pipe = FramePipe()
        val asked = CompletableDeferred<Triple<String, String, Map<String, KoeValue>?>>()
        val session = open(pipe, { engineId, method, params ->
            asked.complete(Triple(engineId, method, params))
            DeviceAnswer.Result(mapOf("copied" to KoeValue.Bool(true)))
        })
        val params = mapOf("session_id" to KoeValue.Str(SESSION), "text" to KoeValue.Str("hola"))
        val answer = pipe.answerTo(Rpc(id = "e1", method = "clipboard.copy", params = params))
        assertEquals("e1", answer.id)
        assertEquals(mapOf("copied" to KoeValue.Bool(true)), answer.result)
        assertNull(answer.error)
        assertEquals(Triple(ENGINE_ID, "clipboard.copy", params), asked.await())
        session.close()
    }

    @Test
    fun anErrorGoesBackWithItsCodeAndTheIphonesText() = runTest {
        val pipe = FramePipe()
        val session = open(pipe, { _, _, _ -> DeviceAnswer.Error(RpcErrorCode.InvalidParams, "web view not open for session") })
        val answer = pipe.answerTo(Rpc(id = "e2", method = "webview.navigate", params = mapOf("nav_action" to KoeValue.Str("back"))))
        assertEquals(RpcErrorCode.InvalidParams, answer.error?.code)
        assertEquals("web view not open for session", answer.error?.message)
        assertNull(answer.result)
        session.close()
    }

    @Test
    fun aMethodNotServedIsUnknownMethod() = runTest {
        val pipe = FramePipe()
        val session = open(pipe, { _, _, _ -> DeviceAnswer.Unknown })
        val answer = pipe.answerTo(Rpc(id = "e3", method = "editor.open_file", params = emptyMap()))
        assertEquals(RpcErrorCode.UnknownMethod, answer.error?.code)
        session.close()
    }

    @Test
    fun withoutAPairedHostNothingIsAsked() = runTest {
        val pipe = FramePipe()
        val session = open(pipe, { _, _, _ -> error("not to be asked") }, engineId = null)
        val answer = pipe.answerTo(Rpc(id = "e4", method = "clipboard.copy", params = emptyMap()))
        assertEquals(RpcErrorCode.UnknownMethod, answer.error?.code)
        session.close()
    }

    @Test
    fun aFailingResponderAnswersInternal() = runTest {
        val pipe = FramePipe()
        val session = open(pipe, { _, _, _ -> throw IllegalStateException("clipboard gone") })
        val answer = pipe.answerTo(Rpc(id = "e5", method = "clipboard.copy", params = emptyMap()))
        assertEquals(RpcErrorCode.Internal, answer.error?.code)
        assertEquals("clipboard gone", answer.error?.message)
        session.close()
    }

    @Test
    fun aResponderTimingOutOnItsOwnAnswersInternal() = runTest {
        val pipe = FramePipe()
        val session = open(pipe, { _, _, _ -> withTimeout(1_000) { awaitCancellation() } })
        val answer = pipe.answerTo(Rpc(id = "e7", method = "webview.screenshot", params = emptyMap()))
        assertEquals(RpcErrorCode.Internal, answer.error?.code)
        session.close()
    }

    @Test
    fun aResponderThatDoesNotAnswerIn10SecondsIsInternal() = runTest {
        val pipe = FramePipe()
        val session = open(pipe, { _, _, _ -> awaitCancellation() })
        val started = testScheduler.currentTime
        val answer = pipe.answerTo(Rpc(id = "e6", method = "webview.screenshot", params = emptyMap()))
        assertEquals(DeviceRpcResponder.TIMEOUT_MS, testScheduler.currentTime - started)
        assertEquals(RpcErrorCode.Internal, answer.error?.code)
        assertEquals(DeviceRpcResponder.TIMEOUT_MESSAGE, answer.error?.message)
        session.close()
    }

    @Test
    fun aSlowCallDoesNotHoldTheReader() = runTest {
        val pipe = FramePipe()
        val release = CompletableDeferred<Unit>()
        val session = open(pipe, { _, method, _ ->
            if (method == "webview.screenshot") release.await()
            DeviceAnswer.Result(mapOf("method" to KoeValue.Str(method)))
        })
        pipe.send(Rpc(id = "slow", method = "webview.screenshot", params = emptyMap()))
        // While the first waits, an event and a second call get through.
        pipe.send(SessionRemoved(sessionId = SESSION), seq = 1)
        assertIs<SessionEvent.Event>(session.events.first())
        val fast = pipe.answerTo(Rpc(id = "fast", method = "clipboard.copy", params = emptyMap()))
        assertEquals("fast", fast.id)
        release.complete(Unit)
        val slow = assertIs<RpcResult>(pipe.receive().message)
        assertEquals("slow", slow.id)
        assertEquals(KoeValue.Str("webview.screenshot"), slow.result?.get("method"))
        session.close()
    }

    private companion object {
        const val ENGINE_ID = "engine-1"
        const val SESSION = "6f9619ff-8b86-d011-b42d-00c04fc964ff"
    }
}
