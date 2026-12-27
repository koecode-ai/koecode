// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.connection.Answer
import ai.koecode.connection.ConnectionInfo
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionEvent
import ai.koecode.connection.SessionState
import ai.koecode.koewire.Capability
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KoeValue
import ai.koecode.state.EngineLink
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.emptyFlow

/** A session of the push tests: only its host's capabilities matter; every call fails. */
class PushTestSession(capabilities: Set<Capability> = setOf(Capability.PushRelay)) : ProtocolSession {
    override val host = ConnectionInfo(
        protocolVersion = 5, authenticated = true, engine = null, appVersion = "test", hostName = null,
        clientId = "c", deviceId = "d", capabilities = capabilities, maxFrameBytes = 1 shl 20, lastSeq = 0,
    )
    override val watching = null
    override val state: StateFlow<SessionState> = MutableStateFlow(SessionState.Open)
    override val events: Flow<SessionEvent> = emptyFlow()
    override val continuity = SessionContinuity()

    override suspend fun call(method: String, params: Map<String, KoeValue>?, timeoutMs: Long): Answer<Map<String, KoeValue>> =
        error("no calls in the push tests")

    override suspend fun send(frame: Frame) = error("no frames in the push tests")

    override fun close() = Unit
}

/** An engine's link whose [session] the test sets. */
class PushTestLink(override val engineId: String) : EngineLink {
    override val session = MutableStateFlow<ProtocolSession?>(null)
    override val state: StateFlow<ConnectionState> = MutableStateFlow(ConnectionState.Disconnected())
    override val opened: Flow<ProtocolSession> = emptyFlow()
    override val continuity = SessionContinuity()
}
