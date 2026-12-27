// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.state.chat.ChatEntry
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.size
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp

/**
 * Asks for the [calls] whose input the engine clipped in the chat (`ChatTool.input_truncated`) whole, with [load], while
 * this is shown: the chat then holds them whole and draws again. Draws the spinner while they travel and a failure with
 * its retry, nothing otherwise. Each revision is asked for once: an input larger than a frame stays clipped.
 */
@Composable
internal fun WholeCalls(calls: List<ChatEntry.Tool>, load: suspend (itemId: String) -> Boolean) {
    val request by rememberUpdatedState(load)
    var asked by remember { mutableStateOf(emptySet<Pair<String, Long>>()) }
    var failed by remember { mutableStateOf(false) }
    var attempt by remember { mutableIntStateOf(0) }
    val next = calls.filter { it.tool.inputTruncated == true }.map { it.id to it.rev }.firstOrNull { it !in asked }
    LaunchedEffect(next, attempt) {
        failed = false
        if (next == null) return@LaunchedEffect
        if (request(next.first)) asked = asked + next else failed = true
    }
    if (next == null) return
    if (failed) {
        Column {
            Text(
                text = stringResource(R.string.chat_history_failed),
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            TextButton(onClick = { attempt++ }) { Text(stringResource(R.string.retry)) }
        }
    } else {
        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
    }
}
