// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.onboarding

import ai.koecode.android.R
import ai.koecode.android.settings.OnboardingStep
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.testtags.OnboardingTestTags
import ai.koecode.ui.theme.KcColors
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp

internal data class WelcomeSummary(val name: String, val remote: Boolean, val voice: Boolean, val alerts: Boolean) {
    constructor(engine: PairedEngine, voice: Boolean, alerts: Boolean) :
        this(engine.name, engine.tailcat != null, voice, alerts)

    val connection get() = if (remote) R.string.welcome_summary_any else R.string.welcome_summary_local
    val voiceState get() = if (voice) R.string.welcome_summary_ready else R.string.welcome_summary_pending
    val alertState get() = if (alerts) R.string.welcome_summary_alerts_on else R.string.welcome_summary_alerts_off
    val subtitle get() = if (voice) R.string.all_setup_subtitle else R.string.welcome_follow
    val pending get() = !voice || !alerts
}

@Composable
internal fun OnboardingDoneScreen(summary: WelcomeSummary, previous: () -> Unit, onFinish: () -> Unit) {
    OnboardingPage(OnboardingStep.Final, previous, OnboardingTestTags.FINAL, stringResource(R.string.start),
        OnboardingTestTags.FINISH, onFinish) {
        Icon(Icons.Filled.CheckCircle, null, Modifier.size(60.dp), tint = KcColors.StatusOnline)
        Heading(R.string.all_setup, summary.subtitle)
        Spacer(Modifier.height(6.dp))
        Column(Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surfaceContainer, RoundedCornerShape(20.dp))) {
            Detail(Icons.Filled.Laptop, summary.name, summary.connection, true, Modifier.testTag(OnboardingTestTags.FINAL_ENGINE))
            HorizontalDivider()
            Detail(Icons.Filled.Mic, stringResource(R.string.voice), summary.voiceState, summary.voice, Modifier.testTag(OnboardingTestTags.FINAL_VOICE))
            HorizontalDivider()
            Detail(Icons.Filled.Notifications, stringResource(R.string.welcome_alerts), summary.alertState, summary.alerts)
        }
        if (summary.pending) Text(stringResource(R.string.welcome_summary_hint), style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
    }
}

@Composable
internal fun AlertsScreen(willAsk: Boolean, previous: () -> Unit, next: () -> Unit) {
    OnboardingPage(OnboardingStep.Alerts, previous, OnboardingTestTags.ALERTS, stringResource(R.string.next),
        OnboardingTestTags.ALERTS_NEXT, next) {
        WelcomeIcon(Icons.Filled.Notifications)
        Heading(R.string.welcome_alerts_title, R.string.welcome_alerts_hint)
        Spacer(Modifier.height(4.dp))
        Detail(Icons.Filled.Lock, stringResource(R.string.welcome_alerts_permission), R.string.welcome_alerts_permission_hint)
        Detail(Icons.Filled.ChatBubbleOutline, stringResource(R.string.welcome_alerts_question), R.string.welcome_alerts_question_hint)
        Detail(Icons.Filled.CheckCircleOutline, stringResource(R.string.welcome_alerts_done), R.string.welcome_alerts_done_hint)
        if (willAsk) Text(stringResource(R.string.welcome_alerts_android), style = MaterialTheme.typography.bodyMedium,
            textAlign = TextAlign.Center, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
internal fun WelcomeIcon(icon: ImageVector, success: Boolean = false) {
    val tint = if (success) KcColors.StatusOnline else KcColors.Blue
    Icon(icon, null, Modifier.size(84.dp).background(tint.copy(alpha = 0.14f), CircleShape).padding(20.dp), tint)
}

@Composable
internal fun Heading(title: Int, hint: Int) {
    Text(stringResource(title), style = MaterialTheme.typography.headlineSmall, textAlign = TextAlign.Center)
    Text(stringResource(hint), style = MaterialTheme.typography.bodyLarge, textAlign = TextAlign.Center,
        color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun Detail(icon: ImageVector, title: String, hint: Int, done: Boolean? = null, modifier: Modifier = Modifier) {
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    Row(modifier.fillMaxWidth().padding(horizontal = if (done == null) 0.dp else 16.dp, vertical = 10.dp),
        horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically) {
        Icon(icon, null, Modifier.size(26.dp), tint = if (done == false) muted else KcColors.Blue)
        Column(Modifier.weight(1f)) {
            Text(title, fontWeight = FontWeight.SemiBold, color = if (done == false) muted else MaterialTheme.colorScheme.onSurface)
            Text(stringResource(hint), style = MaterialTheme.typography.bodyMedium, color = muted)
        }
        if (done == true) Icon(Icons.Filled.CheckCircle, null, tint = KcColors.StatusOnline)
    }
}
