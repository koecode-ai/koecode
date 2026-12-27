// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.connection.SessionEvent
import ai.koecode.koewire.Capability
import ai.koecode.koewire.LoopbackPort
import ai.koecode.koewire.LoopbackPortsChanged
import ai.koecode.koewire.LoopbackPortsParams
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.mapNotNull

/**
 * What the preview screen needs besides its page, one per app: the proxy of the preview on screen, the engines'
 * WebView profiles, and what it asks the engines about their loopback.
 */
class WebPreview(
    val proxies: PreviewProxies,
    val profiles: PreviewProfiles,
    val engine: PreviewEngine,
)

/** [PreviewEngine] over the engines' state ([state]) and calls ([calls]). */
class EnginePreview(private val state: StateFlow<ClientState>, private val calls: EngineCalls) : PreviewEngine {
    override fun tunnelSupported(engineId: String): Boolean? {
        val engine = state.value.engine(engineId)?.takeIf { it.isConnected } ?: return null
        return Capability.LocalhostTunnel in engine.state.capabilities
    }

    override suspend fun ports(engineId: String): Set<Int>? =
        when (val result = calls.request(engineId, RpcMethods.LoopbackPorts, LoopbackPortsParams())) {
            is ActionResult.Done -> result.value.ports.portSet()
            else -> null
        }

    override fun portsChanged(engineId: String): Flow<Set<Int>> = calls.events(engineId).mapNotNull { event ->
        ((event as? SessionEvent.Event)?.frame?.message as? LoopbackPortsChanged)?.ports?.portSet()
    }

    private fun List<LoopbackPort>.portSet(): Set<Int> = portsOf(this)
}

/**
 * The ports of the engine's `loopback.ports` list as a set. Only what can never be a port (outside 1…65535) is
 * dropped: which ports are admitted is the engine's rule, not repeated here.
 */
internal fun portsOf(ports: List<LoopbackPort>): Set<Int> =
    ports.mapNotNullTo(HashSet()) { port -> port.port.takeIf { it in 1..65535 }?.toInt() }
