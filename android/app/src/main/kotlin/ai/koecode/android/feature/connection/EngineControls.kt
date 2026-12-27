// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.connection

import ai.koecode.connection.engine.ConfirmedPath
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.android.feature.sessions.systemColor
import androidx.compose.foundation.background
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.filled.Check
import androidx.compose.ui.Alignment
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.foundation.clickable
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Dns

import ai.koecode.android.R
import ai.koecode.android.feature.common.*
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.call
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.connection.tls.Spki
import ai.koecode.koewire.*
import androidx.compose.material3.Text
import ai.koecode.ui.ConfirmationDialog
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private val colors = mapOf(
    EngineColor.Blue to R.string.engine_color_blue, EngineColor.Teal to R.string.engine_color_teal,
    EngineColor.Purple to R.string.engine_color_purple, EngineColor.Orange to R.string.engine_color_orange,
    EngineColor.Pink to R.string.engine_color_pink, EngineColor.Indigo to R.string.engine_color_indigo,
    EngineColor.Mint to R.string.engine_color_mint, EngineColor.Brown to R.string.engine_color_brown,
)

@Composable
internal fun EngineControls(engine: PairedEngine, session: ProtocolSession, path: ConfirmedPath?) = key(session) {
    val scope = rememberCoroutineScope()
    var pending by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf<Int?>(null) }
    var status by remember { mutableStateOf<EngineUpdateStatusResult?>(null) }
    var unavailable by remember { mutableStateOf(false) }
    var name by remember(engine.name) { mutableStateOf(engine.name) }
    var editing by remember(engine.name) { mutableStateOf(false) }
    var restart by remember { mutableStateOf(false) }
    val info = session.host.engine
    val focus = LocalFocusManager.current
    LaunchedEffect(session) {
        try {
            status = session.call(RpcMethods.EngineUpdateStatus, EngineUpdateStatusParams())
        } catch (e: CancellationException) { throw e }
        catch (_: Exception) { unavailable = true }
    }
    fun submit(action: suspend () -> Unit) {
        if (pending) return
        pending = true
        message = null
        scope.launch {
            try { action() }
            catch (e: CancellationException) { throw e }
            catch (_: Exception) {
                name = engine.name
                message = R.string.engine_mobile_failed
            } finally { pending = false }
        }
    }
    fun save() {
        focus.clearFocus()
        editing = false
        if (name != engine.name) submit {
            name = session.call(RpcMethods.EngineRename, EngineRenameParams(name.trim())).engine.engineName
        }
    }
    SettingsGroup(stringResource(R.string.engine), Icons.Filled.Dns) {
        SettingsRow(
            headlineContent = { Text(stringResource(R.string.engine_settings_name)) },
            trailingContent = { Text(name, Modifier.widthIn(max = 200.dp)) },
            modifier = Modifier.clickable(enabled = !pending) { editing = true },
        )
        if (editing) {
            fun cancel() { name = engine.name; editing = false }
            AlertDialog(
                onDismissRequest = ::cancel,
                title = { Text(stringResource(R.string.engine_settings_name)) },
                text = {
                    OutlinedTextField(name, { name = it }, singleLine = true,
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                        keyboardActions = KeyboardActions(onDone = { save() }))
                },
                confirmButton = { TextButton(onClick = ::save, enabled = name != engine.name) { Text(stringResource(R.string.save)) } },
                dismissButton = { TextButton(onClick = ::cancel) { Text(stringResource(R.string.cancel)) } },
            )
        }
        SettingsRow(
            headlineContent = { Text(stringResource(R.string.engine_color)) },
            supportingContent = {
                Row(Modifier.fillMaxWidth().selectableGroup()) {
                    EngineColor.knownCases.forEach { color ->
                        val label = stringResource(colors.getValue(color))
                        val tint = requireNotNull(color.systemColor()).current
                        val selected = color == engine.color
                        Surface(
                            selected = selected,
                            enabled = !pending,
                            onClick = {
                                if (!selected) submit { session.call(RpcMethods.EngineSetColor, EngineSetColorParams(color)) }
                            },
                            color = Color.Transparent,
                            shape = CircleShape,
                            modifier = Modifier.weight(1f).height(48.dp).semantics {
                                contentDescription = label
                                role = Role.RadioButton
                            },
                        ) {
                            Box(contentAlignment = Alignment.Center) {
                                Box(Modifier.size(28.dp).background(tint, CircleShape), contentAlignment = Alignment.Center) {
                                    if (selected) Icon(Icons.Filled.Check, null, Modifier.size(18.dp),
                                        tint = if (tint.luminance() > 0.18f) Color.Black else Color.White)
                                }
                            }
                        }
                    }
                }
            },
        )
        ConnectionRow(ConnectionNotice.Connected, path)
        SettingsRow({ Text(stringResource(R.string.engine_version_label)) },
            supportingContent = { info?.let { Text(listOf(it.os, it.arch).joinToString(" · ")) } },
            trailingContent = { Text(info?.engineVersion ?: session.host.appVersion) })
        SettingsRow({ Text(stringResource(R.string.engines_add_fingerprint)) },
            supportingContent = { Hint(R.string.engine_card_pin) },
            trailingContent = { SelectionContainer { Text(Spki.shortFingerprint(engine.spkiSha256)) } })
        if (unavailable) Hint(R.string.engine_card_old)
        status?.let { current ->
            val summary = when {
                current.applying == true -> R.string.engine_update_applying
                current.waitingIdle == true -> R.string.engine_update_waiting_idle
                current.disabled == EngineUpdateDisabled.ManagedByApp -> R.string.engine_update_disabled_managed_by_app
                current.disabled == EngineUpdateDisabled.DevBuild -> R.string.engine_update_disabled_dev_build
                current.disabled != null -> R.string.engine_update_disabled_unknown
                current.available != null -> R.string.engine_update_available
                current.lastError != null -> R.string.engine_update_error_other
                current.lastCheckAt == null -> R.string.engine_update_never_checked
                else -> R.string.engine_update_up_to_date
            }
            SettingsRow({ Text(stringResource(summary)) }, trailingContent = {
                if (summary == R.string.engine_update_available) TextButton(enabled = !pending, onClick = {
                    submit {
                        val result = session.call(RpcMethods.EngineUpdateApply, EngineUpdateApplyParams())
                        message = when (result.outcome) {
                            EngineUpdateOutcome.Scheduled -> R.string.engine_update_waiting_idle
                            EngineUpdateOutcome.Now -> R.string.engine_update_applying
                            else -> R.string.engine_update_outcome_other
                        }
                    }
                }) { Text(stringResource(R.string.update) + " " + current.available) }
            })
        }
        TextButton(onClick = { restart = true }, enabled = !pending, modifier = Modifier.padding(horizontal = 8.dp)) {
            Text(stringResource(R.string.engine_card_restart))
        }
        if (pending) LinearProgressIndicator()
        message?.let { Text(stringResource(it), Modifier.padding(16.dp)) }
    }
    if (restart) ConfirmationDialog(
        title = stringResource(R.string.engine_restart_confirm_title),
        message = stringResource(R.string.engine_restart_confirm_message),
        confirm = stringResource(R.string.engine_restart_confirm_button), dismiss = stringResource(R.string.cancel),
        destructive = true, onDismiss = { restart = false }, onConfirm = {
            restart = false
            submit {
                val result = session.call(RpcMethods.EngineRestartWhenIdle, EngineRestartWhenIdleParams(force = true))
                message = if (result.outcome == EngineUpdateOutcome.Now) R.string.engine_restart_outcome_now
                    else R.string.engine_restart_outcome_scheduled
            }
        })
}
