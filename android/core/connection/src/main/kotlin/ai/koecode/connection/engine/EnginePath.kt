// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.transport.TunnelPath
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow

/** Settings only. No addresses, pins or credentials in the display history. */
sealed interface EnginePath {
    sealed interface Direct : EnginePath
    data object UnknownDirect : Direct
    data object Lan : Direct
    data class Vpn(val name: String) : Direct
    data class Tunnel(val path: TunnelPath?) : EnginePath
}

data class ConfirmedPath(val path: EnginePath, val lostAtMs: Long? = null)

/** Samples only the authenticated winner. No view or scheduled task is required to record loss. */
class PathHistory {
    private val current = MutableStateFlow<ConfirmedPath?>(null)
    val state = current.asStateFlow()
    private var sample: (() -> EnginePath)? = null

    internal fun restore(previous: PathHistory) {
        current.value = previous.state.value
    }

    @Synchronized internal fun connected(winner: Winner) {
        sample = winner.path ?: when (winner.route) {
            ConnectionRoute.Tailcat -> ({ EnginePath.Tunnel(null) })
            is ConnectionRoute.Host -> ({ EnginePath.UnknownDirect })
        }
        refresh()
    }

    @Synchronized fun refresh() {
        sample?.let { current.value = ConfirmedPath(it()) }
    }

    @Synchronized internal fun lost(now: () -> Long) {
        if (sample == null) return
        refresh()
        sample = null
        current.value = current.value?.copy(lostAtMs = now())
    }
}
