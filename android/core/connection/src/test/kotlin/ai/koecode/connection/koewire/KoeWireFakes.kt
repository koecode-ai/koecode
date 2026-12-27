// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.koewire

import ai.koecode.connection.ClientDescription
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.DeviceRpcResponder
import ai.koecode.connection.SessionContext
import ai.koecode.connection.SessionContinuity
import ai.koecode.connection.SessionMode
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.testing.FramePipe
import ai.koecode.connection.transport.TransportConfig
import ai.koecode.koewire.AuthStatus
import ai.koecode.koewire.AuthStatusReason
import ai.koecode.koewire.Capability
import ai.koecode.koewire.EngineInfo
import ai.koecode.koewire.EngineKind
import ai.koecode.koewire.Hello
import ai.koecode.koewire.Welcome
import kotlin.test.assertIs
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher

val ENGINE = EngineInfo(
    engineId = "5d1c9a2e-7b3f-8c4d-9e5f-0a1b2c3d4e5f",
    engineName = "dev-box",
    kind = EngineKind.Linux,
    os = "linux",
    arch = "amd64",
    engineVersion = "0.4.0",
)

fun authStatus(authenticated: Boolean = true, version: Long = 5) = AuthStatus(
    authenticated = authenticated,
    reason = if (authenticated) null else AuthStatusReason.PairingRequired,
    protocolVersion = version,
    minProtocolVersion = 5,
    appVersion = "0.4.0",
    hostname = "dev-box",
    engine = ENGINE,
)

fun welcome(
    authenticated: Boolean = true,
    lastSeq: Long = 0,
    capabilities: List<Capability> = emptyList(),
    bootId: String? = null,
    engine: EngineInfo = ENGINE,
) = Welcome(
    protocolVersion = 5,
    authenticated = authenticated,
    engine = engine,
    clientId = "c-1",
    deviceId = if (authenticated) "9f8e7d6c-5b4a-4321-9876-0fedcba98765" else null,
    capabilities = capabilities,
    maxFrameBytes = TransportConfig.MAX_FRAME_BYTES.toLong(),
    lastSeq = lastSeq,
    bootId = bootId,
)

/** A [SessionContext] whose coroutines and clock follow the test's virtual time. */
fun TestScope.sessionContext(
    mode: SessionMode = SessionMode.Paired,
    continuity: SessionContinuity = SessionContinuity(clock = { testScheduler.currentTime }),
    logger: ConnectionLogger = ConnectionLogger.NONE,
    client: ClientDescription = CLIENT,
    /** Who answers the engine's device calls; null [engineId] (no paired engine) answers none. */
    deviceRpc: DeviceRpcResponder = DeviceRpcResponder.NONE,
    engineId: String? = null,
) = SessionContext(
    client = client,
    mode = mode,
    continuity = continuity,
    logger = logger,
    coroutineContext = UnconfinedTestDispatcher(testScheduler),
    engineId = engineId,
    deviceRpc = deviceRpc,
)

/** The engine's side of the handshake: reads `hello`, answers `welcome`; returns the hello. */
suspend fun FramePipe.acceptHello(welcome: Welcome = welcome()): Hello {
    val hello = assertIs<Hello>(receive().message)
    send(welcome)
    return hello
}
