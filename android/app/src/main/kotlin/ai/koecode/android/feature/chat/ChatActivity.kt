// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.text.EngineTextRenderer
import ai.koecode.android.text.engineTextRenderer
import ai.koecode.koewire.ChatError
import ai.koecode.koewire.ChatPermissionOutcome
import ai.koecode.koewire.ChatStatusCode
import ai.koecode.koewire.ChatToolState
import ai.koecode.state.chat.ChatEntry
import ai.koecode.testtags.ChatTestTags
import ai.koecode.ui.DiffLineKind
import ai.koecode.ui.monospaced
import ai.koecode.ui.theme.KcColors
import ai.koecode.ui.theme.LocalThreadDetail
import ai.koecode.ui.theme.SystemColor
import androidx.annotation.StringRes
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Build
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Groups
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.PanTool
import androidx.compose.material.icons.filled.VerifiedUser
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.contentColorFor
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

// The chat's activity: tools, subagents, permissions, files changed, status lines and errors.

/**
 * A tool call: running (with a spinner), or finished and folded; tapping it unfolds its detail (the input
 * and the result summarized, the diff as text).
 */
@Composable
internal fun ToolItem(entry: ChatEntry.Tool, modifier: Modifier) {
    val tool = entry.tool
    val disclose = LocalChatDisclosure.current
    var expanded by rememberSaveable(entry.id) { mutableStateOf(false) }
    val summary = ToolText.summary(tool.detail?.primaryInfo, tool.input)
    val hasDetail = ToolText.hasDetail(tool)
    val stateText = stringResource(toolStateText(tool.state))
    val expandedText = stringResource(if (expanded) R.string.expanded else R.string.collapsed)
    val toggleLabel = stringResource(if (expanded) R.string.hide_details else R.string.show_details)
    val approval = ToolApprovalMark.of(tool)
    val denialReason = toolDenialReason(tool)

    EntryBox(modifier) {
        Column {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 48.dp)
                    .then(
                        if (hasDetail) {
                            Modifier.clickable(role = Role.Button, onClickLabel = toggleLabel) { disclose(); expanded = !expanded }
                                .semantics { stateDescription = expandedText }
                        } else {
                            Modifier
                        },
                    )
                    .semantics(mergeDescendants = true) {}
                    .padding(horizontal = 12.dp, vertical = 8.dp),
            ) {
                Icon(Icons.Filled.Build, contentDescription = null, modifier = Modifier.size(16.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                Column(modifier = Modifier.weight(1f).padding(horizontal = 8.dp)) {
                    Text(text = tool.name, style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.SemiBold)
                    if (summary != null) {
                        Text(
                            text = summary,
                            style = MaterialTheme.typography.bodySmall.monospaced,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    approval?.let { ApprovalMark(it, Modifier.testTag(ChatTestTags.toolApproval(entry.id))) }
                }
                ToolStateIcon(tool.state, stateText)
                if (hasDetail) {
                    Icon(
                        if (expanded) Icons.Filled.KeyboardArrowUp else Icons.Filled.KeyboardArrowDown,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            denialReason?.let { ToolBlockedNote(it, Modifier.testTag(ChatTestTags.toolBlocked(entry.id))) }
            if (expanded) ToolDetail(entry)
        }
    }
}

/**
 * The agent's automatic mode blocked the call, as the iPhone's note under the row: said so, with the engine's reason
 * under it, verbatim (plain text, never markdown: it is the classifier's own words). Always shown, not only expanded.
 */
@Composable
private fun ToolBlockedNote(reason: String, modifier: Modifier = Modifier) {
    val orange = SystemColor.Orange.current
    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(start = 12.dp, end = 12.dp, bottom = 10.dp)
            .background(orange.copy(alpha = 0.08f), RoundedCornerShape(10.dp))
            .border(1.dp, orange.copy(alpha = 0.3f), RoundedCornerShape(10.dp))
            .semantics(mergeDescendants = true) {}
            .padding(horizontal = 10.dp, vertical = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Icon(Icons.Filled.PanTool, contentDescription = null, tint = orange, modifier = Modifier.size(12.dp).padding(top = 2.dp))
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                text = stringResource(R.string.tool_blocked_by_auto_mode),
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.SemiBold,
            )
            SelectionContainer {
                Text(text = reason, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

/**
 * The discreet «approved automatically» mark of a tool call the engine approved on its own: a small check-shield and
 * its text, which TalkBack reads with the row. No card, nothing to answer.
 */
@Composable
private fun ApprovalMark(mark: ToolApprovalMark, modifier: Modifier = Modifier) {
    Row(modifier = modifier.padding(top = 2.dp), verticalAlignment = Alignment.CenterVertically) {
        Icon(Icons.Filled.VerifiedUser, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(12.dp))
        Text(
            text = stringResource(mark.description),
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(start = 4.dp),
        )
    }
}

@Composable
private fun ToolStateIcon(state: ChatToolState, description: String) {
    Box(modifier = Modifier.size(24.dp), contentAlignment = Alignment.Center) {
        when (state) {
            ChatToolState.Running -> CircularProgressIndicator(
                modifier = Modifier.size(16.dp).semantics { stateDescription = description },
                strokeWidth = 2.dp,
            )
            ChatToolState.Succeeded -> Icon(Icons.Filled.Check, contentDescription = description, tint = KcColors.StatusOnline, modifier = Modifier.size(18.dp))
            ChatToolState.Failed -> Icon(Icons.Filled.Close, contentDescription = description, tint = MaterialTheme.colorScheme.error, modifier = Modifier.size(18.dp))
            ChatToolState.Denied -> Icon(Icons.Filled.Lock, contentDescription = description, tint = MaterialTheme.colorScheme.error, modifier = Modifier.size(18.dp))
            is ChatToolState.Unknown -> Unit
        }
    }
}

@StringRes
private fun toolStateText(state: ChatToolState): Int = when (state) {
    ChatToolState.Running -> R.string.tool_running
    ChatToolState.Succeeded -> R.string.tool_succeeded
    ChatToolState.Failed -> R.string.tool_failed
    ChatToolState.Denied -> R.string.tool_denied
    is ChatToolState.Unknown -> R.string.tool_succeeded
}

/** A tool's detail: its input, the host's summary of its result, and its diff as text. */
@Composable
internal fun ToolDetail(entry: ChatEntry.Tool) {
    val tool = entry.tool
    val inset = if (LocalThreadDetail.current == null) 12.dp else 0.dp
    Column(modifier = Modifier.fillMaxWidth().padding(start = inset, end = inset, bottom = 12.dp).testTag(ChatTestTags.toolDetail(entry.id))) {
        ToolText.input(tool.input)?.let { DetailBlock(stringResource(R.string.tool_input), it) }
        val detail = tool.detail
        val result = listOfNotNull(detail?.secondaryInfo, detail?.resultInfo).filter { it.isNotBlank() }
        if (result.isNotEmpty()) DetailBlock(stringResource(R.string.tool_result), result.joinToString("\n"))
        tool.diff?.let { diff ->
            val (text, more) = ToolText.diff(diff)
            val title = if (diff.isNewFile) stringResource(R.string.dot_joined, diff.filePath, stringResource(R.string.git_new_file)) else diff.filePath
            DetailBlock(stringResource(R.string.tool_diff), text, subtitle = title, diff = true)
            if (more > 0) {
                Text(text = pluralStringResource(R.plurals.lines_more, more, more), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.outline)
            }
        }
    }
}

/** A titled block of monospaced text that scrolls sideways; [diff] colors added and removed lines. */
@Composable
private fun DetailBlock(title: String, text: String, subtitle: String? = null, diff: Boolean = false) {
    Text(
        text = title,
        style = MaterialTheme.typography.labelMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(top = 8.dp, bottom = 2.dp).semantics { heading() },
    )
    if (subtitle != null) {
        Text(text = subtitle, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.outline, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
    Surface(
        color = MaterialTheme.colorScheme.surfaceContainerHighest,
        contentColor = MaterialTheme.colorScheme.onSurface,
        shape = RoundedCornerShape(8.dp),
        modifier = Modifier.fillMaxWidth(),
    ) {
        SelectionContainer {
            Column(modifier = Modifier.horizontalScroll(rememberScrollState()).padding(8.dp)) {
                val style = MaterialTheme.typography.bodySmall.monospaced
                if (diff) {
                    text.lines().forEach { line ->
                        Text(text = line, style = style, color = DiffLineKind.of(line).color, softWrap = false)
                    }
                } else {
                    Text(text = text, style = style, softWrap = false)
                }
            }
        }
    }
}

/** A subagent (Task): its kind, its task, what it runs now and how many tools it ran. */
@Composable
internal fun SubagentItem(entry: ChatEntry.Subagent, modifier: Modifier) {
    val subagent = entry.subagent
    val stateText = stringResource(if (subagent.running) R.string.subagent_working else R.string.subagent_finished)
    EntryBox(modifier) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.semantics(mergeDescendants = true) {}.padding(horizontal = 12.dp, vertical = 8.dp),
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(text = subagentTypeText(subagent.subagentType), style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.SemiBold)
                subagent.description?.let {
                    Text(text = it, style = MaterialTheme.typography.bodyMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
                }
                val count = subagent.toolCount.toInt()
                val tools = if (count > 0) pluralStringResource(R.plurals.subagent_tool_count, count, count) else null
                val now = subagent.currentTool?.takeIf { subagent.running }?.let { stringResource(R.string.subagent_current_tool, it) }
                Text(
                    text = listOfNotNull(now, tools, stateText).joinToString(" · "),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (subagent.running) {
                CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
            } else {
                Icon(Icons.Filled.CheckCircle, contentDescription = null, tint = KcColors.StatusOnline, modifier = Modifier.size(18.dp))
            }
        }
    }
}

/**
 * A subagent's message to this session, above all its final report (`peer_kind` `subagent`): folded to one line in
 * the subagent card's style, «Informe de subagente»; tapping it unfolds the report. Never the user's bubble.
 */
@Composable
internal fun SubagentReportItem(id: String, text: String, modifier: Modifier) {
    val disclose = LocalChatDisclosure.current
    var expanded by rememberSaveable(id) { mutableStateOf(false) }
    val expandedText = stringResource(if (expanded) R.string.expanded else R.string.collapsed)
    val toggleLabel = stringResource(if (expanded) R.string.hide_details else R.string.show_details)
    EntryBox(modifier.testTag(ChatTestTags.subagentReport(id))) {
        Column {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 48.dp)
                    .clickable(role = Role.Button, onClickLabel = toggleLabel) { disclose(); expanded = !expanded }
                    .semantics { stateDescription = expandedText }
                    .semantics(mergeDescendants = true) {}
                    .padding(horizontal = 12.dp, vertical = 8.dp),
            ) {
                Icon(Icons.Filled.Groups, contentDescription = null, modifier = Modifier.size(16.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(
                    text = stringResource(R.string.subagent_report_title),
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.weight(1f).padding(horizontal = 8.dp),
                )
                Icon(
                    if (expanded) Icons.Filled.KeyboardArrowUp else Icons.Filled.KeyboardArrowDown,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (expanded) {
                SelectionContainer {
                    AgentMarkdown(text, Modifier.padding(start = 12.dp, end = 12.dp, bottom = 12.dp))
                }
            }
        }
    }
}

/** The subagent types iOS names; any other is shown as the host sent it. */
@Composable
private fun subagentTypeText(type: String): String = when (type) {
    "", "unknown" -> stringResource(R.string.chat_peer_subagent)
    "general-purpose" -> stringResource(R.string.subagent_type_general_purpose)
    "Explore" -> stringResource(R.string.subagent_type_explore)
    "Plan" -> stringResource(R.string.subagent_type_plan)
    "statusline-setup" -> stringResource(R.string.subagent_type_statusline_setup)
    "claude-code-guide" -> stringResource(R.string.subagent_type_claude_code_guide)
    else -> type
}

/** A permission prompt as it stays in the chat, with its answer once there is one. */
@Composable
internal fun PermissionItem(entry: ChatEntry.Permission, modifier: Modifier) {
    val permission = entry.permission
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = modifier.fillMaxWidth().semantics(mergeDescendants = true) {}.padding(vertical = 4.dp),
    ) {
        Icon(Icons.Filled.Lock, contentDescription = null, tint = MaterialTheme.colorScheme.tertiary, modifier = Modifier.size(16.dp))
        Text(
            text = stringResource(R.string.permission_tool, permission.tool),
            style = MaterialTheme.typography.labelLarge,
            modifier = Modifier.padding(horizontal = 8.dp),
        )
        Text(
            text = stringResource(permissionOutcomeText(permission.outcome)),
            style = MaterialTheme.typography.labelMedium,
            color = when (permission.outcome) {
                ChatPermissionOutcome.Denied -> MaterialTheme.colorScheme.error
                null, ChatPermissionOutcome.Closed -> MaterialTheme.colorScheme.tertiary
                else -> KcColors.StatusOnline
            },
        )
    }
}

@StringRes
private fun permissionOutcomeText(outcome: ChatPermissionOutcome?): Int = when (outcome) {
    null -> R.string.permission_pending
    ChatPermissionOutcome.Allowed -> R.string.permission_allowed
    ChatPermissionOutcome.AllowedAlways -> R.string.permission_allowed_always
    ChatPermissionOutcome.Denied -> R.string.permission_denied
    ChatPermissionOutcome.Closed -> R.string.permission_closed
    is ChatPermissionOutcome.Unknown -> R.string.permission_allowed
}

/** The files a turn changed, with their added and removed lines. */
@Composable
internal fun FilesItem(entry: ChatEntry.Files, modifier: Modifier) {
    EntryBox(modifier) {
        Column(modifier = Modifier.semantics(mergeDescendants = true) {}.padding(horizontal = 12.dp, vertical = 8.dp)) {
            Text(text = stringResource(R.string.files_changed), style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.SemiBold)
            entry.files.files.forEach { file ->
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        text = file.path,
                        style = MaterialTheme.typography.bodySmall.monospaced,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        text = stringResource(R.string.file_change_lines, file.additions.toInt(), file.deletions.toInt()),
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}

/** A status line (cancelled, compacted, session started…), centered. */
@Composable
internal fun StatusItem(entry: ChatEntry.Status, modifier: Modifier) {
    val status = entry.status
    val texts = engineTextRenderer()
    val text = status.message?.let { texts.render(it, R.string.status_note) }
        ?: statusText(status.code)?.let { stringResource(it) } ?: status.text ?: stringResource(R.string.status_note)
    Text(
        text = text,
        style = MaterialTheme.typography.labelMedium,
        color = MaterialTheme.colorScheme.outline,
        textAlign = TextAlign.Center,
        modifier = modifier.fillMaxWidth().padding(vertical = 4.dp),
    )
}

/** The app's text for a status code; null for one it does not know (the host's fallback text is shown). */
@StringRes
private fun statusText(code: ChatStatusCode): Int? = when (code) {
    ChatStatusCode.Cancelled -> R.string.status_cancelled
    ChatStatusCode.Compacted -> R.string.chat_status_compacted
    ChatStatusCode.SessionStarted -> R.string.session_started
    ChatStatusCode.SessionEnded -> R.string.session_ended
    ChatStatusCode.ContextCleared -> R.string.chat_status_context_cleared
    ChatStatusCode.BackgroundTurn -> R.string.chat_status_background_turn
    // Its text is the engine's message, which names the agent and the command.
    ChatStatusCode.CommandUnsupported -> null
    // The engine's message too: the agent turned voice mode off, and why.
    ChatStatusCode.VoiceEnded -> null
    is ChatStatusCode.Unknown -> null
}

/**
 * What the chat shows for an error of the agent: its message in the language of [texts]; «Error» when it comes out
 * blank (an unknown code with an empty fallback).
 */
internal fun ChatError.shown(texts: EngineTextRenderer): String = texts.render(message, R.string.chat_error)

/** An error of the agent. */
@Composable
internal fun ErrorItem(entry: ChatEntry.Error, modifier: Modifier) {
    if (entry.error.message.code == "agent_terminal_unavailable") {
        val peer = ai.koecode.koewire.ChatPeer(entry.id, entry.error.shown(engineTextRenderer()), false, ai.koecode.koewire.ChatPeerKind.App)
        AppNotice(entry.id, peer, modifier)
        return
    }
    EntryBox(modifier, color = MaterialTheme.colorScheme.errorContainer, contentColor = MaterialTheme.colorScheme.onErrorContainer) {
        Row(modifier = Modifier.semantics(mergeDescendants = true) {}.padding(horizontal = 12.dp, vertical = 8.dp)) {
            Icon(Icons.Filled.Warning, contentDescription = stringResource(R.string.chat_error), modifier = Modifier.size(18.dp))
            SelectionContainer(modifier = Modifier.padding(start = 8.dp)) {
                Text(text = entry.error.shown(engineTextRenderer()), style = MaterialTheme.typography.bodyMedium)
            }
        }
    }
}

/** The rounded box of an entry of the chat's activity (a tool, a subagent, the files changed, an error). */
@Composable
private fun EntryBox(
    modifier: Modifier,
    color: Color = MaterialTheme.colorScheme.surfaceContainer,
    contentColor: Color = contentColorFor(color),
    content: @Composable () -> Unit,
) {
    Surface(color = color, contentColor = contentColor, shape = RoundedCornerShape(12.dp), modifier = modifier.fillMaxWidth(), content = content)
}
