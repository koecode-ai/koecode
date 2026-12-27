// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import ai.koecode.android.feature.common.blockText
import ai.koecode.android.feature.knowledge.relativeTime
import ai.koecode.android.text.engineTextRenderer
import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertReason
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.ui.FormSheet
import ai.koecode.ui.theme.SystemColor
import androidx.annotation.StringRes
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.filled.AccountTree
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Report
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

// «Lo que te espera», as the iPhone draws it: one card per item of the engines' list, and an escalation's detail in a
// sheet, where it is answered.

/** What an item waits for, in the app's language: the permission, the question, the block with its reason… */
@Composable
private fun reasonText(alert: Alert, retryAt: Long?): String = when (alert.reason) {
    AlertReason.Permission -> stringResource(R.string.attention_permission)
    AlertReason.Question -> stringResource(R.string.attention_question)
    AlertReason.Blocked -> blockText(alert.blockReason, retryAt)
    AlertReason.PlanNeedsYou -> stringResource(R.string.waiting_reason_plan)
    else -> stringResource(R.string.attention_waiting)
}

/**
 * An item: its title (the session's, the plan's, or an escalation's topic), what it waits for (an escalation's, the
 * engine's «Decide: …» or «Te toca: …», up to two lines in grey), where it is from, its engine and since when.
 */
@Composable
fun WaitingRowCard(item: WaitingItem, onOpen: () -> Unit, modifier: Modifier = Modifier) {
    val now = remember(item.since) { System.currentTimeMillis() }
    val renderer = engineTextRenderer()
    val blocking = (item.target as? WaitingTarget.Escalation)?.item?.blocking == true
    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp)
            .listCard()
            .clickable(enabled = item.target != WaitingTarget.Nothing, role = Role.Button, onClick = onOpen)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Icon(
            imageVector = if (item.alert.reason == AlertReason.Escalation) Icons.Filled.Report else Icons.Filled.AccountTree,
            contentDescription = null,
            tint = if (blocking) SystemColor.Red.current else SystemColor.Orange.current,
            modifier = Modifier.size(20.dp),
        )
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(text = renderer.render(item.alert.title), fontWeight = FontWeight.Medium, maxLines = 2, overflow = TextOverflow.Ellipsis)
            item.engineName?.let { EngineLabel(it) }
            val engineLine = item.engineLine
            if (engineLine != null) {
                Text(
                    text = renderer.render(engineLine),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            } else {
                Text(
                    text = reasonText(item.alert, item.retryAt),
                    style = MaterialTheme.typography.labelSmall,
                    fontWeight = FontWeight.Medium,
                    color = if (blocking) SystemColor.Red.current else SystemColor.Orange.current,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                item.origin?.let {
                    Text(
                        text = it,
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                }
                Text(
                    text = relativeTime(minOf(item.since, now), now),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                )
            }
        }
    }
}

/**
 * An escalation open, as on the iPhone and the Mac: its context, the options with Koe's pick and its reason, the answer in
 * the user's words, or «Hecho» for something only the user can do, and «Ir a la sesión» when it is tied to one.
 */
