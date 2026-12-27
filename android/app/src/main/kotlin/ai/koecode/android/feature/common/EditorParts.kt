// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.R
import ai.koecode.testtags.EditorTestTags
import androidx.activity.compose.BackHandler
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow

/**
 * Leaving an editor (the iPhone's «Descartar cambios / Seguir editando»): with [hasChanges], back (the
 * system's or the returned function, for the screen's own button) asks first; without, it [leave]s at once.
 */
@Composable
fun rememberLeaveEditor(hasChanges: Boolean, leave: () -> Unit): () -> Unit {
    var asking by rememberSaveable { mutableStateOf(false) }
    val request = { if (hasChanges) asking = true else leave() }
    BackHandler(enabled = hasChanges, onBack = request)
    if (asking) {
        AlertDialog(
            onDismissRequest = { asking = false },
            title = { Text(text = stringResource(R.string.editor_discard_title)) },
            confirmButton = {
                TextButton(
                    onClick = {
                        asking = false
                        leave()
                    },
                    modifier = Modifier.testTag(EditorTestTags.DISCARD),
                ) { Text(text = stringResource(R.string.editor_discard), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = {
                TextButton(onClick = { asking = false }, modifier = Modifier.testTag(EditorTestTags.KEEP_EDITING)) {
                    Text(text = stringResource(R.string.project_context_keep_editing))
                }
            },
        )
    }
    return request
}

/** An editor's top bar: ✕ ([onCancel], which asks first when something changed) and «Guardar». */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun EditorTopBar(title: String, canSave: Boolean, onCancel: () -> Unit, onSave: () -> Unit, cancelTag: String, saveTag: String, extraAction: @Composable () -> Unit = {}) {
    TopAppBar(
        title = { Text(text = title, maxLines = 1, overflow = TextOverflow.Ellipsis) },
        colors = TopAppBarDefaults.topAppBarColors(containerColor = Color.Transparent, scrolledContainerColor = Color.Transparent),
        navigationIcon = {
            IconButton(onClick = onCancel, modifier = Modifier.testTag(cancelTag)) {
                Icon(Icons.Filled.Close, contentDescription = stringResource(R.string.cancel))
            }
        },
        actions = {
            extraAction()
            TextButton(onClick = onSave, enabled = canSave, modifier = Modifier.testTag(saveTag)) {
                Text(text = stringResource(R.string.save))
            }
        },
    )
}

/** Why the last save failed, above the editor's text: [refused] and [gone] are the editor's own words. */
@Composable
fun EditorErrorLine(error: SaveError, refused: String, gone: String, modifier: Modifier) {
    Text(
        text = when (error) {
            SaveError.Refused -> refused
            SaveError.Gone -> gone
            is SaveError.Other -> problemText(error.problem)
        },
        color = MaterialTheme.colorScheme.error,
        style = MaterialTheme.typography.bodyMedium,
        modifier = modifier,
    )
}
