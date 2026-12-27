// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.feature.sessions.agentName
import android.content.ClipData
import android.content.ClipboardManager
import ai.koecode.testtags.ChatTestTags
import ai.koecode.ui.theme.SystemColor
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Checklist
import androidx.compose.material.icons.filled.Info
import androidx.compose.material.icons.filled.Visibility
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp

/**
 * The question being answered of an `AskUserQuestion`, as iOS's
 * SharedAskUserQuestionView: its header, where it is among the questions, and its options. Choosing one
 * answers it (`question.answer`); the host then moves to the next question. KoeWire's `question.answer` takes
 * only an option, so there is no free-text answer: a reply in words goes through the chat bar. «Cancel» declines
 * the whole question, as iOS's.
 */
@Composable
internal fun QuestionPromptCard(
    card: QuestionCard,
    /** The host's name, for a question that has not arrived ([QuestionCard.text] null). */
    hostName: String,
    onChoose: (optionIndex: Int) -> Unit,
    onCancel: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    PromptSurface(modifier.testTag(ChatTestTags.QUESTION_CARD)) {
        PromptHeader(Icons.Filled.Info, card.header ?: stringResource(R.string.question)) {
            if (card.count > 1) {
                val position = card.questionIndex.toInt() + 1
                val description = stringResource(R.string.inbox_answer_question_progress, position, card.count)
                Text(
                    text = stringResource(R.string.question_position, position, card.count),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.semantics { contentDescription = description },
                )
            }
        }
        if (card.withKoe) WithKoeMark(Modifier.padding(top = 6.dp).testTag(ChatTestTags.QUESTION_WITH_KOE))
        Column(modifier = Modifier.heightIn(max = 320.dp).verticalScroll(rememberScrollState())) {
            Text(
                text = card.text ?: stringResource(R.string.question_unknown, hostName),
                style = MaterialTheme.typography.bodyLarge,
                modifier = Modifier.padding(top = 8.dp, bottom = 4.dp),
            )
            card.koeNote?.let { KoeNote(it) }
            card.options.forEachIndexed { index, option ->
                OutlinedButton(
                    onClick = { onChoose(index) },
                    enabled = card.canAnswer,
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth().padding(top = 6.dp).testTag(ChatTestTags.option(index)),
                ) {
                    Column(modifier = Modifier.fillMaxWidth()) {
                        Text(text = option.label, style = MaterialTheme.typography.labelLarge)
                        option.description?.let {
                            Text(text = it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
            }
        }
        TextButton(
            onClick = onCancel,
            enabled = card.canCancel,
            modifier = Modifier.align(Alignment.End).padding(top = 4.dp).testTag(ChatTestTags.QUESTION_CANCEL),
        ) { Text(text = stringResource(R.string.cancel)) }
    }
}

/**
 * «Koe lo está mirando»: the engine routed the question to Koe first. Said, not alarming: the question can still be
 * answered here.
 */
@Composable
internal fun WithKoeMark(modifier: Modifier = Modifier) {
    Row(modifier = modifier, verticalAlignment = Alignment.CenterVertically) {
        Icon(Icons.Filled.Visibility, contentDescription = null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(14.dp))
        Text(
            text = stringResource(R.string.koe_looking_at_it),
            style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.primary,
            modifier = Modifier.padding(start = 6.dp),
        )
    }
}

/** Koe's note on a question (`koe_note`), under «Koe's note»: plain text, never markdown. */
@Composable
private fun KoeNote(note: String) {
    Surface(
        color = MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.6f),
        shape = RoundedCornerShape(10.dp),
        modifier = Modifier.fillMaxWidth().padding(top = 4.dp, bottom = 4.dp).testTag(ChatTestTags.QUESTION_KOE_NOTE),
    ) {
        Column(modifier = Modifier.padding(horizontal = 10.dp, vertical = 8.dp)) {
            Text(
                text = stringResource(R.string.koe_note_lead),
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Text(text = note, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(top = 2.dp))
        }
    }
}

/**
 * The «plan ready» card of an agent's session in plan mode that answered and waits ([PlanApproval]): its button
 * switches the session to a mode that edits and tells it to go on. Disabled while the engine is not connected.
 */
@Composable
internal fun PlanReadyCard(card: PlanCard, onApprove: () -> Unit, modifier: Modifier = Modifier) {
    PromptSurface(modifier.testTag(ChatTestTags.PLAN_CARD)) {
        PromptHeader(Icons.Filled.Checklist, stringResource(R.string.chat_plan_ready))
        Text(
            text = stringResource(R.string.chat_plan_ready_message),
            style = MaterialTheme.typography.bodyMedium,
            modifier = Modifier.padding(top = 4.dp),
        )
        Button(
            onClick = onApprove,
            enabled = card.canApprove,
            modifier = Modifier.fillMaxWidth().padding(top = 12.dp).testTag(ChatTestTags.PLAN_APPROVE),
        ) { Text(text = stringResource(R.string.chat_approve_plan)) }
    }
}

/** A prompt card's first row: its icon, its [title] as a heading, and [trailing] at the end. */
@Composable
private fun PromptHeader(icon: ImageVector, title: String, trailing: @Composable () -> Unit = {}) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Icon(icon, contentDescription = null, tint = MaterialTheme.colorScheme.tertiary, modifier = Modifier.size(18.dp))
        Text(
            text = title,
            style = MaterialTheme.typography.titleSmall,
            modifier = Modifier.weight(1f).padding(start = 8.dp).semantics { heading() },
        )
        trailing()
    }
}

@Composable
private fun PromptSurface(modifier: Modifier, content: @Composable ColumnScope.() -> Unit) {
    Surface(
        color = MaterialTheme.colorScheme.tertiaryContainer.copy(alpha = 0.35f),
        shape = RoundedCornerShape(16.dp),
        modifier = modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp),
    ) {
        Column(modifier = Modifier.padding(12.dp)) { content() }
    }
}

@Composable
internal fun SignInPrompt(card: SignInCard, computer: String, onRetry: () -> Unit) {
    val context = LocalContext.current
    val name = agentName(card.agent)
    val command = card.command
    val instructions = if (command == null) {
        stringResource(R.string.session_sign_in_host, name, computer)
    } else {
        stringResource(R.string.session_sign_in_command, computer)
    }
    PromptSurface(Modifier) {
        PromptHeader(Icons.Filled.Info, stringResource(R.string.session_sign_in, name))
        Text(instructions, style = MaterialTheme.typography.bodyMedium)
        if (command != null) {
            Text(command, modifier = Modifier.padding(vertical = 8.dp), fontFamily = FontFamily.Monospace)
        }
        FlowRow(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
            if (command != null) {
                TextButton(onClick = {
                    context.getSystemService(ClipboardManager::class.java)?.setPrimaryClip(ClipData.newPlainText(null, command))
                }) { Text(stringResource(R.string.edit_copy)) }
            }
            Button(onClick = onRetry, enabled = card.canRetry) { Text(stringResource(R.string.retry)) }
        }
    }
}
