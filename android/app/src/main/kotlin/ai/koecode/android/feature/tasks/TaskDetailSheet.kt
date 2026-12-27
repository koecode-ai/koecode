// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.tasks

import ai.koecode.android.R
import ai.koecode.android.feature.common.Loadable
import ai.koecode.koewire.Task
import ai.koecode.koewire.TaskPriority
import ai.koecode.koewire.TaskStatus
import ai.koecode.ui.FormSheet
import ai.koecode.ui.MenuBox
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp

/**
 * A task's detail (the iPhone's `TaskDetailSheet`): its title, status, priority and area, its notes, and
 * its resolution once it is no longer open (or when it already has one). The menus act at once; the
 * texts go together when the sheet closes ([onDismiss]), only those that changed. The notes and the resolution show
 * once they are here ([texts]).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TaskDetailSheet(
    task: Task,
    board: TaskBoard,
    /** The texts it opened with, loading or failed (with «Reintentar») while the list has the task without them. */
    texts: Loadable<TaskTexts>,
    onRetry: () -> Unit,
    /** The texts it opened with, and those it closes with. */
    onDismiss: (opened: TaskTexts, texts: TaskTexts) -> Unit,
    onStatus: (TaskStatus) -> Unit,
    onPriority: (TaskPriority) -> Unit,
    onArea: (String?) -> Unit,
    onNewArea: () -> Unit,
    onDelete: () -> Unit,
) {
    val loaded = texts.loaded
    val openedTitle = rememberSaveable(task.id) { task.title }
    val opened = TaskTexts(openedTitle, loaded?.notes.orEmpty(), loaded?.resolution.orEmpty())
    var title by rememberSaveable(task.id) { mutableStateOf(openedTitle) }
    var notes by rememberSaveable(task.id, loaded != null) { mutableStateOf(opened.notes) }
    var resolution by rememberSaveable(task.id, loaded != null) { mutableStateOf(opened.resolution) }
    val close = { onDismiss(opened, TaskTexts(title, notes, resolution)) }
    val column = TaskColumn.of(task.status)
    val enabled = board.canEdit

    FormSheet(onDismiss = close) {
        OutlinedTextField(
            value = title,
            onValueChange = { title = it },
            enabled = enabled,
            label = { Text(text = stringResource(R.string.task_board_title_placeholder)) },
            maxLines = 4,
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
            keyboardActions = KeyboardActions(onDone = { close() }),
            modifier = Modifier.fillMaxWidth(),
        )
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Choice(
                label = stringResource(columnTitle(column)),
                enabled = enabled,
                options = TaskColumn.entries.map { stringResource(columnTitle(it)) to { onStatus(it.status) } },
            )
            Choice(
                label = stringResource(priorityLabel(task.priority)),
                enabled = enabled,
                options = PRIORITIES.map { stringResource(priorityLabel(it)) to { onPriority(it) } },
            )
            Choice(
                label = task.area ?: stringResource(R.string.task_board_no_area),
                enabled = enabled,
                options = listOf(stringResource(R.string.task_board_no_area) to { onArea(null) }) +
                    board.areas.map { it to { onArea(it) } } +
                    listOf(stringResource(R.string.task_board_new_area) to onNewArea),
            )
        }
        when (texts) {
            is Loadable.Loaded -> OutlinedTextField(
                value = notes,
                onValueChange = { notes = it },
                enabled = enabled,
                label = { Text(text = stringResource(R.string.task_board_notes)) },
                minLines = 3,
                modifier = Modifier.fillMaxWidth(),
            )
            Loadable.Loading -> CircularProgressIndicator()
            Loadable.Failed -> Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(text = stringResource(R.string.task_board_texts_failed), modifier = Modifier.weight(1f))
                TextButton(onClick = onRetry) { Text(text = stringResource(R.string.retry)) }
            }
        }
        if (loaded != null && (column == TaskColumn.Done || resolution.isNotEmpty())) {
            OutlinedTextField(
                value = resolution,
                onValueChange = { resolution = it },
                enabled = enabled,
                label = { Text(text = stringResource(R.string.tasks_resolution)) },
                minLines = 3,
                modifier = Modifier.fillMaxWidth(),
            )
        }
        if (enabled) {
            HorizontalDivider()
            OutlinedButton(onClick = onDelete) {
                Icon(Icons.Filled.Delete, contentDescription = null, tint = MaterialTheme.colorScheme.error)
                Text(
                    text = stringResource(R.string.tasks_delete_task),
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.padding(start = 6.dp),
                )
            }
        }
    }
}

/** A menu button showing [label]: its [options] act at once. */
@Composable
private fun Choice(label: String, enabled: Boolean, options: List<Pair<String, () -> Unit>>) {
    MenuBox(anchor = { open -> OutlinedButton(onClick = open, enabled = enabled) { Text(text = label, maxLines = 1) } }) {
        options.forEach { (text, action) -> item(text, onClick = action) }
    }
}
