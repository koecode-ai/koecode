// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.knowledge

import ai.koecode.android.R
import ai.koecode.android.feature.common.EditorErrorLine
import ai.koecode.android.feature.common.EditorTopBar
import ai.koecode.android.feature.common.FailedState
import ai.koecode.android.feature.common.SaveError
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.rememberLeaveEditor
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.testtags.KnowledgeEditorTestTags
import ai.koecode.ui.EmptyState
import ai.koecode.ui.LoadingState
import ai.koecode.ui.monospaced
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/**
 * Creating or editing a knowledge entry (the iPhone's editor in `KnowledgeBrowserView`): its kind, title,
 * description, tags, skill name and body. «Cancelar» (✕) and back ask «Descartar cambios / Seguir editando»
 * when something changed; «Guardar» saves it and closes ([onClose]). A failed save says why above the fields
 * and keeps the text.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun KnowledgeEditorScreen(viewModel: KnowledgeEditorViewModel, onClose: () -> Unit) {
    val page by viewModel.page.collectAsStateWithLifecycle()
    LaunchedEffect(page.saved) { if (page.saved) onClose() }
    val leave = rememberLeaveEditor(hasChanges = page.hasChanges && !page.saved, leave = onClose)
    val draft = page.draft
    KcScaffold(
        topBar = {
            EditorTopBar(
                title = stringResource(if (draft.loaded?.isNew == true) R.string.knowledge_new else R.string.knowledge_edit_title),
                canSave = page.canSave,
                onCancel = leave,
                onSave = viewModel::save,
                cancelTag = KnowledgeEditorTestTags.CANCEL,
                saveTag = KnowledgeEditorTestTags.SAVE,
            )
        },
    ) { padding ->
        val modifier = Modifier.padding(padding)
        when (draft) {
            Loadable.Loading -> LoadingState(stringResource(R.string.loading), modifier)
            Loadable.Failed -> FailedState(stringResource(R.string.knowledge_load_failed), viewModel::retry, modifier)
            is Loadable.Loaded -> draft.value?.let { Fields(it, page.error, !page.saving, viewModel::edit, modifier) }
                ?: EmptyState(message = stringResource(R.string.knowledge_error_not_found), modifier = modifier)
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun Fields(draft: KnowledgeDraft, error: SaveError?, enabled: Boolean, onEdit: (KnowledgeFields) -> Unit, modifier: Modifier) {
    val fields = draft.fields
    Column(
        modifier = modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (error != null) {
            EditorErrorLine(
                error = error,
                refused = stringResource(R.string.knowledge_error_slug_taken),
                gone = stringResource(R.string.knowledge_error_not_found),
                modifier = Modifier.testTag(KnowledgeEditorTestTags.ERROR),
            )
        }
        SingleChoiceSegmentedButtonRow(modifier = Modifier.fillMaxWidth()) {
            val kinds = listOf(KnowledgeKind.Procedure, KnowledgeKind.Note)
            kinds.forEachIndexed { index, kind ->
                SegmentedButton(
                    selected = fields.kind == kind,
                    onClick = { onEdit(fields.copy(kind = kind)) },
                    enabled = enabled,
                    shape = SegmentedButtonDefaults.itemShape(index, kinds.size),
                    modifier = Modifier.testTag(if (kind == KnowledgeKind.Procedure) KnowledgeEditorTestTags.KIND_PROCEDURE else KnowledgeEditorTestTags.KIND_NOTE),
                ) { Text(text = kindLabel(kind)) }
            }
        }
        val sentences = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences)
        OutlinedTextField(
            value = fields.title,
            onValueChange = { onEdit(fields.copy(title = it)) },
            label = { Text(text = stringResource(R.string.knowledge_field_title)) },
            singleLine = true,
            enabled = enabled,
            keyboardOptions = sentences,
            modifier = Modifier.fillMaxWidth().testTag(KnowledgeEditorTestTags.TITLE),
        )
        OutlinedTextField(
            value = fields.description,
            onValueChange = { onEdit(fields.copy(description = it)) },
            label = { Text(text = stringResource(R.string.knowledge_field_description)) },
            enabled = enabled,
            keyboardOptions = sentences,
            modifier = Modifier.fillMaxWidth().testTag(KnowledgeEditorTestTags.DESCRIPTION),
        )
        OutlinedTextField(
            value = fields.tags,
            onValueChange = { onEdit(fields.copy(tags = it)) },
            label = { Text(text = stringResource(R.string.knowledge_field_tags)) },
            singleLine = true,
            enabled = enabled,
            modifier = Modifier.fillMaxWidth().testTag(KnowledgeEditorTestTags.TAGS),
        )
        OutlinedTextField(
            value = fields.slug,
            onValueChange = { onEdit(fields.copy(slug = it)) },
            label = { Text(text = stringResource(R.string.knowledge_field_slug)) },
            singleLine = true,
            enabled = enabled,
            textStyle = MaterialTheme.typography.bodyMedium.monospaced,
            modifier = Modifier.fillMaxWidth().testTag(KnowledgeEditorTestTags.SLUG),
        )
        OutlinedTextField(
            value = fields.body,
            onValueChange = { onEdit(fields.copy(body = it)) },
            label = { Text(text = stringResource(R.string.knowledge_field_body)) },
            enabled = enabled,
            keyboardOptions = sentences,
            modifier = Modifier.fillMaxWidth().heightIn(min = 220.dp).testTag(KnowledgeEditorTestTags.BODY),
        )
    }
}
