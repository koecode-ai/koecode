// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.koe

import ai.koecode.android.R
import ai.koecode.android.common.problemText
import ai.koecode.android.feature.common.ValueRow
import ai.koecode.android.feature.sessions.AgentIconView
import ai.koecode.koewire.KoeAgentState
import ai.koecode.testtags.KoeSettingsTestTags
import ai.koecode.ui.ConfirmationDialog
import ai.koecode.ui.LoadingState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle

@Composable
fun KoeAgentSetting(viewModel: KoeSettingsViewModel, engineId: String) {
    val screen by viewModel.state.collectAsStateWithLifecycle()
    val problem by viewModel.problem.collectAsStateWithLifecycle()
    val confirming by viewModel.confirming.collectAsStateWithLifecycle()
    val resources = LocalResources.current
    LaunchedEffect(engineId) { viewModel.selectEngine(engineId) }
    if (screen.engineId != engineId) return
    AgentSection(screen.agent, screen.online, viewModel)
    problem?.let {
        AlertDialog(
            onDismissRequest = viewModel::dismissProblem,
            title = { Text(stringResource(R.string.koe_agent_change_failed)) },
            text = { Text(resources.problemText(it)) },
            confirmButton = { TextButton(onClick = viewModel::dismissProblem) { Text(stringResource(R.string.ok)) } },
        )
    }

    confirming?.let { row ->
        ConfirmationDialog(
            title = stringResource(R.string.koe_agent_confirm_title, row.name),
            message = stringResource(R.string.koe_agent_confirm_message, row.name),
            confirm = stringResource(R.string.koe_agent_confirm_change),
            dismiss = stringResource(R.string.cancel),
            onConfirm = viewModel::confirmAgent,
            onDismiss = viewModel::cancelAgent,
            modifier = Modifier.testTag(KoeSettingsTestTags.AGENT_CONFIRM),
            destructive = false,
        )
    }
}

// --- The agent -------------------------------------------------------------------------------------------

/** «Agente de Koe»: the agent Koe runs on, and the engine's list of the agents that could run it. */
@Composable
private fun AgentSection(section: KoeAgentSection, online: Boolean, viewModel: KoeSettingsViewModel) {
    when (section) {
        KoeAgentSection.Offline -> Note(stringResource(R.string.agents_offline))
        KoeAgentSection.Loading -> LoadingState(text = stringResource(R.string.koe_settings_loading))
        is KoeAgentSection.Ready -> {
            var picking by rememberSaveable { mutableStateOf(false) }
            val current = section.field.current
            ValueRow(
                title = stringResource(R.string.koe_agent_field),
                detail = stringResource(R.string.agents_koe_hint),
                value = current?.let { row -> listOfNotNull(row.name, stateText(row.state)).joinToString(" · ") }
                    ?: stringResource(R.string.koe_agent_none),
                enabled = online,
                onClick = { picking = true },
                modifier = Modifier.testTag(KoeSettingsTestTags.AGENT),
            )
            if (current != null && section.field.blocked) {
                Note(stringResource(R.string.koe_agent_blocked, current.name, stateText(current.state).orEmpty()))
            }
            if (picking) {
                AgentPicker(section.field, onPick = viewModel::pickAgent, onDismiss = { picking = false })
            }
        }
    }
}

/** The engine's list, in its order: the agents it marks unavailable show with their state and cannot be chosen. */
@Composable
private fun AgentPicker(field: KoeAgentField, onPick: (String) -> Unit, onDismiss: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(text = stringResource(R.string.koe_agent_field)) },
        text = {
            Column(modifier = Modifier.heightIn(max = 420.dp).verticalScroll(rememberScrollState())) {
                field.rows.forEach { row ->
                    val chosen = row.id == field.current?.id
                    ListItem(
                        headlineContent = { Text(text = row.name) },
                        supportingContent = stateText(row.state)?.let { text -> { Text(text = text) } },
                        leadingContent = { AgentIconView(row.icon) },
                        trailingContent = if (chosen) {
                            { RadioButton(selected = true, onClick = null) }
                        } else {
                            null
                        },
                        modifier = Modifier
                            .fillMaxWidth()
                            .semantics(mergeDescendants = true) {}
                            .clickable(enabled = row.choosable && !chosen, role = Role.RadioButton) {
                                onPick(row.id)
                                onDismiss()
                            }
                            .testTag(KoeSettingsTestTags.agent(row.id)),
                    )
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text(text = stringResource(R.string.cancel)) } },
    )
}

/** Why an agent cannot run Koe now, as the engine says it; null for an available one. */
@Composable
private fun stateText(state: KoeAgentState): String? = when (state) {
    KoeAgentState.Available -> null
    KoeAgentState.NotInstalled -> stringResource(R.string.agent_state_not_installed)
    KoeAgentState.SignedOut -> stringResource(R.string.agent_state_signed_out)
    KoeAgentState.NotEligible -> stringResource(R.string.koe_agent_state_not_eligible)
    is KoeAgentState.Unknown -> state.raw
}

@Composable
private fun Note(text: String) {
    Text(
        text = text,
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(horizontal = 16.dp, vertical = 6.dp),
    )
}
