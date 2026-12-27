// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.size
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/**
 * The app's one agent → icon mapping, wherever an agent is identified («Nueva sesión», Settings › Agentes, Settings ›
 * Koe, a session's agent): the icon of its catalogue id, drawn as generated from the common source (its tile, colours
 * and margin are the icon's own, with its dark variant in dark mode), else the generic one. Decorative: the agent's
 * name always goes beside it.
 */
@Composable
internal fun AgentIconView(icon: AgentIcon, modifier: Modifier = Modifier, size: Dp = 24.dp) {
    Image(painterResource(icon.drawable), contentDescription = null, modifier = modifier.size(size))
}

/** The name of [agent]: the engine's, untranslated, or the app's own for a native agent. */
@Composable
internal fun agentName(agent: SessionAgent): String = agent.name ?: agent.nameRes?.let { stringResource(it) } ?: agent.id

/** A session's agent in one line: its icon and its name, cut to the line. TalkBack reads the name. */
@Composable
internal fun AgentLabel(agent: SessionAgent, modifier: Modifier = Modifier, color: Color = MaterialTheme.colorScheme.onSurfaceVariant) {
    Row(modifier = modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        AgentIconView(agent.icon, size = 14.dp)
        Text(text = agentName(agent), style = MaterialTheme.typography.labelMedium, color = color, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}
