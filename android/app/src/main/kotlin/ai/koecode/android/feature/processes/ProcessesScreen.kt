// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.processes

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.FailedState
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.rememberProblemSnackbar
import ai.koecode.koewire.ProjectProcess
import ai.koecode.testtags.ProcessesTestTags
import ai.koecode.ui.EmptyState
import ai.koecode.ui.LoadingState
import ai.koecode.ui.StatusDot
import ai.koecode.ui.monospaced
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/**
 * The project's processes (the iPhone's `RemoteProjectProcessesView`): a row per
 * process with its state, its quick start/stop and its «⋯»; tapping one opens its terminal ([onOpen]).
 * «+» adds one.
 */
@Composable
fun ProcessesScreen(viewModel: ProcessesViewModel, onOpen: (ProjectProcess) -> Unit, onBack: () -> Unit) {
    val page by viewModel.page.collectAsStateWithLifecycle()
    val snackbar = rememberProblemSnackbar(viewModel)
    var deleting by remember { mutableStateOf<ProjectProcess?>(null) }

    KcScaffold(
        topBar = {
            BackTopBar(
                title = stringResource(R.string.project_tab_processes),
                onBack = onBack,
                actions = {
                    IconButton(onClick = viewModel::add, enabled = page.canAct, modifier = Modifier.testTag(ProcessesTestTags.ADD)) {
                        Icon(Icons.Filled.Add, contentDescription = stringResource(R.string.process_add))
                    }
                },
            )
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        val modifier = Modifier.padding(padding)
        when (val content = page.content) {
            Loadable.Loading -> LoadingState(stringResource(R.string.processes_loading), modifier)
            Loadable.Failed -> FailedState(stringResource(R.string.processes_load_failed), viewModel::retry, modifier)
            is Loadable.Loaded -> if (content.value.isEmpty()) {
                EmptyState(message = stringResource(R.string.processes_empty), modifier = modifier)
            } else {
                LazyColumn(modifier = modifier.fillMaxSize().testTag(ProcessesTestTags.LIST)) {
                    items(content.value, key = { it.id }) { process ->
                        ProcessRow(process, page.canAct, viewModel, onOpen = { onOpen(process) }, onDelete = { deleting = it })
                        HorizontalDivider()
                    }
                }
            }
        }
    }

    ProcessDialogs(viewModel, deleting, onDeleteDone = { deleting = null })
}

/**
 * A process as the iPhone's row: its state's dot, its name (red when it failed), its state, its command
 * in one monospaced line, the quick stop / start (not while stopping) and its «⋯».
 */
@Composable
private fun ProcessRow(
    process: ProjectProcess,
    canAct: Boolean,
    viewModel: ProcessesViewModel,
    onOpen: () -> Unit,
    onDelete: (ProjectProcess) -> Unit,
) {
    val phase = process.phase
    val failed = phase == ProcessPhase.Failed
    Row(
        modifier = Modifier.fillMaxWidth().clickable(onClick = onOpen).padding(start = 16.dp, end = 4.dp).testTag(ProcessesTestTags.row(process.id)),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        StatusDot(processColor(phase))
        Column(modifier = Modifier.weight(1f).padding(vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                text = process.name,
                style = MaterialTheme.typography.bodyLarge,
                fontWeight = FontWeight.Medium,
                color = if (failed) MaterialTheme.colorScheme.error else Color.Unspecified,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = processStateText(process),
                style = MaterialTheme.typography.bodySmall,
                color = if (failed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Text(
                text = process.command,
                style = MaterialTheme.typography.labelSmall.monospaced,
                color = MaterialTheme.colorScheme.outline,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        val alive = phase.isAlive
        IconButton(
            onClick = { viewModel.toggle(process) },
            enabled = canAct && phase != ProcessPhase.Stopping,
        ) {
            val label = stringResource(if (alive) R.string.process_stop else R.string.process_start)
            if (alive) Icon(painterResource(R.drawable.ic_stop), contentDescription = label) else Icon(Icons.Filled.PlayArrow, contentDescription = label)
        }
        ProcessMenu(process, viewModel, canAct, onDelete)
    }
}
