// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.mcp

import ai.koecode.android.feature.common.settingsFrame
import ai.koecode.android.feature.common.settingsScroll

import ai.koecode.android.R
import ai.koecode.android.common.problemText
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.EnginePicker
import ai.koecode.android.feature.common.SettingsEngine
import ai.koecode.android.feature.common.SettingsGroup
import ai.koecode.android.feature.common.SettingsRow
import ai.koecode.android.feature.common.settingsWarningColor
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.McpServer
import ai.koecode.koewire.McpTransport
import ai.koecode.state.EngineView
import ai.koecode.ui.ConfirmationDialog
import ai.koecode.ui.EmptyState
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.launch

@Composable
internal fun McpScreen(model: McpModel, hidden: List<String>, onHelp: () -> Unit, onBack: () -> Unit) {
    val client by model.client.collectAsStateWithLifecycle()
    val engines = client.engines
    val current = model.selected?.let(client::engine) ?: engines.firstOrNull { it.isConnected } ?: engines.firstOrNull()
    KcScaffold(topBar = { BackTopBar(title = stringResource(R.string.mcp_servers_title), onBack = onBack, onHelp = onHelp) }) { padding ->
        Column(Modifier.settingsFrame(padding)) {
            if (!model.loadedSelection) return@Column
            if (current == null) {
                EmptyState(message = stringResource(R.string.agents_no_engine))
                return@Column
            }
            if (engines.size + hidden.size > 1) {
                EnginePicker(
                    engines.map { SettingsEngine(it.engineId, it.name, it.isConnected) },
                    current.engineId, hidden, "mcp-engine", allowOffline = true, onSelect = model::select,
                )
            }
            key(current.engineId) {
                val title = stringResource(R.string.settings_engine_title, stringResource(R.string.mcp_servers_title), current.name)
                val page = remember { model.page(current.engineId) }
                if (!current.isConnected) {
                    SettingsGroup(title, Icons.Filled.Power) {
                        Text(stringResource(R.string.engine_remedy_unreachable),
                            Modifier.padding(16.dp).testTag("mcp-unavailable"), color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                } else {
                    Servers(current, page, title)
                }
            }
        }
    }
}

@Composable
private fun Servers(engine: EngineView, page: McpPage, title: String) {
    val scope = rememberCoroutineScope()
    var edit by remember { mutableStateOf<McpServer?>(null) }
    var adding by remember { mutableStateOf(false) }
    var restart by remember { mutableStateOf<Set<String>?>(null) }
    LifecycleResumeEffect(page) {
        val load = scope.launch { page.load() }
        onPauseOrDispose { load.cancel() }
    }
    Column(Modifier.fillMaxSize().settingsScroll()) {
        page.problem?.let {
            Text(LocalResources.current.problemText(it), Modifier.padding(horizontal = 16.dp), color = MaterialTheme.colorScheme.error)
            TextButton(onClick = { scope.launch { page.load() } }) { Text(stringResource(R.string.retry)) }
        }
        val data = page.data
        if (data == null) {
            if (page.problem == null) CircularProgressIndicator(Modifier.padding(16.dp))
            return@Column
        }
        val pending = data.pendingSessionIds.orEmpty().filter {
            engine.state.sessions[it]?.status == ai.koecode.koewire.SessionStatus.Running
        }
        if (pending.isNotEmpty()) {
            val idle = pending.filter(engine::idle).toSet()
            SettingsGroup(stringResource(R.string.mcp_pending), Icons.Filled.Refresh) {
                Column(Modifier.padding(horizontal = 16.dp, vertical = 12.dp).testTag("mcp-pending")) {
                    Text(stringResource(R.string.mcp_pending_title))
                    Detail(stringResource(R.string.mcp_pending_detail))
                    if (idle.size < pending.size) Warning(R.string.mcp_pending_busy)
                    TextButton(onClick = { restart = idle }, enabled = !page.working && idle.isNotEmpty()) {
                        Text(stringResource(R.string.mcp_pending_action))
                    }
                }
            }
        }
        SettingsGroup(title, Icons.Filled.Power) {
            SettingsRow(
                headlineContent = { Text(stringResource(R.string.app_name)) },
                supportingContent = { Detail(stringResource(R.string.mcp_builtin_services)) },
                trailingContent = { Text(stringResource(R.string.mcp_builtin_active)) },
            )
            for (row in data.servers) {
                SettingsRow(
                    headlineContent = { Text(row.name) },
                    modifier = Modifier.clickable(enabled = !page.working) { edit = row }.testTag("mcp-row-" + row.name),
                    supportingContent = {
                        Column {
                            Address(row)
                            if (!row.missingValues.isNullOrEmpty()) Warning(R.string.mcp_missing_value)
                            if (!row.agentsSkipping.isNullOrEmpty()) {
                                val agents = row.agentsSkipping.orEmpty().joinToString { provider ->
                                    when (provider) {
                                        AgentProvider.ClaudeCode -> "Claude Code"
                                        AgentProvider.Codex -> "Codex"
                                        AgentProvider.Opencode -> "OpenCode"
                                        AgentProvider.Acp -> "ACP"
                                        else -> provider.rawValue
                                    }
                                }
                                Warning(if (row.definition.type == McpTransport.Sse) R.string.mcp_agents_skipping_sse
                                    else R.string.mcp_agents_skipping, agents)
                            }
                        }
                    },
                    trailingContent = {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(stringResource(R.string.mcp_global_edit), Modifier.padding(end = 8.dp),
                                color = MaterialTheme.colorScheme.primary)
                            Switch(checked = row.enabled, onCheckedChange = { scope.launch { page.toggle(row) } },
                                enabled = !page.working, modifier = Modifier.testTag("mcp-switch-" + row.name))
                        }
                    },
                )
            }
            TextButton(onClick = { adding = true }, enabled = !page.working, modifier = Modifier.padding(start = 6.dp).testTag("mcp-add")) {
                Icon(Icons.Filled.Add, null)
                Text(stringResource(R.string.mcp_global_add))
            }
        }
        Detail(stringResource(R.string.mcp_global_footer), Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
    }
    if (adding || edit != null) McpEditor(page, edit) { adding = false; edit = null }
    restart?.let { candidates ->
        ConfirmationDialog(title = stringResource(R.string.mcp_pending_question), message = stringResource(R.string.mcp_pending_busy),
            confirm = stringResource(R.string.mcp_pending_restart), dismiss = stringResource(R.string.cancel),
            onConfirm = { restart = null; scope.launch { page.restart(candidates) } }, onDismiss = { restart = null }, destructive = false)
    }
}

@Composable
internal fun Address(row: McpServer) {
    Text(row.definition.line(), fontFamily = FontFamily.Monospace, maxLines = 1, overflow = TextOverflow.MiddleEllipsis,
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
internal fun Detail(text: String, modifier: Modifier = Modifier) {
    Text(text, modifier, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
internal fun Warning(id: Int, vararg args: Any) {
    Text(stringResource(id, *args), style = MaterialTheme.typography.bodySmall, color = settingsWarningColor())
}
