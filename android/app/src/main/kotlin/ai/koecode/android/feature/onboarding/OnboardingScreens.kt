// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.onboarding

import ai.koecode.android.R
import ai.koecode.testtags.OnboardingTestTags
import ai.koecode.ui.KoeFoxWaving
import ai.koecode.android.feature.sessions.AgentIconResources
import ai.koecode.android.feature.sessions.AgentIconView
import ai.koecode.android.feature.sessions.AgentIcon
import ai.koecode.android.settings.OnboardingStep
import androidx.compose.foundation.Image
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.painterResource
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.GraphicEq
import androidx.compose.material.icons.filled.Forum
import androidx.compose.material.icons.filled.Smartphone
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp

/** The widest a form's content grows on a wide screen: centred, a comfortable reading width. */
private val ReadingWidth = 560.dp

@Composable
fun WelcomeScreen(onStart: () -> Unit) {
    OnboardingPage(
        step = OnboardingStep.Welcome,
        tag = OnboardingTestTags.WELCOME,
        button = stringResource(R.string.next),
        buttonTag = OnboardingTestTags.START,
        onButton = onStart,
    ) {
        Column(horizontalAlignment = Alignment.CenterHorizontally) {
            KoeFoxWaving(cell = 4.dp)
            Box(Modifier.size(78.dp).clip(RoundedCornerShape(18.dp))) {
                Image(painterResource(R.drawable.ic_launcher_background), null, Modifier.fillMaxSize())
                Image(painterResource(R.drawable.ic_launcher_foreground), null, Modifier.fillMaxSize())
            }
        }
        Text(text = stringResource(R.string.onboarding_title_headphones), style = MaterialTheme.typography.headlineSmall, textAlign = TextAlign.Center)
        Text(
            text = stringResource(R.string.onboarding_subtitle),
            style = MaterialTheme.typography.bodyLarge,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
        )
        Spacer(Modifier.height(8.dp))
        Column(verticalArrangement = Arrangement.spacedBy(14.dp), modifier = Modifier.fillMaxWidth()) {
            Idea(Icons.Filled.GraphicEq, stringResource(R.string.onboarding_feature_1))
            Idea(Icons.Filled.Forum, stringResource(R.string.onboarding_feature_2))
            Idea(Icons.Filled.Smartphone, stringResource(R.string.onboarding_feature_3))
        }
        Spacer(Modifier.height(8.dp))
        Text(
            text = stringResource(R.string.welcome_compatible),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
        )
        val first = listOf("claude_code", "codex", "copilot", "opencode")
        val agents = AgentIconResources.byId.keys.sortedBy { first.indexOf(it).takeIf { index -> index >= 0 } ?: first.size }
        FlowRow(maxItemsInEachRow = 8, horizontalArrangement = Arrangement.spacedBy(9.dp, Alignment.CenterHorizontally),
            verticalArrangement = Arrangement.spacedBy(9.dp)) {
            agents.forEach { AgentIconView(AgentIcon.of(it), size = 26.dp) }
        }
    }
}

@Composable
internal fun OnboardingPage(
    step: OnboardingStep,
    previous: (() -> Unit)? = null,
    tag: String,
    button: String,
    buttonTag: String,
    onButton: () -> Unit,
    content: @Composable ColumnScope.() -> Unit,
) {
    KcScaffold(
        modifier = Modifier.testTag(tag),
        bottomBar = {
            WelcomeBar(step, previous) {
                Button(onClick = onButton, modifier = Modifier.testTag(buttonTag)) { Text(text = button) }
            }
        },
    ) { padding ->
        Box(modifier = Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.Center) {
            Column(
                modifier = Modifier
                    .widthIn(max = ReadingWidth)
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 24.dp, vertical = 12.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(12.dp),
                content = content,
            )
        }
    }
}

@Composable
private fun Idea(icon: ImageVector, text: String, modifier: Modifier = Modifier) {
    Row(modifier = modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(16.dp)) {
        Icon(icon, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
        Text(text = text, style = MaterialTheme.typography.bodyLarge)
    }
}
