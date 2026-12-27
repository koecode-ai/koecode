// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.testtags.ChatTestTags
import android.text.format.DateFormat
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Mail
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import java.util.Date

/**
 * The messages waiting for the session, above its chat bar: one discreet line, «4 mensajes esperando: de lighthouse
 * api», that opens their sheet. It follows the engine's changes as they come and goes at 0.
 */
@Composable
internal fun SessionQueueLine(queue: SessionQueueModel, modifier: Modifier = Modifier) {
    var open by rememberSaveable { mutableStateOf(false) }
    val text = queueLineText(queue)
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        modifier = modifier
            .fillMaxWidth()
            .clickable(role = Role.Button, onClickLabel = stringResource(R.string.queue_sheet_title)) { open = true }
            .padding(horizontal = 16.dp, vertical = 6.dp)
            .testTag(ChatTestTags.QUEUE_LINE),
    ) {
        Icon(
            Icons.Outlined.Mail,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.size(16.dp),
        )
        Text(
            text = text,
            style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
    if (open) SessionQueueSheet(queue, onDismiss = { open = false })
}

/** «4 mensajes esperando: de A» / «… de A, B…» / «1 mensaje esperando: de A», as the Mac and the iPhone. */
@Composable
private fun queueLineText(queue: SessionQueueModel): String {
    val named = SessionQueueModel.lineSenders(queue.senders.map { senderName(it) })
    return if (queue.count == 1) {
        stringResource(R.string.queue_line_one, named)
    } else {
        stringResource(R.string.queue_line, queue.count, named)
    }
}

/** The waiting messages in delivery order: who, when, the excerpt as the engine gave it, and what it waits for. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SessionQueueSheet(queue: SessionQueueModel, onDismiss: () -> Unit) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = false),
        modifier = Modifier.testTag(ChatTestTags.QUEUE_SHEET),
    ) {
        Column(
            verticalArrangement = Arrangement.spacedBy(12.dp),
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(start = 24.dp, end = 24.dp, bottom = 32.dp),
        ) {
            Text(
                text = stringResource(R.string.queue_sheet_title),
                style = MaterialTheme.typography.titleLarge,
                modifier = Modifier.semantics { heading() },
            )
            Text(
                text = queueLineText(queue),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            queue.entries.forEachIndexed { index, item ->
                if (index > 0) HorizontalDivider()
                QueueEntryView(item)
            }
        }
    }
}

@Composable
private fun QueueEntryView(item: QueueItem) {
    val time = rememberTimeFormat()
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = senderName(item.sender),
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            Text(
                text = time(item.queuedAt),
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.outline,
            )
        }
        // Plain text, as the engine sent it: nothing rendered, nothing added.
        Text(
            text = item.excerpt,
            style = MaterialTheme.typography.bodyMedium,
            maxLines = 6,
            overflow = TextOverflow.Ellipsis,
        )
        item.waits?.let { stringResource(it.text) }?.let { note ->
            Text(
                text = note,
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/** The phone's local time of a moment in milliseconds, in its 12/24 h setting. */
@Composable
private fun rememberTimeFormat(): (Long) -> String {
    val format = DateFormat.getTimeFormat(LocalContext.current)
    return { millis -> format.format(Date(millis)) }
}

@Composable
internal fun senderName(sender: QueueSenderName): String = when (sender) {
    is QueueSenderName.Named -> sender.name
    QueueSenderName.OtherSession -> stringResource(R.string.queue_sender_session)
    QueueSenderName.Koe -> stringResource(R.string.orchestrator_session_name)
    QueueSenderName.Engine -> stringResource(R.string.app_name)
    QueueSenderName.User -> stringResource(R.string.queue_sender_user)
}

/** What it waits for, in the user's words. */
internal val QueueWait.text: Int
    get() = when (this) {
        QueueWait.User -> R.string.queue_waits_user
        QueueWait.TurnEnd -> R.string.queue_waits_turn_end
        QueueWait.SafePoint -> R.string.queue_waits_safe_point
        QueueWait.UserTyping -> R.string.queue_waits_user_typing
        QueueWait.Starting -> R.string.queue_waits_starting
        QueueWait.Behind -> R.string.queue_waits_behind
        QueueWait.Held -> R.string.queue_waits_held
    }
