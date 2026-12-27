// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.connection

import ai.koecode.android.feature.common.settingsFrame
import ai.koecode.android.feature.common.settingsScroll

import ai.koecode.android.feature.common.SettingsGroup
import ai.koecode.android.feature.common.SettingsRow
import ai.koecode.android.feature.common.ValueRow
import ai.koecode.connection.ConnectionReason
import androidx.compose.material3.AlertDialog

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.formatMillis
import ai.koecode.android.feature.common.NoticeContent
import ai.koecode.android.feature.common.NoticeMark
import ai.koecode.android.feature.common.explain
import ai.koecode.connection.engine.ConfirmedPath
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.connection.engine.DirectRoute
import ai.koecode.connection.engine.DirectRoutes
import ai.koecode.state.EngineStore
import androidx.compose.foundation.clickable
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Dns
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.testtags.EngineDetailTestTags
import ai.koecode.ui.ConfirmationDialog
import androidx.compose.foundation.layout.imePadding
import ai.koecode.ui.theme.KcScaffold
import android.text.format.DateUtils
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.delay

@Composable
fun EngineDetailScreen(
    engineId: String,
    store: EngineStore?,
    onPair: (String) -> Unit,
    hosts: EnginesViewModel,
    onBack: () -> Unit,
    onSignIn: () -> Unit = {},
    requestUnpair: Boolean = false,
) {
    val rows by hosts.hosts.collectAsStateWithLifecycle()
    val hidden by hosts.hidden.collectAsStateWithLifecycle()
    val row = rows.firstOrNull { it.engine.id == engineId }
    val hiddenEngine = hidden.firstOrNull { it.id == engineId }
    // Unpaired (here, or by the host meanwhile): nothing left to show.
    val gone = row == null && hiddenEngine == null
    LaunchedEffect(gone) { if (gone) onBack() }
    if (row == null) {
        if (hiddenEngine != null) HiddenEngineDetail(hiddenEngine, hosts, onBack, onSignIn)
        return
    }
    val (engine, state) = row
    val pageState = androidx.compose.runtime.saveable.rememberSaveableStateHolder()
    val history = store?.pathHistory
    val path = history?.state?.collectAsStateWithLifecycle()?.value
    LaunchedEffect(history, state is ConnectionState.Connected) {
        if (history != null && state is ConnectionState.Connected) while (true) {
            history.refresh()
            delay(PATH_REFRESH_MS)
        }
    }

    val snackbar = remember { SnackbarHostState() }
    val savedText = stringResource(R.string.host_remote_saved)
    val notSavedText = stringResource(R.string.host_remote_not_saved)
    val unpairFailedText = stringResource(R.string.host_unpair_failed)
    var confirmUnpair by rememberSaveable { mutableStateOf(requestUnpair) }
    LaunchedEffect(hosts) {
        hosts.remoteSaved.collect { saved -> snackbar.showSnackbar(if (saved) savedText else notSavedText) }
    }
    LaunchedEffect(hosts) {
        hosts.unpairFailed.collect { snackbar.showSnackbar(unpairFailedText) }
    }

    pageState.SaveableStateProvider(engineId) {
        KcScaffold(
            topBar = { BackTopBar(title = engine.name, onBack = onBack) },
            snackbarHost = { SnackbarHost(snackbar) },
        ) { padding ->
            Column(
                modifier = Modifier
                    .settingsFrame(padding).imePadding().settingsScroll(),
            ) {
                if (state is ConnectionState.Connected && store != null) {
                    val session = store.link.session.collectAsStateWithLifecycle().value
                    val snapshot by store.connectionSettings.collectAsStateWithLifecycle()
                    if (session != null) EngineControls(engine, session, path) else ConnectionRow(row.notice, path)
                    ConnectionGroups(engine, snapshot, state.route, state.info.engine?.os, store::editConnections)
                } else {
                    OfflineEngine(engine, row.notice, hosts::connect, onPair) { hosts.setRemoteHost(engineId, it) }
                }
                UnlinkCard { confirmUnpair = true }
            }
        }
    }

    if (confirmUnpair) {
        ConfirmUnpair(engine.name, { confirmUnpair = false }) { hosts.unpair(engineId) }
    }
}

/**
 * An engine out of view without Pro: why it is not used, what the phone keeps of it, «Sign in» (Settings › Account,
 * never a purchase) and «Unpair». Nothing of it can be edited or connected.
 */
@Composable
private fun HiddenEngineDetail(engine: PairedEngine, hosts: EnginesViewModel, onBack: () -> Unit, onSignIn: () -> Unit) {
    val snackbar = remember { SnackbarHostState() }
    val unpairFailedText = stringResource(R.string.host_unpair_failed)
    var confirmUnpair by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(hosts) {
        hosts.unpairFailed.collect { snackbar.showSnackbar(unpairFailedText) }
    }

    KcScaffold(
        topBar = { BackTopBar(title = engine.name, onBack = onBack) },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        Column(
            modifier = Modifier
                .settingsFrame(padding).imePadding().settingsScroll(),
        ) {
            SettingsGroup(
                stringResource(R.string.engine), Icons.Filled.Dns,
                footer = stringResource(R.string.engines_needs_pro_hint),
            ) {
                ValueRow(stringResource(R.string.engine_settings_name), engine.name, null)
                ValueRow(stringResource(R.string.status), stringResource(R.string.engines_state_needs_pro), null,
                    modifier = Modifier.testTag(EngineDetailTestTags.NEEDS_PRO))
                ValueRow(stringResource(R.string.engines_add_address),
                    engine.displayAddress() ?: stringResource(R.string.engines_remote_access), null)
                LastConnectionRow(engine)
                TextButton(onClick = onSignIn, modifier = Modifier.padding(horizontal = 8.dp).testTag(EngineDetailTestTags.SIGN_IN)) {
                    Text(stringResource(R.string.engines_needs_pro_sign_in))
                }
            }

            UnlinkCard { confirmUnpair = true }
        }
    }

    if (confirmUnpair) {
        ConfirmUnpair(engine.name, { confirmUnpair = false }) { hosts.unpair(engine.id) }
    }
}

