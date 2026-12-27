// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.onboarding

import ai.koecode.android.R
import ai.koecode.android.settings.OnboardingStep
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp

@Composable
internal fun WelcomeBar(step: OnboardingStep, previous: (() -> Unit)?, action: @Composable () -> Unit) {
    val count = OnboardingStep.Done.ordinal
    val page = stringResource(R.string.welcome_page_indicator, step.ordinal + 1, count)
    Box(Modifier.fillMaxWidth().padding(16.dp), contentAlignment = Alignment.Center) {
        Row(Modifier.widthIn(max = 560.dp).fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.weight(1f)) {
                if (previous != null) TextButton(onClick = previous) { Text(stringResource(R.string.previous)) }
            }
            Row(Modifier.semantics { contentDescription = page }, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                repeat(count) {
                    val color = if (it == step.ordinal) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outlineVariant
                    Spacer(Modifier.size(7.dp).background(color, CircleShape))
                }
            }
            Box(Modifier.weight(1f), contentAlignment = Alignment.CenterEnd) { action() }
        }
    }
}
