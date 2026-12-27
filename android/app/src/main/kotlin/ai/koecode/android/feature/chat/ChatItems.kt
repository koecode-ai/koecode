// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.state.chat.ChatEntry
import ai.koecode.testtags.ChatTestTags
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/** One entry of the chat, by its kind: a message or an activity. */
@Composable
internal fun ChatEntryItem(
    entry: ChatEntry,
    online: Boolean,
    onRetry: (messageId: String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val tagged = modifier.testTag(ChatTestTags.entry(entry.id))
    when (entry) {
        is ChatEntry.User -> UserMessage(entry, online, onRetry, tagged)
        is ChatEntry.Assistant -> AssistantMessage(entry, tagged)
        is ChatEntry.Peer -> PeerMessage(entry, tagged)
        is ChatEntry.Tool -> ToolItem(entry, tagged)
        is ChatEntry.Subagent -> SubagentItem(entry, tagged)
        is ChatEntry.Permission -> PermissionItem(entry, tagged)
        is ChatEntry.Files -> FilesItem(entry, tagged)
        is ChatEntry.Status -> StatusItem(entry, tagged)
        is ChatEntry.Error -> ErrorItem(entry, tagged)
        // The work thread's thought and plan: drawn by the thread's own views, nothing as a plain entry.
        is ChatEntry.Thought, is ChatEntry.Plan -> Unit
    }
}

/**
 * «Procesando» (or compacting) at the end of the chat, announced by TalkBack when it appears; for the engine's own
 * turn ([background]) a discreet grey line, «Trabajando en segundo plano», that TalkBack does not announce.
 */
@Composable
internal fun ProcessingItem(compacting: Boolean, background: Boolean, modifier: Modifier = Modifier) {
    val look = if (background) BACKGROUND_LOOK else PROCESSING_LOOK
    val color = if (background) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.primary
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = modifier
            .widthIn(min = 48.dp)
            .semantics(mergeDescendants = true) { if (!background) liveRegion = LiveRegionMode.Polite }
            .padding(vertical = 8.dp),
    ) {
        CircularProgressIndicator(modifier = Modifier.size(look.size), strokeWidth = look.stroke, color = color)
        Text(
            text = stringResource(
                when {
                    compacting -> R.string.compacting_context
                    background -> R.string.working_in_background
                    else -> R.string.processing
                },
            ),
            style = if (background) MaterialTheme.typography.labelSmall else MaterialTheme.typography.labelLarge,
            color = color,
            modifier = Modifier.padding(start = 8.dp),
        )
    }
}

/** The size of [ProcessingItem]'s spinner. */
private data class ProcessingLook(val size: Dp, val stroke: Dp)

private val PROCESSING_LOOK = ProcessingLook(16.dp, 2.dp)
private val BACKGROUND_LOOK = ProcessingLook(12.dp, 1.5.dp)
