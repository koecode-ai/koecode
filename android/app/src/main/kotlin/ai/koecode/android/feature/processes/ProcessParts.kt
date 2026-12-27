// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.processes

import ai.koecode.android.R
import ai.koecode.android.feature.common.engineRefusalText
import ai.koecode.android.feature.common.problemText
import ai.koecode.android.feature.common.rememberLinks
import ai.koecode.koewire.ProjectProcess
import ai.koecode.testtags.ProcessesTestTags
import ai.koecode.ui.ConfirmationDialog
import ai.koecode.ui.FormSheet
import ai.koecode.ui.MenuButton
import ai.koecode.ui.monospaced
import ai.koecode.ui.theme.KcColors
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/** The iPhone's colours of a state (`ProjectProcessStateStyle`): running green, stopping orange, failed red, the rest grey. */
@Composable
fun processColor(phase: ProcessPhase): Color = when (phase) {
    ProcessPhase.Running -> KcColors.StatusOnline
    ProcessPhase.Stopping -> KcColors.StatusPending
    ProcessPhase.Failed -> KcColors.StatusError
    ProcessPhase.Idle, ProcessPhase.Stopped, ProcessPhase.Finished -> MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.5f)
}

/** «Sin arrancar», «En marcha», «Parando…», «Parado», «Terminado», «Falló (código N)». */
@Composable
fun processStateText(process: ProjectProcess): String = when (process.phase) {
    ProcessPhase.Idle -> stringResource(R.string.process_state_idle)
    ProcessPhase.Running -> stringResource(R.string.process_state_running)
    ProcessPhase.Stopping -> stringResource(R.string.process_state_stopping)
    ProcessPhase.Stopped -> stringResource(R.string.process_state_stopped)
    ProcessPhase.Finished -> stringResource(R.string.process_state_finished)
    ProcessPhase.Failed -> stringResource(R.string.process_state_failed, (process.exitCode ?: -1L).toInt())
}

/**
 * A process's «⋯» (the iPhone's `ProcessMenuItems`, on its row and on its terminal): «Parar» and
 * «Reiniciar» while alive, «Arrancar» otherwise, «Abrir en el navegador» with a URL, «Editar» and
 * «Eliminar» (asked by [onDelete]). Everything but the URL needs [canAct]. [onRestart] hears «Reiniciar»
 * before it goes, and [onRestartFailed] when it did not.
 */
@Composable
fun ProcessMenu(
    process: ProjectProcess,
    viewModel: ProcessesViewModel,
    canAct: Boolean,
    onDelete: (ProjectProcess) -> Unit,
    onRestart: () -> Unit = {},
    onRestartFailed: () -> Unit = {},
) {
    val links = rememberLinks()
    val phase = process.phase
    MenuButton(rememberVectorPainter(Icons.Filled.MoreVert), stringResource(R.string.process_actions), Modifier.testTag(ProcessesTestTags.menu(process.id))) {
        if (phase.isAlive) {
            val stopping = phase == ProcessPhase.Stopping
            item(stringResource(R.string.process_stop), Modifier.testTag(ProcessesTestTags.MENU_STOP), painterResource(R.drawable.ic_stop), enabled = canAct && !stopping) {
                viewModel.stop(process)
            }
            item(stringResource(R.string.process_restart), icon = rememberVectorPainter(Icons.Filled.Refresh), enabled = canAct && !stopping) {
                onRestart()
                viewModel.restart(process, onFailure = onRestartFailed)
            }
        } else {
            item(stringResource(R.string.process_start), icon = rememberVectorPainter(Icons.Filled.PlayArrow), enabled = canAct) {
                viewModel.start(process)
            }
        }
        viewModel.link(process)?.let { link ->
            item(stringResource(R.string.process_open_url), icon = painterResource(R.drawable.ic_open_in_new)) { links(link) }
        }
        divider()
        item(stringResource(R.string.process_edit), icon = rememberVectorPainter(Icons.Filled.Edit), enabled = canAct) {
            viewModel.edit(process)
        }
        item(stringResource(R.string.delete), Modifier.testTag(ProcessesTestTags.MENU_DELETE), rememberVectorPainter(Icons.Filled.Delete), destructive = true, enabled = canAct) {
            onDelete(process)
        }
    }
}

/**
 * What a processes screen shows over itself, from [viewModel]: the editor, «¿Eliminar el proceso…?» for
 * [deleting] (cleared by [onDeleteDone]), and the engine's text when it refused an action.
 */
