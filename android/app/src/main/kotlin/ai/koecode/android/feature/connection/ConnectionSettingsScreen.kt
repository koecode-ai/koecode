// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.connection

import ai.koecode.android.feature.common.SettingsGroup
import ai.koecode.android.feature.common.MultilineValueRow
import ai.koecode.android.feature.common.SettingsRow
import ai.koecode.android.feature.common.SwitchRow
import ai.koecode.android.feature.common.DropdownRow
import ai.koecode.android.feature.common.MenuChoice
import ai.koecode.connection.engine.ConnectionRoute
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Wifi

import ai.koecode.android.feature.common.connectionAccent
import ai.koecode.android.feature.common.connectionButtonColors

import ai.koecode.android.R
import ai.koecode.android.text.engineTextRenderer
import ai.koecode.connection.engine.ConnectionEdit
import ai.koecode.connection.engine.ConnectionSnapshot
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.connection.engine.SettingsResult
import ai.koecode.connection.engine.TunnelSettings
import ai.koecode.koewire.Relay
import ai.koecode.koewire.RelayKind
import ai.koecode.koewire.RemoteState
import ai.koecode.koewire.TcpState
import ai.koecode.ui.ConfirmationDialog
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import java.net.URI

internal fun validRelayUrl(text: String): Boolean = runCatching {
    val uri = URI(text)
    text.length <= 2048 && uri.scheme.equals("https", true) && uri.host != null && uri.userInfo == null &&
        uri.fragment == null && (uri.port == -1 || uri.port in 1..65535)
}.getOrDefault(false)

@Composable
internal fun ConnectionGroups(
    engine: PairedEngine,
    snapshot: ConnectionSnapshot,
    route: ConnectionRoute,
    os: String?,
    apply: (ConnectionSnapshot, ConnectionEdit) -> Unit,
) {
    var confirmation by remember(engine.id, snapshot, route) { mutableStateOf<ConnectionEdit?>(null) }
    var reset by remember { mutableIntStateOf(0) }
    val request: (ConnectionEdit) -> Unit = { edit ->
        val warn = when (edit) {
            ConnectionEdit.Direct(true) -> os.equals("windows", true)
            ConnectionEdit.Direct(false) -> route is ConnectionRoute.Host || snapshot.localOnly(edit)
            ConnectionEdit.Remote(false) -> route == ConnectionRoute.Tailcat || snapshot.localOnly(edit)
            is ConnectionEdit.Select, ConnectionEdit.Rotate -> true
            else -> false
        }
        if (warn) confirmation = edit else apply(snapshot, edit)
    }
    SettingsGroup(stringResource(R.string.engine_card_accept), Icons.Filled.Wifi) {
        if (!snapshot.editable || snapshot.result != null) Column(Modifier.padding(16.dp)) {
            when {
                !snapshot.online -> Hint(R.string.connection_settings_lost)
                snapshot.direct == null || snapshot.tunnel == null -> if (snapshot.result == null) LinearProgressIndicator()
            }
            if (snapshot.pending) LinearProgressIndicator()
            snapshot.result?.let { result ->
                Text(stringResource(result.label()), color = if (result == SettingsResult.Rotated)
                    MaterialTheme.colorScheme.connectionAccent else MaterialTheme.colorScheme.error)
            }
        }
        snapshot.direct?.let { local ->
            SwitchRow(stringResource(R.string.engine_card_near), local.enabled, { request(ConnectionEdit.Direct(it)) },
                stringResource(R.string.engine_card_near_hint), snapshot.editable)
            if (local.enabled) {
                if (local.tcp.state != TcpState.Listening) Hint(when (local.tcp.state) {
                    TcpState.None -> R.string.local_network_no_port
                    TcpState.AwaitingPort -> R.string.local_network_awaiting_port
                    TcpState.AwaitingIdentity -> R.string.local_network_awaiting_identity
                    else -> R.string.local_network_unknown
                })
                val saved = local.additionalAddress.orEmpty()
                val rows = engine.routes.rows.filter { it.kind != ai.koecode.koewire.DirectAddressKind.Additional }
                MultilineValueRow(
                    title = stringResource(R.string.pairing_details_addresses),
                    detail = stringResource(R.string.engine_card_addresses),
                    values = rows.map { it.display() },
                )
                var draft by remember(saved, snapshot.result) { mutableStateOf<String?>(null) }
                SettingsRow(
                    headlineContent = { Text(stringResource(R.string.engine_card_extra)) },
                    supportingContent = {
                        Column {
                            if (draft == null && saved.isNotEmpty()) Text(saved, color = MaterialTheme.colorScheme.onSurface)
                            Text(stringResource(R.string.engine_card_extra_hint))
                        }
                    },
                    trailingContent = {
                        if (draft == null) TextButton(onClick = { draft = saved }, enabled = snapshot.editable) {
                            Text(stringResource(if (saved.isBlank()) R.string.engine_card_window_add else R.string.engine_card_window_change))
                        }
                    },
                )
                draft?.let { address ->
                    OutlinedTextField(address, { draft = it }, singleLine = true, modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp))
                    Row {
                        TextButton(onClick = { draft = null }) { Text(stringResource(R.string.cancel)) }
                        TextButton(enabled = snapshot.editable && saved != address.trim(), onClick = {
                            draft = null
                            request(ConnectionEdit.Address(address.trim()))
                        }) { Text(stringResource(R.string.save)) }
                    }
                }
            }
        }
    }
    snapshot.tunnel?.let { remote ->
        SettingsGroup {
            SwitchRow(stringResource(R.string.remote_access), remote.enabled, { request(ConnectionEdit.Remote(it)) },
                stringResource(R.string.engine_card_far_hint), snapshot.editable)
            if (remote.enabled) {
                if (remote.state != RemoteState.Running) Hint(when (remote.state) {
                    RemoteState.Starting -> R.string.remote_access_state_starting
                    RemoteState.Off -> R.string.remote_access_state_off
                    else -> R.string.remote_access_state_failed
                })
                remote.reason?.let { Text(engineTextRenderer().render(it)) }
                key(snapshot.result, reset) { RelayPicker(remote, snapshot.editable, request) }
                TextButton(modifier = Modifier.padding(horizontal = 8.dp), onClick = { request(ConnectionEdit.Rotate) }, enabled = snapshot.editable) {
                    Text(stringResource(R.string.remote_access_rotate))
                }
            }
        }
    }
    Text(stringResource(R.string.engine_card_scope), Modifier.padding(horizontal = 28.dp, vertical = 4.dp),
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    confirmation?.let { edit ->
        val rotate = edit == ConnectionEdit.Rotate
        val only = snapshot.localOnly(edit) && !snapshot.localOnly()
        val (title, body, action) = when {
            rotate -> Triple(R.string.remote_access_rotate_confirm_title, R.string.remote_access_rotate_confirm_message, R.string.remote_access_rotate_confirm)
            edit is ConnectionEdit.Select -> Triple(R.string.engine_card_ask, R.string.engine_card_handover, R.string.engine_card_change)
            edit == ConnectionEdit.Direct(true) -> Triple(R.string.local_network_windows_title, R.string.local_network_windows_message, R.string.local_network_turn_on)
            only -> Triple(R.string.engine_card_last, R.string.engine_card_away, R.string.engine_card_disable)
            edit is ConnectionEdit.Direct -> Triple(R.string.engine_card_cut_near, R.string.engine_card_lose_near, R.string.engine_card_disable)
            else -> Triple(R.string.engine_card_cut_far, R.string.engine_card_lose_far, R.string.engine_card_disable)
        }
        ConfirmationDialog(
            title = stringResource(title), message = stringResource(body), confirm = stringResource(action),
            dismiss = stringResource(R.string.cancel),
            destructive = only || rotate,
            onConfirm = { confirmation = null; apply(snapshot, edit) },
            onDismiss = { confirmation = null; reset++ },
        )
    }
}