/** How often the detail reads the tunnel's path again while it is open. */
private const val PATH_REFRESH_MS = 2_000L

@Composable
private fun ConfirmUnpair(name: String, onDismiss: () -> Unit, onUnpair: () -> Unit) {
    ConfirmationDialog(
        title = stringResource(R.string.engine_card_unlink_title, name),
        message = stringResource(R.string.engine_card_again),
        confirm = stringResource(R.string.unpair),
        dismiss = stringResource(R.string.cancel),
        onConfirm = {
            onDismiss()
            onUnpair()
        },
        onDismiss = onDismiss,
        destructive = true,
    )
}

@Composable
private fun LastConnectionRow(engine: PairedEngine) {
    ValueRow(stringResource(R.string.engine_page_last_connected),
        engine.lastConnectedAt?.let { formatDate(it) } ?: stringResource(R.string.engines_never_connected), null)
}

private fun PairedEngine.displayAddress() =
    (routes.additional ?: routes.candidate ?: routes.rows.firstOrNull())?.display()

@Composable
internal fun RemoteHost(engine: PairedEngine, onSave: (String?) -> Unit) {
    val manual = engine.routes.additional ?: engine.routes.candidate
    val address = engine.displayAddress()
    var editing by rememberSaveable(engine.id) { mutableStateOf(false) }
    SettingsRow(
        headlineContent = { Text(stringResource(R.string.engines_add_address)) },
        supportingContent = { Text(address ?: stringResource(R.string.host_none)) },
        trailingContent = { TextButton(onClick = { editing = true }) { Text(stringResource(R.string.engine_card_window_change)) } },
    )
    if (!editing) return
    val saved = address.orEmpty()
    var text by rememberSaveable(saved) { mutableStateOf(saved) }
    val invalid = text.isNotBlank() && DirectRoutes.additional(text, engine.port) == null
    val changed = !invalid && text.trim() != saved && (manual != null || text.isNotBlank())
    fun save() {
        if (!changed) return
        editing = false
        onSave(text.ifBlank { null })
    }
    AlertDialog(
        onDismissRequest = { editing = false },
        title = { Text(stringResource(R.string.engines_add_address)) },
        text = {
            OutlinedTextField(
                value = text,
                onValueChange = { text = it.trim() },
                label = { Text(text = stringResource(R.string.engines_add_address)) },
                isError = invalid,
                supportingText = { Text(stringResource(if (invalid) R.string.local_network_address_invalid else R.string.engine_page_addresses_footer)) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { save() }),
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
            )
        },
        confirmButton = { TextButton(onClick = ::save, enabled = changed) { Text(stringResource(R.string.save)) } },
        dismissButton = { TextButton(onClick = { editing = false }) { Text(stringResource(R.string.cancel)) } },
    )
}

@Composable
private fun formatDate(millis: Long): String = formatMillis(
    millis,
    DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_SHOW_TIME or DateUtils.FORMAT_SHOW_YEAR or DateUtils.FORMAT_ABBREV_MONTH,
)

@Composable
internal fun Hint(label: Int) {
    Text(stringResource(label), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

internal fun DirectRoute.display() = if (':' in host) "[$host]:$port" else "$host:$port"

@Composable
internal fun ConnectionRow(notice: ConnectionNotice?, path: ConfirmedPath?) {
    SettingsRow(
        headlineContent = { Text(stringResource(R.string.engine_page_connection)) },
        modifier = Modifier.testTag(EngineDetailTestTags.OVERVIEW),
        trailingContent = {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                NoticeMark(notice)
                Text(stringResource(connectionRouteLabel(path)))
            }
        },
    )
}

@Composable
internal fun OfflineEngine(
    engine: PairedEngine,
    notice: ConnectionNotice?,
    onRetry: (String) -> Unit,
    onPair: (String) -> Unit,
    onSave: (String?) -> Unit,
) {
    val failure = notice as? ConnectionNotice.Failed
    val offline = notice == ConnectionNotice.Disconnected || failure?.reason == ConnectionReason.Unreachable
    SettingsGroup(stringResource(R.string.engine), Icons.Filled.Dns) {
        val status = if (failure != null) stringResource(R.string.engine_offline) else connectionStateText(notice)
        ValueRow(stringResource(R.string.status), status, null,
            modifier = Modifier.testTag(EngineDetailTestTags.OVERVIEW))
        if (offline) RemoteHost(engine, onSave)
        LastConnectionRow(engine)
        if (offline) {
            TextButton(onClick = { onRetry(engine.id) }, modifier = Modifier.padding(horizontal = 8.dp)) {
                Text(stringResource(R.string.retry))
            }
            TextButton(onClick = { onPair(engine.id) }, modifier = Modifier.padding(horizontal = 8.dp)) {
                Text(stringResource(R.string.engine_card_pair))
            }
        } else failure?.explain(engine.id, engine.name)?.let {
            NoticeContent(it, onRetry, onPair, showName = false,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp))
        }
    }
}

@Composable
internal fun UnlinkCard(onClick: () -> Unit) {
    SettingsGroup {
        SettingsRow(
            headlineContent = { Text(stringResource(R.string.engine_card_unlink), color = MaterialTheme.colorScheme.error) },
            modifier = Modifier.clickable(onClick = onClick).testTag(EngineDetailTestTags.UNPAIR),
        )
    }
}
