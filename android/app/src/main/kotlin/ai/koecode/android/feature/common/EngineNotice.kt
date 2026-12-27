// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.R
import ai.koecode.connection.ConnectionReason
import ai.koecode.connection.PairingFailure
import ai.koecode.connection.engine.ConnectionNotice
import androidx.annotation.StringRes
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CloudOff
import androidx.compose.material.icons.outlined.LinkOff
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.ui.graphics.vector.ImageVector

enum class NoticeAction(val key: String, @param:StringRes val label: Int) {
    Connect("connect", R.string.connect),
    Retry("retry", R.string.retry),
    PairAgain("pair_again", R.string.host_repair_action),
    UpdateApp("update_app", R.string.update),
    Details("engine_details", R.string.engine_details),
}

/** The same localized content and target for the avatar, list and engine page. */
data class EngineNotice(
    val engineId: String,
    val name: String,
    @param:StringRes val title: Int,
    @param:StringRes val advice: Int,
    val icon: ImageVector? = null,
    val primary: NoticeAction? = null,
    @param:StringRes val detail: Int? = null,
) {
    val displayDetail get() = detail?.takeUnless { it == R.string.host_status_not_paired }
    val disconnected get() = primary == NoticeAction.Connect
    val secondary get() = NoticeAction.Details
}

fun ConnectionNotice.explain(engineId: String, name: String): EngineNotice? = when (this) {
    ConnectionNotice.Connected -> null
    ConnectionNotice.Disconnected -> EngineNotice(
        engineId, name, R.string.disconnected, R.string.engine_notice_queue,
        Icons.Outlined.CloudOff, NoticeAction.Connect,
    )
    ConnectionNotice.Connecting -> EngineNotice(engineId, name, R.string.engine_notice_connecting, R.string.engine_notice_queue)
    ConnectionNotice.Reconnecting -> EngineNotice(engineId, name, R.string.engine_notice_reconnecting, R.string.engine_notice_queue)
    is ConnectionNotice.Failed -> when (reason) {
        ConnectionReason.Unreachable -> EngineNotice(
            engineId, name, R.string.host_status_unreachable, R.string.engine_remedy_unreachable,
            Icons.Outlined.CloudOff, NoticeAction.Retry,
        )
        ConnectionReason.PairAgain -> EngineNotice(
            engineId, name, R.string.host_status_repair_needed, R.string.engine_remedy_repair,
            Icons.Outlined.LinkOff, NoticeAction.PairAgain, when (detail) {
                PairingFailure.NotPaired -> R.string.host_status_not_paired
                PairingFailure.Revoked -> R.string.host_status_revoked
                PairingFailure.CertificateRejected -> R.string.host_status_certificate_rejected
                null -> null
            },
        )
        ConnectionReason.UpdateEngine -> EngineNotice(
            engineId, name, R.string.host_status_mac_needs_update, R.string.engine_remedy_update_engine,
            Icons.Outlined.SystemUpdate, NoticeAction.Retry,
        )
        ConnectionReason.UpdateApp -> EngineNotice(
            engineId, name, R.string.host_status_update_koecode, R.string.engine_remedy_update_app,
            Icons.Outlined.SystemUpdate, NoticeAction.UpdateApp,
        )
    }
}
