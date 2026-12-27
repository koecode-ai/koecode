// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.connection

import ai.koecode.android.R
import ai.koecode.connection.engine.ConfirmedPath
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.connection.engine.EnginePath
import ai.koecode.connection.transport.TunnelPath
import ai.koecode.ui.StatusDot
import ai.koecode.ui.theme.KcColors
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource

@Composable
fun connectionStateText(notice: ConnectionNotice?): String = stringResource(when (notice) {
    ConnectionNotice.Connected -> R.string.connected
    ConnectionNotice.Connecting -> R.string.connecting
    ConnectionNotice.Reconnecting -> R.string.engine_notice_reconnecting
    is ConnectionNotice.Failed -> if (notice.reason == ai.koecode.connection.ConnectionReason.PairAgain) R.string.engines_state_forgotten else R.string.engine_offline
    ConnectionNotice.Disconnected, null -> R.string.engine_offline
})

internal fun connectionRouteLabel(path: ConfirmedPath?): Int = when (val way = path?.takeIf { it.lostAtMs == null }?.path) {
    is EnginePath.Direct -> R.string.engine_card_direct
    is EnginePath.Tunnel -> when (way.path) {
        TunnelPath.Direct -> R.string.engine_card_direct
        TunnelPath.Relay -> R.string.engine_card_relay
        null -> R.string.remote_access
    }
    null -> R.string.connected
}

/** The dot of an engine out of view without Pro: purple, as on the Mac and the desktop, apart from a connection's colours. */
@Composable
fun NeedsProDot(modifier: Modifier = Modifier) {
    StatusDot(KcColors.Purple, modifier)
}
