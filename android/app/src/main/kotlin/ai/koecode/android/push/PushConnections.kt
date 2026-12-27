// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.koewire.Capability
import ai.koecode.state.EngineLink
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map

/**
 * The connections open now to engines that push through the relay (`push_relay` in their `welcome`), for
 * [PushRegistrar]. Each comes from its engine's own session flow, so a new session is a new value even when nothing
 * else about the engine changed.
 */
@OptIn(ExperimentalCoroutinesApi::class)
fun pushRelayConnections(links: Flow<List<EngineLink>>): Flow<Set<EngineConnectionRef>> =
    links.flatMapLatest { list ->
        if (list.isEmpty()) {
            flowOf(emptySet())
        } else {
            combine(
                list.map { link ->
                    link.session.map { session ->
                        session?.takeIf { Capability.PushRelay in it.host.capabilities }?.let { EngineConnectionRef(link.engineId, it) }
                    }
                },
            ) { refs -> refs.filterNotNullTo(HashSet()) }
        }
    }.distinctUntilChanged()