@Composable
fun ProcessDialogs(viewModel: ProcessesViewModel, deleting: ProjectProcess?, onDeleteDone: () -> Unit) {
    val editor by viewModel.editor.collectAsStateWithLifecycle()
    val actionError by viewModel.actionError.collectAsStateWithLifecycle()

    editor?.let { ProcessEditorSheet(it, viewModel) }

    deleting?.let { process ->
        ConfirmationDialog(
            title = stringResource(R.string.process_delete_confirm, process.name),
            message = null,
            confirm = stringResource(R.string.delete),
            dismiss = stringResource(R.string.cancel),
            onConfirm = {
                onDeleteDone()
                viewModel.remove(process)
            },
            onDismiss = onDeleteDone,
            modifier = Modifier.testTag(ProcessesTestTags.CONFIRM_DELETE),
        )
    }

    actionError?.let { refusal ->
        AlertDialog(
            onDismissRequest = viewModel::dismissActionError,
            title = { Text(text = stringResource(R.string.plan_action_failed)) },
            text = { Text(text = engineRefusalText(refusal)) },
            confirmButton = { TextButton(onClick = viewModel::dismissActionError) { Text(text = stringResource(R.string.close)) } },
        )
    }
}

/**
 * «Añadir proceso» / «Editar proceso» (the iPhone's `ProjectProcessEditorSheet`): Nombre, Comando
 * (monospaced, no autocorrection), Carpeta and URL, with the iPhone's placeholders; «Guardar» closes it
 * only once the engine took it.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ProcessEditorSheet(editor: ProcessEditor, viewModel: ProcessesViewModel) {
    val draft = editor.draft
    FormSheet(onDismiss = viewModel::closeEditor, modifier = Modifier.testTag(ProcessesTestTags.EDITOR)) {
        Text(
            text = stringResource(if (draft.isNew) R.string.process_add else R.string.process_edit),
            style = MaterialTheme.typography.titleMedium,
            fontWeight = FontWeight.SemiBold,
        )
        EditorField(
            enabled = !editor.saving,
            value = draft.name,
            label = R.string.process_field_name,
            placeholder = R.string.process_name_placeholder,
            modifier = Modifier.testTag(ProcessesTestTags.EDITOR_NAME),
            keyboard = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
        ) { viewModel.change(draft.copy(name = it)) }
        EditorField(
            enabled = !editor.saving,
            value = draft.command,
            label = R.string.process_field_command,
            placeholder = R.string.process_command_placeholder,
            modifier = Modifier.testTag(ProcessesTestTags.EDITOR_COMMAND),
            monospaced = true,
        ) { viewModel.change(draft.copy(command = it)) }
        EditorField(
            enabled = !editor.saving,
            value = draft.folder,
            label = R.string.process_field_folder,
            placeholder = R.string.process_folder_placeholder,
        ) { viewModel.change(draft.copy(folder = it)) }
        EditorField(
            enabled = !editor.saving,
            value = draft.url,
            label = R.string.process_field_url,
            placeholder = R.string.process_url_placeholder,
            keyboard = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = KeyboardType.Uri),
        ) { viewModel.change(draft.copy(url = it)) }
        editor.error?.let { error ->
            Text(
                text = draftErrorText(error),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.error,
            )
        }
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End)) {
            TextButton(onClick = viewModel::closeEditor) { Text(text = stringResource(R.string.cancel)) }
            Button(onClick = viewModel::save, enabled = !editor.saving, modifier = Modifier.testTag(ProcessesTestTags.EDITOR_SAVE)) {
                Text(text = stringResource(R.string.save))
            }
        }
    }
}

/** One of the editor's fields: one line; [monospaced] for the command. Commands and paths are not autocorrected. */
@Composable
private fun EditorField(
    value: String,
    label: Int,
    placeholder: Int,
    modifier: Modifier = Modifier,
    monospaced: Boolean = false,
    enabled: Boolean = true,
    keyboard: KeyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false),
    onChange: (String) -> Unit,
) {
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        enabled = enabled,
        label = { Text(text = stringResource(label)) },
        placeholder = { Text(text = stringResource(placeholder)) },
        singleLine = true,
        textStyle = if (monospaced) MaterialTheme.typography.bodyLarge.monospaced else MaterialTheme.typography.bodyLarge,
        keyboardOptions = keyboard,
        modifier = modifier.fillMaxWidth(),
    )
}

@Composable
private fun draftErrorText(error: ProcessDraftError): String = when (error) {
    ProcessDraftError.NameRequired -> stringResource(R.string.process_error_name_required)
    ProcessDraftError.CommandRequired -> stringResource(R.string.process_error_command_required)
    is ProcessDraftError.NameTaken -> stringResource(R.string.process_error_name_taken, error.name)
    is ProcessDraftError.Problem -> problemText(error.problem)
}
