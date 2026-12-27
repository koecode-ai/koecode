// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.git

import ai.koecode.android.R
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.ReadFile
import ai.koecode.koewire.DiffHunk
import ai.koecode.state.git.header
import ai.koecode.testtags.GitTestTags
import ai.koecode.ui.DiffLineKind
import ai.koecode.ui.EmptyState
import ai.koecode.ui.LoadingState
import ai.koecode.ui.monospaced
import ai.koecode.ui.theme.KcColors
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch

/** One line of the inline diff: its text with its prefix, and its number in the old and new file. */
internal data class DiffRow(val text: String, val oldNumber: Int?, val newNumber: Int?) {
    companion object {
        /** The rows of [hunks]: each hunk's header, then its lines numbered from the header's starts. */
        fun of(hunks: List<DiffHunk>): List<DiffRow> = hunks.flatMap { hunk ->
            var old = hunk.oldStart.toInt()
            var new = hunk.newStart.toInt()
            listOf(DiffRow(hunk.header, null, null)) + hunk.lines.map { line ->
                when (DiffLineKind.of(line)) {
                    DiffLineKind.Added -> DiffRow(line, null, new++)
                    DiffLineKind.Removed -> DiffRow(line, old++, null)
                    else -> DiffRow(line, old++, new++)
                }
            }
        }
    }
}

/**
 * A file's changes, inline as the iPad shows them below 900 px: its path, «+N −N»,
 * the previous and next change, and its lines coloured, numbered and selectable. Read only.
 */
@Composable
fun GitDiffView(view: GitFileView, modifier: Modifier = Modifier) {
    val file = view.file
    val rows = remember(view) { DiffRow.of(view.hunks) }
    val starts = remember(rows) { rows.indices.filter { DiffLineKind.of(rows[it].text) == DiffLineKind.Header } }
    val list = rememberLazyListState()
    val scope = rememberCoroutineScope()
    // The change on screen: the last whose header is at or above the first visible row.
    val current by remember(starts) { derivedStateOf { starts.indexOfLast { it <= list.firstVisibleItemIndex }.coerceAtLeast(0) } }

    Column(modifier = modifier.fillMaxSize().testTag(GitTestTags.DIFF)) {
        Column(modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(text = file.path, style = MaterialTheme.typography.bodySmall.monospaced, maxLines = 2, overflow = TextOverflow.MiddleEllipsis)
            file.oldPath?.let {
                Text(text = stringResource(R.string.git_renamed_from, it), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.outline)
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (view.isNew) Text(text = stringResource(R.string.git_new_file), color = KcColors.StatusOnline, style = MaterialTheme.typography.labelMedium)
                Text(text = stringResource(R.string.git_additions, view.additions), color = KcColors.StatusOnline, style = MaterialTheme.typography.labelMedium)
                Text(text = stringResource(R.string.git_deletions, view.deletions), color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.labelMedium)
                Row(modifier = Modifier.weight(1f), horizontalArrangement = Arrangement.End, verticalAlignment = Alignment.CenterVertically) {
                    if (starts.size > 1) {
                        IconButton(onClick = { scope.launch { list.animateScrollToItem(starts[(current - 1).coerceAtLeast(0)]) } }, enabled = current > 0) {
                            Icon(Icons.Filled.KeyboardArrowUp, contentDescription = stringResource(R.string.git_previous_change))
                        }
                        Text(text = stringResource(R.string.git_change_position, current + 1, starts.size), style = MaterialTheme.typography.labelMedium)
                        IconButton(onClick = { scope.launch { list.animateScrollToItem(starts[(current + 1).coerceAtMost(starts.lastIndex)]) } }, enabled = current < starts.lastIndex) {
                            Icon(Icons.Filled.KeyboardArrowDown, contentDescription = stringResource(R.string.git_next_change))
                        }
                    }
                }
            }
        }
        HorizontalDivider()
        val content = view.content
        when {
            content == Loadable.Loading -> LoadingState(stringResource(R.string.loading))
            content?.loaded is ReadFile.TooLarge -> EmptyState(message = stringResource(R.string.git_too_large))
            content != null && content.loaded !is ReadFile.Text -> EmptyState(message = stringResource(R.string.git_unreadable))
            else -> if (rows.isEmpty()) {
                EmptyState(message = stringResource(R.string.git_binary))
            } else {
                SelectionContainer {
                    LazyColumn(state = list, modifier = Modifier.fillMaxSize()) {
                        items(rows.size) { index -> DiffLine(rows[index]) }
                    }
                }
            }
        }
    }
}

/**
 * A diff's rows, as Git's screen draws them (numbers, green and red row backgrounds), in a plain column: the chat's
 * work thread shows an edit's diff with them.
 */
@Composable
internal fun DiffRows(hunks: List<DiffHunk>, modifier: Modifier = Modifier) {
    val rows = remember(hunks) { DiffRow.of(hunks) }
    SelectionContainer(modifier) {
        Column { rows.forEach { DiffLine(it) } }
    }
}

/** One row of a diff: its numbers in the old and new file and its line, coloured by its kind. */
@Composable
internal fun DiffLine(row: DiffRow) {
    val style = MaterialTheme.typography.bodySmall.monospaced
    val kind = DiffLineKind.of(row.text)
    Row(modifier = Modifier.fillMaxWidth().background(kind.background).padding(horizontal = 4.dp)) {
        val numbers = MaterialTheme.colorScheme.outline
        Text(text = row.oldNumber?.toString().orEmpty(), style = style, color = numbers, maxLines = 1, modifier = Modifier.width(36.dp))
        Text(text = row.newNumber?.toString().orEmpty(), style = style, color = numbers, maxLines = 1, modifier = Modifier.width(36.dp))
        Text(text = row.text, style = style, color = kind.color, modifier = Modifier.weight(1f))
    }
}
