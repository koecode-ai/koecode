// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.koe

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.formatMillis
import ai.koecode.android.feature.common.rememberProblemSnackbar
import ai.koecode.koewire.AutonomyLogItem
import ai.koecode.testtags.KoeLogTestTags
import ai.koecode.ui.EmptyState
import ai.koecode.ui.LoadingState
import ai.koecode.ui.SectionHeader
import ai.koecode.ui.theme.KcScaffold
import android.text.format.DateUtils
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import java.time.ZoneId

/**
 * «What Koe did», as the iPhone's: the items by day, newest first, the next page read on reaching the end, and «Go to
 * session» for an item whose session the engine still lists. Opened from the menu of Koe's band and the menu of Koe's chat.
 */
@Composable
fun KoeLogScreen(viewModel: KoeLogViewModel, onSession: (sessionId: String) -> Unit, onBack: () -> Unit) {
    val content by viewModel.content.collectAsStateWithLifecycle()
    val snackbar = rememberProblemSnackbar(viewModel)
    KcScaffold(
        topBar = { BackTopBar(title = stringResource(R.string.autonomy_log_title), onBack = onBack) },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        Column(modifier = Modifier.padding(padding).fillMaxSize()) {
            when (val shown = content) {
                KoeLogContent.Loading -> LoadingState(text = null)
                KoeLogContent.Failed -> EmptyState(
                    message = stringResource(R.string.autonomy_log_title),
                    action = {
                        TextButton(onClick = viewModel::reload, modifier = Modifier.testTag(KoeLogTestTags.RETRY)) {
                            Text(stringResource(R.string.retry))
                        }
                    },
                )
                is KoeLogContent.Ready ->
                    if (shown.rows.isEmpty()) EmptyState(message = stringResource(R.string.autonomy_log_empty)) else LogList(shown, viewModel::loadMore, onSession)
            }
        }
    }
}

@Composable
private fun LogList(content: KoeLogContent.Ready, onEnd: () -> Unit, onSession: (String) -> Unit) {
    val list = rememberLazyListState()
    val atEnd by remember { derivedStateOf { list.layoutInfo.visibleItemsInfo.lastOrNull()?.index == list.layoutInfo.totalItemsCount - 1 } }
    LaunchedEffect(atEnd, content.hasMore, content.rows.size) {
        if (atEnd && content.hasMore) onEnd()
    }
    val zone = remember { ZoneId.systemDefault() }
    val byId = remember(content.rows) { content.rows.associateBy { it.id } }
    val days = remember(content.rows, zone) { logDays(content.rows.map { it.item }, zone) }
    LazyColumn(state = list, modifier = Modifier.fillMaxSize().testTag(KoeLogTestTags.LIST)) {
        for (day in days) {
            item(key = "day/${day.day}") { SectionHeader(dayTitle(day.items.first().at)) }
            items(day.items, key = { it.id }) { item -> byId[item.id]?.let { LogRow(it, onSession) } }
        }
        if (content.hasMore) {
            item(key = "more") { LoadingState(text = stringResource(R.string.autonomy_log_load_more), modifier = Modifier.padding(16.dp)) }
        }
    }
}

@Composable
private fun LogRow(row: KoeLogRow, onSession: (String) -> Unit) {
    val item = row.item
    val resources = LocalResources.current
    Column(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp).testTag(KoeLogTestTags.item(item.id)),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Text(text = logTitle(item, resources::getString), style = MaterialTheme.typography.bodyLarge)
        val origin = (logPlaces(item) + formatMillis(item.at, DateUtils.FORMAT_SHOW_TIME)).joinToString(" · ")
        Text(text = origin, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        logText(item)?.let { Text(text = it, style = MaterialTheme.typography.bodyMedium) }
        item.reason?.takeIf { it.isNotBlank() }?.let {
            Text(text = stringResource(R.string.autonomy_log_reason, it), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        item.answer?.takeIf { it.isNotBlank() }?.let { Text(text = stringResource(R.string.autonomy_log_answer, it), style = MaterialTheme.typography.bodySmall) }
        contextChange(item)?.let { ContextChange(item.id, it) }
        logOutcome(item)?.let {
            Text(text = stringResource(it), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        row.sessionId?.let { sessionId ->
            TextButton(onClick = { onSession(sessionId) }, modifier = Modifier.testTag(KoeLogTestTags.goToSession(item.id))) {
                Text(stringResource(R.string.autonomy_log_go_to_session))
            }
        }
    }
}

/**
 * A context change, folded: «Show the change» opens the lines taken out and put in, marked, with two kept lines around
 * each and the other kept lines folded into their count.
 */
@Composable
private fun ContextChange(id: String, lines: List<ContextLine>) {
    var open by rememberSaveable(id) { mutableStateOf(false) }
    TextButton(onClick = { open = !open }, modifier = Modifier.testTag(KoeLogTestTags.contextToggle(id))) {
        Text(stringResource(if (open) R.string.autonomy_log_context_hide else R.string.autonomy_log_context_show))
    }
    if (!open) return
    Surface(color = MaterialTheme.colorScheme.surfaceContainer, shape = RoundedCornerShape(8.dp), modifier = Modifier.fillMaxWidth().testTag(KoeLogTestTags.context(id))) {
        Column(modifier = Modifier.padding(8.dp)) {
            if (lines.isEmpty()) {
                Text(text = stringResource(R.string.autonomy_log_context_empty), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            foldContext(lines).forEach { row ->
                val line = when (row) {
                    is ContextRow.Line -> row.line
                    is ContextRow.Folded -> {
                        Text(
                            text = pluralStringResource(R.plurals.autonomy_log_context_folded, row.count, row.count),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        return@forEach
                    }
                }
                val (mark, color) = when (line.change) {
                    ContextLine.Change.Removed -> "−" to MaterialTheme.colorScheme.error
                    ContextLine.Change.Added -> "+" to MaterialTheme.colorScheme.primary
                    ContextLine.Change.Kept -> " " to MaterialTheme.colorScheme.onSurfaceVariant
                }
                Text(
                    text = stringResource(R.string.autonomy_log_context_line, mark, line.text),
                    style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                    color = color,
                )
            }
        }
    }
}

/** A day's heading: «lunes, 16 de noviembre». */
@Composable
private fun dayTitle(at: Long): String = formatMillis(at, DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_SHOW_WEEKDAY)
