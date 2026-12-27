// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.feature.sessions.AgentIconView
import ai.koecode.android.text.engineTextRenderer
import ai.koecode.koewire.SessionUsage
import ai.koecode.testtags.ChatTestTags
import ai.koecode.ui.theme.SystemColor
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material.icons.outlined.DataUsage
import androidx.compose.material.icons.outlined.Speed
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.dp
import java.time.Instant
import java.time.ZoneId
import kotlinx.coroutines.delay

/** The texts of the usage in the screen's language. */
@Composable
internal fun rememberUsageTexts(): UsageTexts {
    val resources = LocalResources.current
    return remember(resources) { UsageTexts(resources.configuration.locales[0], resources::getString) }
}

/** The texts of the subscription in the screen's language, at [now] («6d 7h» left, «resets at…» today or on a day). */
@Composable
internal fun subscriptionTexts(now: Instant): SubscriptionTexts {
    val resources = LocalResources.current
    val renderer = engineTextRenderer()
    return remember(resources, renderer, now) {
        SubscriptionTexts(resources.configuration.locales[0], ZoneId.systemDefault(), now, resources::getString) { renderer.render(it) }
    }
}

/** The time now, moved on every minute: the time left until a window resets changes by itself. */
@Composable
internal fun minuteClock(): Instant = produceState(Instant.now()) {
    while (true) {
        delay(MINUTE_MILLIS - System.currentTimeMillis() % MINUTE_MILLIS)
        value = Instant.now()
    }
}.value

private const val MINUTE_MILLIS = 60_000L

/**
 * The usage under the chat, above the cards and the chat bar, always in sight, as the Mac's status bar shows it: the
 * session's agent's subscription (its icon, the percentage of the window the engine marks as limiting it and the time
 * until it resets: «36% 6d 7h»; amber near a limit, red used up) and how full the agent's auto-compact window is (a
 * bar and its percentage as the agent told it, always neutral; only when the agent tells it, see [TokenUsage.gauge]).
 * Each shows when the engine publishes it; they wrap to a second line rather than cut. A tap opens the usage sheet
 * ([UsageSheet]) and calls [onOpenDetail] (the meter asks the agents again). Under them, a warning stands out when a
 * window is near or at its limit.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun UsageIndicators(
    usage: SessionUsage?,
    subscription: SubscriptionStatus?,
    subscriptions: List<SubscriptionStatus>,
    onOpenDetail: () -> Unit,
) {
    val texts = rememberUsageTexts()
    val plan = subscriptionTexts(minuteClock())
    val gauge = TokenUsage.gauge(usage)
    var detail by rememberSaveable { mutableStateOf(false) }
    Column(modifier = Modifier.fillMaxWidth()) {
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
            itemVerticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .clickable(onClickLabel = stringResource(R.string.usage_show_detail), role = Role.Button) {
                    detail = true
                    onOpenDetail()
                }
                .padding(horizontal = 16.dp, vertical = 4.dp)
                .testTag(ChatTestTags.USAGE),
        ) {
            if (subscription != null) SubscriptionChip(subscription, plan)
            if (gauge != null) {
                ContextChip(gauge, texts)
            } else if (subscription == null) {
                // Tokens without the auto-compact window: only the way to their detail.
                Chip(neutral(), description = stringResource(R.string.usage_title)) {
                    Icon(Icons.Outlined.DataUsage, contentDescription = null, tint = neutral(), modifier = Modifier.size(12.dp))
                }
            }
        }
        subscription?.alert?.let { alert -> SubscriptionWarning(plan.alert(alert)) }
    }
    if (detail) UsageSheet(usage, subscriptions, texts, plan, onDismiss = { detail = false })
}

/** The colour of what is neutral in the indicators. */
@Composable
private fun neutral(): Color = MaterialTheme.colorScheme.onSurfaceVariant

/** The colour of a subscription's [level]: neutral, amber, red. */
@Composable
internal fun levelColor(level: SubscriptionLevel): Color = when (level) {
    SubscriptionLevel.Normal -> neutral()
    SubscriptionLevel.Warning -> SystemColor.Orange.current
    SubscriptionLevel.Exhausted -> SystemColor.Red.current
}

/** The figures of the indicators: small, with digits of one width so that they do not move as they change. */
@Composable
private fun figureStyle(): TextStyle = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum")

/** One indicator: a small rounded box tinted with [color], read by TalkBack as [description]. */
@Composable
private fun Chip(color: Color, description: String, modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
        modifier = modifier
            .background(color.copy(alpha = CHIP_ALPHA), RoundedCornerShape(4.dp))
            .padding(horizontal = 6.dp, vertical = 2.dp)
            .clearAndSetSemantics { contentDescription = description },
    ) { content() }
}

private const val CHIP_ALPHA = 0.12f

/** The session's agent's subscription: its icon and «36% 6d 7h»; the icon alone without a window that limits it. */
@Composable
private fun SubscriptionChip(status: SubscriptionStatus, plan: SubscriptionTexts) {
    val color = levelColor(status.level)
    Chip(color, plan.compactDescription(status), Modifier.testTag(ChatTestTags.SUBSCRIPTION)) {
        AgentIconView(status.agent.icon, size = 12.dp)
        val compact = plan.compact(status)
        if (compact != null) {
            Text(text = compact, style = figureStyle(), color = color)
        } else {
            Icon(Icons.Outlined.Speed, contentDescription = null, tint = color, modifier = Modifier.size(12.dp))
        }
    }
}

/** How full the auto-compact window is: its bar and «13%», neutral. */
@Composable
private fun ContextChip(gauge: ContextGauge, texts: UsageTexts) {
    Chip(neutral(), texts.gauge(gauge), Modifier.testTag(ChatTestTags.CONTEXT)) {
        ContextBar(gauge, Modifier.size(width = 32.dp, height = 5.dp))
        Text(text = texts.percent(gauge.percent), style = figureStyle(), color = neutral())
    }
}

/** How full the auto-compact window is, as a bar in the neutral colour: no thresholds, no zones. */
@Composable
internal fun ContextBar(gauge: ContextGauge, modifier: Modifier) {
    val shape = RoundedCornerShape(50)
    Box(modifier = modifier.background(MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = TRACK_ALPHA), shape)) {
        Box(
            modifier = Modifier
                .fillMaxHeight()
                .fillMaxWidth(gauge.fraction.coerceAtLeast(MIN_FRACTION))
                .background(neutral(), shape),
        )
    }
}

private const val TRACK_ALPHA = 0.2f
private const val MIN_FRACTION = 0.04f

/** The warning near or at the limit of the subscription, in the error's colours so that it stands out. */
@Composable
private fun SubscriptionWarning(text: String) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 12.dp, vertical = 4.dp)
            .background(MaterialTheme.colorScheme.errorContainer, MaterialTheme.shapes.small)
            .padding(horizontal = 8.dp, vertical = 6.dp)
            .testTag(ChatTestTags.SUBSCRIPTION_WARNING),
    ) {
        Icon(
            Icons.Filled.Warning,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.onErrorContainer,
            modifier = Modifier.size(18.dp),
        )
        Text(text = text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onErrorContainer)
    }
}
