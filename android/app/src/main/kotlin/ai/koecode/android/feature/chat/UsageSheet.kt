// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.feature.sessions.AgentIconView
import ai.koecode.android.feature.sessions.agentName
import ai.koecode.koewire.SessionUsage
import ai.koecode.koewire.UsageWindow
import ai.koecode.testtags.ChatTestTags
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material.icons.outlined.AccountCircle
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp

/**
 * The usage sheet, opened from the indicators under the chat, as the iPhone's: first the subscription of every agent
 * the engine has windows for (the session's agent first), each with its account, the engine's warning, and every
 * window with its percentage and when it resets; then the session's
 * tokens ([UsageTexts.rows]: the context as a count, and how full the auto-compact window is with its neutral bar when
 * the agent tells it, with the note of [UsageTexts.note] under the rows). Only what the engines and agents publish;
 * nothing is sent to the session.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun UsageSheet(
    usage: SessionUsage?,
    subscriptions: List<SubscriptionStatus>,
    texts: UsageTexts,
    plan: SubscriptionTexts,
    onDismiss: () -> Unit,
) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = false),
        modifier = Modifier.testTag(ChatTestTags.USAGE_DETAIL),
    ) {
        Column(
            verticalArrangement = Arrangement.spacedBy(16.dp),
            modifier = Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(start = 24.dp, end = 24.dp, bottom = 32.dp),
        ) {
            Text(
                text = stringResource(R.string.usage_sheet_title),
                style = MaterialTheme.typography.titleLarge,
                modifier = Modifier.semantics { heading() },
            )
            if (subscriptions.isNotEmpty()) {
                SectionTitle(stringResource(R.string.subscription_usage_title))
                subscriptions.forEach { AgentSubscription(it, plan) }
            }
            val rows = usage?.let { texts.rows(it) }.orEmpty()
            if (rows.isNotEmpty()) {
                if (subscriptions.isNotEmpty()) HorizontalDivider()
                SectionTitle(stringResource(R.string.usage_title))
                Tokens(rows, usage?.let { texts.note(it) })
            }
        }
    }
}

@Composable
private fun SectionTitle(text: String) {
    Text(
        text = text,
        style = MaterialTheme.typography.titleSmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.semantics { heading() },
    )
}

/** One agent's subscription: its name, account and warning, its windows, and when the engine last asked it. */
@Composable
private fun AgentSubscription(status: SubscriptionStatus, plan: SubscriptionTexts) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            AgentIconView(status.agent.icon, size = 20.dp)
            Text(text = agentName(status.agent), style = MaterialTheme.typography.titleMedium)
        }
        status.account?.let { account ->
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Icon(
                    Icons.Outlined.AccountCircle,
                    contentDescription = stringResource(R.string.subscription_account),
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.size(16.dp),
                )
                Text(text = account, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        status.alert?.let { alert ->
            Row(verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Icon(Icons.Filled.Warning, contentDescription = null, tint = levelColor(SubscriptionLevel.Warning), modifier = Modifier.size(16.dp))
                Text(text = plan.alert(alert), style = MaterialTheme.typography.bodySmall, color = levelColor(SubscriptionLevel.Warning))
            }
        }
        status.windows.forEach { window -> Window(window, plan) }
        status.checkedAt?.let {
            Text(
                text = plan.checked(it),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/** A window: its name, its percentage (amber near the limit, red used up), and its reset. */
@Composable
private fun Window(window: UsageWindow, plan: SubscriptionTexts) {
    val used = window.usedPercent
    val color = when {
        used == null -> MaterialTheme.colorScheme.onSurface
        used >= SubscriptionUse.FULL_PERCENT -> levelColor(SubscriptionLevel.Exhausted)
        used >= SubscriptionUse.WARNING_PERCENT -> levelColor(SubscriptionLevel.Warning)
        else -> MaterialTheme.colorScheme.onSurface
    }
    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Text(text = plan.label(window), style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
            used?.let { Text(text = plan.percent(it), style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium, color = color) }
        }
        used?.let { WindowBar(it, color) }
        plan.reset(window)?.let {
            Text(text = it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/** A window's use as a bar, in its percentage's colour. */
@Composable
private fun WindowBar(percent: Long, color: Color) {
    val fraction = (percent / SubscriptionUse.FULL_PERCENT.toFloat()).coerceIn(0f, 1f)
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .height(4.dp)
            .background(MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = TRACK_ALPHA), RoundedCornerShape(50)),
    ) {
        if (fraction > 0f) Box(Modifier.fillMaxWidth(fraction).height(4.dp).background(color, RoundedCornerShape(50)))
    }
}

/** The tokens' rows, each with the bar it carries under it, and the [note] under them all. */
@Composable
private fun Tokens(rows: List<UsageRow>, note: String?) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        rows.forEach { row ->
            DetailRow(stringResource(row.label), row.value)
            row.gauge?.let { ContextBar(it, Modifier.fillMaxWidth().height(4.dp)) }
        }
        note?.let {
            Text(text = it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

@Composable
private fun DetailRow(label: String, value: String) {
    // Each side takes at most half and wraps there (a long model's name); the value goes to the right edge.
    Row(horizontalArrangement = Arrangement.SpaceBetween, modifier = Modifier.fillMaxWidth()) {
        Text(
            text = label,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f, fill = false).padding(end = 16.dp),
        )
        Text(text = value, style = MaterialTheme.typography.bodyMedium, textAlign = TextAlign.End, modifier = Modifier.weight(1f, fill = false))
    }
}

private const val TRACK_ALPHA = 0.2f
