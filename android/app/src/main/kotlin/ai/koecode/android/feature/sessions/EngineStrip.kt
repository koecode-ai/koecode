// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import ai.koecode.android.feature.common.*
import ai.koecode.koewire.EngineColor
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.ui.theme.SystemColor
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Computer
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SelectableChipColors
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/**
 * The engines above the general lists (the iPhone's `EngineStatusStrip`): «All», then one chip per paired engine in
 * the registry's order, with its name and its status dot (no reason: that is the offline card's), tinted with the
 * engine's colour as the iPhone's are ([engineChipColors]). Tapping an engine filters the list to it; tapping it again,
 * or «All», shows every engine again.
 */
@Composable
fun EngineStrip(model: SessionListModel, onAll: () -> Unit, onEngine: (engineId: String) -> Unit, modifier: Modifier = Modifier) {
    Row(
        modifier = modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState())
            .padding(horizontal = 16.dp)
            .testTag(SessionsTestTags.ENGINE_STRIP),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        FilterChip(
            selected = model.engineFilter == null,
            onClick = onAll,
            label = { Text(text = stringResource(R.string.engine_filter_all)) },
            modifier = Modifier.testTag(SessionsTestTags.ENGINE_ALL),
        )
        model.engines.forEach { engine ->
            val description = engine.notice?.explain(engine.engineId, engine.name)?.label()
                ?: stringResource(R.string.engine_status_label, engine.name, stringResource(R.string.connected))
            FilterChip(
                selected = model.engineFilter == engine.engineId,
                onClick = { onEngine(engine.engineId) },
                label = { Text(text = engine.name, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                leadingIcon = { NoticeMark(engine.notice) },
                colors = engineChipColors(engine.color),
                // The dot's state, which the eye reads from its colour, said in words.
                modifier = Modifier.semantics { contentDescription = description }.testTag(SessionsTestTags.engineChip(engine.engineId)),
            )
        }
    }
}

/**
 * An engine chip's colours with [color]: unselected, a container of the colour at 22 % (the iPhone's glass tint);
 * selected, filled with it under a white label. Without a colour, or one this app does not know, the chip's own.
 */
@Composable
private fun engineChipColors(color: EngineColor?): SelectableChipColors {
    val tint = color?.systemColor()?.current ?: return FilterChipDefaults.filterChipColors()
    return FilterChipDefaults.filterChipColors(
        containerColor = tint.copy(alpha = 0.22f),
        selectedContainerColor = tint,
        selectedLabelColor = Color.White,
    )
}

/** The system colour an engine's colour names (the iPhone's `EngineColor.tint`); null for a value this app does not know. */
internal fun EngineColor.systemColor(): SystemColor? = when (this) {
    EngineColor.Blue -> SystemColor.Blue
    EngineColor.Purple -> SystemColor.Purple
    EngineColor.Teal -> SystemColor.Teal
    EngineColor.Orange -> SystemColor.Orange
    EngineColor.Pink -> SystemColor.Pink
    EngineColor.Indigo -> SystemColor.Indigo
    EngineColor.Mint -> SystemColor.Mint
    EngineColor.Brown -> SystemColor.Brown
    is EngineColor.Unknown -> null
}

/** The engine a row belongs to, while the list mixes engines ([SessionListModel.labelsRows]). */
@Composable
fun EngineLabel(name: String, modifier: Modifier = Modifier) {
    val description = stringResource(R.string.engine_of_row, name)
    Row(
        modifier = modifier.testTag(SessionsTestTags.ENGINE_LABEL).clearAndSetSemantics { contentDescription = description },
        horizontalArrangement = Arrangement.spacedBy(4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.Filled.Computer, contentDescription = null, modifier = Modifier.size(12.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(
            text = name,
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}