@Composable
private fun RelayPicker(remote: TunnelSettings, editable: Boolean, request: (ConnectionEdit) -> Unit) {
    val relay = remote.relay ?: return
    val enabled = editable && !remote.fixed
    var entering by remember(relay) { mutableStateOf(false) }
    Column {
        DropdownRow(stringResource(R.string.remote_access_relay), listOf(
            MenuChoice(stringResource(R.string.app_name), relay.kind == RelayKind.Koecode, onClick = if (!enabled) null else ({
                entering = false
                if (relay.kind != RelayKind.Koecode) request(ConnectionEdit.Select(Relay(RelayKind.Koecode)))
            })),
            MenuChoice(stringResource(R.string.remote_access_own), relay.kind == RelayKind.Own, onClick = if (!enabled) null else ({ entering = true })),
        ), detail = stringResource(R.string.engine_card_relay_hint))
        if (remote.fixed) Hint(R.string.remote_access_fixed)
        if (relay.kind == RelayKind.None) Hint(R.string.remote_access_none_hint)
        if (relay.kind == RelayKind.Own || entering) {
            var url by rememberSaveable(relay.url) { mutableStateOf(relay.url.orEmpty()) }
            val valid = validRelayUrl(url.trim())
            OutlinedTextField(url, { url = it }, singleLine = true, enabled = enabled, modifier = Modifier.fillMaxWidth(),
                label = { Text(stringResource(R.string.remote_access_url)) }, isError = !valid && url.isNotBlank(),
                supportingText = { if (!valid && url.isNotBlank()) Text(stringResource(R.string.remote_access_url_invalid)) })
            TextButton(colors = connectionButtonColors(), onClick = { request(ConnectionEdit.Select(Relay(RelayKind.Own, url.trim()))) },
                enabled = enabled && valid && url.trim() != relay.url) { Text(stringResource(R.string.save)) }
        }
    }
}

private fun SettingsResult.label() = when (this) {
    SettingsResult.Denied -> R.string.connection_settings_denied
    SettingsResult.Lost -> R.string.connection_settings_lost
    SettingsResult.ReadFailed -> R.string.connection_settings_read_failed
    SettingsResult.InvalidAddress -> R.string.local_network_address_invalid
    SettingsResult.InvalidUrl -> R.string.remote_access_url_invalid
    SettingsResult.RelayFailed -> R.string.remote_access_relay_failed
    SettingsResult.DirectFailed -> R.string.local_network_set_failed
    SettingsResult.RemoteFailed -> R.string.remote_access_set_failed
    SettingsResult.RotateFailed -> R.string.remote_access_rotate_failed
    SettingsResult.Rotated -> R.string.remote_access_rotated
}
