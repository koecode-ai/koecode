// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.processes

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.FailedState
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.rememberProblemSnackbar
import ai.koecode.android.feature.terminal.TerminalBackground
import ai.koecode.koewire.ProjectProcess
import ai.koecode.testtags.ProcessTestTags
import ai.koecode.ui.LoadingState
import ai.koecode.ui.scaffoldContent
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/**
 * One process (the iPhone's `ProcessOutputScreen`): its name and its «⋯» on top;
 * a centred «Arrancar» while it was never started, its terminal otherwise ([terminal], filling the screen
 * above the keyboard). A process that is removed closes it; a list that did not load shows «Reintentar». [onRestart] hears «Reiniciar» from the menu
 * (the terminal stays for the new run), [onRestartFailed] that it did not go.
 */
@Composable
fun ProcessScreen(
    viewModel: ProcessesViewModel,
    processId: String,
    onBack: () -> Unit,
    onRestart: () -> Unit = {},
    onRestartFailed: () -> Unit = {},
    terminal: @Composable (ProjectProcess, Modifier) -> Unit = { _, modifier -> Box(modifier.background(TerminalBackground)) },
) {
    val page by viewModel.page.collectAsStateWithLifecycle()
    val snackbar = rememberProblemSnackbar(viewModel)
    var deleting by remember { mutableStateOf<ProjectProcess?>(null) }
    val shown = page.shown(processId)
    val process = shown.loaded
    val gone = shown is Loadable.Loaded && process == null

    LaunchedEffect(gone) { if (gone) onBack() }

    KcScaffold(
        topBar = {
            BackTopBar(
                title = process?.name.orEmpty(),
                onBack = onBack,
                actions = { if (process != null) ProcessMenu(process, viewModel, page.canAct, onDelete = { deleting = it }, onRestart = onRestart, onRestartFailed = onRestartFailed) },
            )
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        val modifier = Modifier.scaffoldContent(padding).fillMaxSize()
        when {
            shown == Loadable.Failed -> FailedState(stringResource(R.string.processes_load_failed), viewModel::retry, modifier)
            process == null -> LoadingState(stringResource(R.string.loading), modifier)
            process.phase == ProcessPhase.Idle -> Box(modifier, contentAlignment = Alignment.Center) {
                Button(onClick = { viewModel.start(process) }, enabled = page.canAct, modifier = Modifier.testTag(ProcessTestTags.START)) {
                    Icon(Icons.Filled.PlayArrow, contentDescription = null)
                    Text(text = stringResource(R.string.process_start), modifier = Modifier.padding(start = 6.dp))
                }
            }
            else -> terminal(process, modifier)
        }
    }

    ProcessDialogs(viewModel, deleting, onDeleteDone = { deleting = null })
}
