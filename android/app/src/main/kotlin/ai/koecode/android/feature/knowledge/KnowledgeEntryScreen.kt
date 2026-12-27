// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.knowledge

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.chat.AgentMarkdown
import ai.koecode.android.feature.common.FailedState
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.rememberProblemSnackbar
import ai.koecode.koewire.KnowledgeEntry
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.state.knowledge.KnowledgeScopeRef
import ai.koecode.testtags.KnowledgeTestTags
import ai.koecode.ui.EmptyState
import ai.koecode.ui.LoadingState
import ai.koecode.ui.monospaced
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.Surface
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
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/**
 * A knowledge entry, read (the iPhone's `KnowledgeEntryDetail`), with «Editar» ([onEdit]) and ⋯ «Convertir
 * en nota / procedimiento» and «Borrar», confirmed first; deleted, it closes. Its kind and
 * title, description, the skill name of a procedure, tags, «Cambiada … por …», the iPhone's banner with
 * «Marcar como revisada» when nobody reviewed it, its body in Markdown (the chat's renderer) and its
 * attached files.
 */
@Composable
fun KnowledgeEntryScreen(viewModel: KnowledgeEntryViewModel, onEdit: () -> Unit, onBack: () -> Unit) {
    val page by viewModel.page.collectAsStateWithLifecycle()
    val snackbar = rememberProblemSnackbar(viewModel)
    val content = page.content
    LaunchedEffect(page.deleted) { if (page.deleted) onBack() }
    KcScaffold(
        topBar = {
            BackTopBar(title = content.loaded?.entry?.title.orEmpty(), onBack = onBack) {
                content.loaded?.entry?.let { entry -> EntryActions(entry, page.working, onEdit, viewModel::setKind, viewModel::delete) }
            }
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        val modifier = Modifier.padding(padding)
        when (content) {
            Loadable.Loading -> LoadingState(stringResource(R.string.loading), modifier)
            Loadable.Failed -> FailedState(stringResource(R.string.knowledge_load_failed), viewModel::retry, modifier)
            is Loadable.Loaded -> content.value?.let { Reader(page.scope, it, page.marking, viewModel::markReviewed, modifier) }
                ?: EmptyState(message = stringResource(R.string.knowledge_error_not_found), modifier = modifier)
        }
    }
}

/** «Editar», and ⋯ with «Convertir en nota / procedimiento» and «Borrar» (confirmed first). */
@Composable
private fun EntryActions(entry: KnowledgeEntry, working: Boolean, onEdit: () -> Unit, onSetKind: (KnowledgeKind) -> Unit, onDelete: () -> Unit) {
    var menu by remember { mutableStateOf(false) }
    var confirming by rememberSaveable { mutableStateOf(false) }
    IconButton(onClick = onEdit, enabled = !working, modifier = Modifier.testTag(KnowledgeTestTags.EDIT)) {
        Icon(Icons.Filled.Edit, contentDescription = stringResource(R.string.edit))
    }
    Box {
        IconButton(onClick = { menu = true }, enabled = !working, modifier = Modifier.testTag(KnowledgeTestTags.MORE)) {
            Icon(Icons.Filled.MoreVert, contentDescription = stringResource(R.string.knowledge_more_actions))
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            val other = if (entry.kind == KnowledgeKind.Procedure) KnowledgeKind.Note else KnowledgeKind.Procedure
            DropdownMenuItem(
                text = { Text(text = stringResource(if (other == KnowledgeKind.Note) R.string.knowledge_convert_to_note else R.string.knowledge_convert_to_procedure)) },
                leadingIcon = { KindIcon(other) },
                onClick = {
                    menu = false
                    onSetKind(other)
                },
                modifier = Modifier.testTag(KnowledgeTestTags.SET_KIND),
            )
            DropdownMenuItem(
                text = { Text(text = stringResource(R.string.delete), color = MaterialTheme.colorScheme.error) },
                leadingIcon = { Icon(Icons.Filled.Delete, contentDescription = null, tint = MaterialTheme.colorScheme.error) },
                onClick = {
                    menu = false
                    confirming = true
                },
                modifier = Modifier.testTag(KnowledgeTestTags.DELETE),
            )
        }
    }
    if (confirming) {
        AlertDialog(
            onDismissRequest = { confirming = false },
            title = { Text(text = stringResource(R.string.knowledge_delete_title, entry.title)) },
            text = { Text(text = stringResource(R.string.knowledge_delete_message)) },
            confirmButton = {
                TextButton(
                    onClick = {
                        confirming = false
                        onDelete()
                    },
                    modifier = Modifier.testTag(KnowledgeTestTags.DELETE_CONFIRM),
                ) { Text(text = stringResource(R.string.delete), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirming = false }) { Text(text = stringResource(R.string.cancel)) } },
        )
    }
}

@Composable
private fun Reader(scope: KnowledgeScopeRef, content: KnowledgeEntryRead, marking: Boolean, onMarkReviewed: () -> Unit, modifier: Modifier) {
    val entry = content.entry
    Column(
        modifier = modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            KindIcon(entry.kind)
            Text(text = entry.title, style = MaterialTheme.typography.titleMedium)
        }
        if (entry.description.isNotBlank()) {
            Text(text = entry.description, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Metadata(scope, entry)
        if (!entry.reviewed) ReviewBanner(entry, marking, onMarkReviewed)
        Surface(
            color = MaterialTheme.colorScheme.surfaceContainer,
            shape = RoundedCornerShape(10.dp),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                AgentMarkdown(text = content.body, modifier = Modifier.fillMaxWidth())
                if (content.files.isNotEmpty()) AttachedFiles(content.files)
            }
        }
    }
}

/** The kind's capsule, a procedure's skill name with its help, the tags, and who changed it when. */
@Composable
private fun Metadata(scope: KnowledgeScopeRef, entry: KnowledgeEntry) {
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            val tint = kindColor(entry.kind)
            Surface(color = tint.copy(alpha = 0.15f), shape = RoundedCornerShape(50)) {
                Text(
                    text = kindLabel(entry.kind),
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.SemiBold,
                    color = tint,
                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
                )
            }
            if (entry.tags.isNotEmpty()) TagsLine(entry.tags)
        }
        if (entry.kind == KnowledgeKind.Procedure) {
            SelectionContainer {
                Text(
                    text = skillName(scope, entry.slug),
                    style = MaterialTheme.typography.bodySmall.monospaced,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.testTag(KnowledgeTestTags.SKILL),
                )
            }
            Text(text = stringResource(R.string.knowledge_skill_name_help), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.outline)
        }
        Text(text = changeLine(entry), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** «Cambiada hace 2 horas por ti / por Koe / por la sesión «…»». */
@Composable
private fun changeLine(entry: KnowledgeEntry): String {
    val time = changedWhen(entry)
    return when (val writer = KnowledgeWriter.of(entry)) {
        KnowledgeWriter.User -> stringResource(R.string.knowledge_changed_by_user, time)
        KnowledgeWriter.Orchestrator -> stringResource(R.string.knowledge_changed_by_orchestrator, time)
        is KnowledgeWriter.Session -> stringResource(R.string.knowledge_changed_by_session, time, writer.name)
        KnowledgeWriter.Unknown -> stringResource(R.string.knowledge_changed, time)
    }
}

/** The iPhone's orange banner: who wrote it and that you have not reviewed it, and «Marcar como revisada». */
@Composable
private fun ReviewBanner(entry: KnowledgeEntry, marking: Boolean, onMarkReviewed: () -> Unit) {
    val note = when (val writer = KnowledgeWriter.of(entry)) {
        KnowledgeWriter.Orchestrator -> stringResource(R.string.knowledge_not_reviewed_by_orchestrator)
        is KnowledgeWriter.Session -> stringResource(R.string.knowledge_not_reviewed_by_session, writer.name)
        else -> stringResource(R.string.knowledge_not_reviewed_note)
    }
    Surface(
        color = UnreviewedColor.copy(alpha = 0.1f),
        shape = RoundedCornerShape(8.dp),
        modifier = Modifier.fillMaxWidth().testTag(KnowledgeTestTags.BANNER),
    ) {
        Row(modifier = Modifier.padding(start = 10.dp, end = 4.dp, top = 4.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            UnreviewedDot()
            Text(text = note, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f).padding(horizontal = 8.dp))
            TextButton(onClick = onMarkReviewed, enabled = !marking, modifier = Modifier.testTag(KnowledgeTestTags.MARK_REVIEWED)) {
                Text(text = stringResource(R.string.knowledge_mark_reviewed))
            }
        }
    }
}

@Composable
private fun AttachedFiles(files: List<String>) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(
            text = stringResource(R.string.knowledge_attached_files),
            style = MaterialTheme.typography.labelMedium,
            fontWeight = FontWeight.SemiBold,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        SelectionContainer {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                files.forEach { file ->
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Icon(painter = painterResource(R.drawable.ic_file), contentDescription = null, modifier = Modifier.size(14.dp))
                        Text(text = file, style = MaterialTheme.typography.bodySmall.monospaced)
                    }
                }
            }
        }
    }
}