@Composable
fun DecisionDetailSheet(
    item: InboxItem,
    onAnswer: (optionIndex: Int?, text: String?) -> Unit,
    onGoToSession: () -> Unit,
    onDismiss: () -> Unit,
) {
    var text by rememberSaveable(item.engineId, item.id) { mutableStateOf(item.attempt?.text.orEmpty()) }
    val sending = item.attempt?.failed == false
    val enabled = item.canAnswer && !sending
    val sendingAction = sending && item.attempt?.option == null
    FormSheet(onDismiss = onDismiss, modifier = Modifier.testTag(SessionsTestTags.DECISION_DETAIL)) {
        Text(text = item.decision.title, style = MaterialTheme.typography.titleMedium)
        item.origin?.let { Text(text = it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
        if (item.decision.context.isNotEmpty()) {
            Text(text = item.decision.context, style = MaterialTheme.typography.bodyMedium)
        }
        when (item.answer) {
            InboxAnswer.Choose -> {
                if (item.decision.options.isNotEmpty()) SheetSectionTitle(R.string.waiting_escalation_options)
                item.decision.options.forEachIndexed { index, option ->
                    OptionCard(
                        label = option.label,
                        detail = option.detail,
                        recommended = item.recommended == index,
                        attempt = item.attempt?.takeIf { it.option == index },
                        enabled = enabled,
                        onClick = { onAnswer(index, null) },
                        modifier = Modifier.testTag(SessionsTestTags.decisionOption(index)),
                    )
                }
                val reason = item.decision.recommendationReason
                if (item.recommended != null && !reason.isNullOrEmpty()) {
                    Text(
                        text = stringResource(R.string.decision_recommendation_reason, reason),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                SheetSectionTitle(R.string.waiting_escalation_answer)
                FreeAnswer(text, { text = it }, enabled, sendingAction, onSend = { onAnswer(null, text) })
            }
            InboxAnswer.Done -> {
                Button(onClick = { onAnswer(null, null) }, enabled = enabled, modifier = Modifier.fillMaxWidth().testTag(SessionsTestTags.DECISION_DONE)) {
                    Icon(Icons.Filled.Check, contentDescription = null, modifier = Modifier.size(18.dp))
                    Text(text = stringResource(if (sendingAction) R.string.delivery_sending else R.string.waiting_escalation_done), modifier = Modifier.padding(start = 8.dp))
                }
            }
            InboxAnswer.None -> Unit
        }
        item.attempt?.takeIf { it.option == null && it.failed }?.let { AnswerStatus(it) }
        if (item.session != null) {
            TextButton(onClick = onGoToSession) {
                Icon(Icons.AutoMirrored.Filled.ArrowForward, contentDescription = null, modifier = Modifier.size(18.dp))
                Text(text = stringResource(R.string.waiting_escalation_go_to_session), modifier = Modifier.padding(start = 8.dp))
            }
        }
    }
}

/** The title over a part of the sheet («Opciones», «Tu respuesta»), as the iPhone's form sections. */
@Composable
private fun SheetSectionTitle(@StringRes title: Int) {
    Text(text = stringResource(title), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(top = 4.dp))
}

/** One option: its label and detail, with «Recomendada» on Koe's pick. */
@Composable
private fun OptionCard(label: String, detail: String?, recommended: Boolean, attempt: AnswerAttempt?, enabled: Boolean, onClick: () -> Unit, modifier: Modifier = Modifier) {
    val shape = RoundedCornerShape(10.dp)
    Column(
        modifier = modifier
            .fillMaxWidth()
            .alpha(if (!enabled && attempt == null) 0.5f else 1f)
            .then(if (attempt != null) Modifier.background(MaterialTheme.colorScheme.primary.copy(alpha = 0.10f), shape) else Modifier)
            .border(
                width = if (recommended) 2.dp else 1.dp,
                color = if (recommended) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outlineVariant,
                shape = shape,
            )
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 16.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Row(verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(text = label, fontWeight = FontWeight.Medium, modifier = Modifier.weight(1f))
            val sending = attempt?.failed == false
            val hidden = Modifier.alpha(0f).clearAndSetSemantics {}
            // Measure both badges throughout delivery so wrapped titles keep the same width.
            Box(contentAlignment = Alignment.TopEnd) {
                if (recommended) {
                    Text(
                        text = stringResource(R.string.inbox_answer_recommended),
                        style = MaterialTheme.typography.labelSmall,
                        fontWeight = FontWeight.SemiBold,
                        color = MaterialTheme.colorScheme.primary,
                        modifier = if (sending) hidden else Modifier,
                    )
                }
                Row(
                    modifier = if (sending) Modifier.semantics { liveRegion = LiveRegionMode.Polite } else hidden,
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    if (sending) CircularProgressIndicator(modifier = Modifier.size(12.dp), strokeWidth = 2.dp)
                    else Box(Modifier.size(12.dp))
                    Text(stringResource(R.string.delivery_sending), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.primary)
                }
            }
        }
        if (!detail.isNullOrEmpty()) Text(text = detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (attempt?.failed == true) AnswerStatus(attempt, Modifier.padding(top = 6.dp))
    }
}

@Composable
private fun AnswerStatus(attempt: AnswerAttempt, modifier: Modifier = Modifier) {
    val requester = remember { BringIntoViewRequester() }
    LaunchedEffect(attempt) { requester.bringIntoView() }
    Text(
        text = stringResource(if (attempt.failed) R.string.waiting_escalation_answer_failed else R.string.delivery_sending),
        style = MaterialTheme.typography.labelMedium,
        color = if (attempt.failed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary,
        modifier = modifier.bringIntoViewRequester(requester).semantics { liveRegion = LiveRegionMode.Polite },
    )
}

/** «Contesta con tus palabras» with «Enviar»: the user's own words. */
@Composable
private fun FreeAnswer(
    text: String,
    onText: (String) -> Unit,
    enabled: Boolean,
    sending: Boolean,
    onSend: () -> Unit,
    @StringRes placeholder: Int = R.string.waiting_escalation_answer_placeholder,
) {
    val ready = enabled && text.isNotBlank()
    OutlinedTextField(
        value = text,
        onValueChange = onText,
        enabled = enabled,
        placeholder = { Text(text = stringResource(placeholder)) },
        maxLines = 6,
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
        keyboardActions = KeyboardActions(onSend = { if (ready) onSend() }),
        modifier = Modifier.fillMaxWidth().testTag(SessionsTestTags.DECISION_TEXT),
    )
    Button(onClick = onSend, enabled = ready, modifier = Modifier.testTag(SessionsTestTags.DECISION_SEND)) {
        Text(text = stringResource(if (sending) R.string.delivery_sending else R.string.waiting_escalation_send))
    }
}
