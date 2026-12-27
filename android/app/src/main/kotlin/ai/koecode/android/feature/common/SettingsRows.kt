// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.R
import ai.koecode.ui.RadioList
import ai.koecode.ui.theme.KcColors
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Dns
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemColors
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ProvideTextStyle
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/** One choice in a dialog; choosing closes it. */
@Composable
internal fun <T> PickerDialog(
    title: String,
    options: List<T>,
    selected: T,
    label: @Composable (T) -> String,
    onSelect: (T) -> Unit,
    onDismiss: () -> Unit,
    detail: @Composable (T) -> String? = { null },
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(text = title) },
        text = {
            Column(modifier = Modifier.heightIn(max = 420.dp).verticalScroll(rememberScrollState())) {
                RadioList(
                    options = options,
                    selected = selected,
                    onSelect = {
                        onSelect(it)
                        onDismiss()
                    },
                    label = label,
                    detail = detail,
                )
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text(text = stringResource(R.string.cancel)) } },
    )
}

/**
 * A switch on a whole row, with its explanation. When not [enabled] the row cannot be toggled, and [description]
 * should say why: TalkBack reads the title, the state and that explanation together.
 */
@Composable
internal fun SwitchRow(
    title: String,
    checked: Boolean,
    onChanged: (Boolean) -> Unit,
    description: String? = null,
    enabled: Boolean = true,
    modifier: Modifier = Modifier,
) {
    SettingsRow(
        headlineContent = { Text(text = title) },
        supportingContent = description?.let { { Text(text = it) } },
        trailingContent = { Switch(checked = checked, onCheckedChange = null, enabled = enabled) },
        modifier = modifier
            .toggleable(value = checked, enabled = enabled, role = Role.Switch, onValueChange = onChanged),
    )
}

@Composable
internal fun SettingsGroup(
    title: String? = null,
    icon: ImageVector? = null,
    subtitle: String? = null,
    horizontalPadding: androidx.compose.ui.unit.Dp = 16.dp,
    footer: String? = null,
    content: @Composable () -> Unit,
) {
    Column(Modifier.fillMaxWidth().padding(horizontal = horizontalPadding, vertical = 8.dp)) {
        if (title != null) {
            Row(
                Modifier.padding(horizontal = 12.dp, vertical = 8.dp).semantics(mergeDescendants = true) { heading() },
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (icon != null) Icon(icon, null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
                Column {
                    Text(title, style = MaterialTheme.typography.titleMedium)
                    if (subtitle != null) Text(subtitle, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
        Surface(
            modifier = Modifier.fillMaxWidth(),
            shape = MaterialTheme.shapes.extraLarge,
            color = MaterialTheme.colorScheme.surfaceContainer,
            contentColor = MaterialTheme.colorScheme.onSurface,
        ) {
            Column(Modifier.padding(vertical = 4.dp)) { content() }
        }
        if (footer != null) {
            Text(footer, modifier = Modifier.padding(horizontal = 12.dp).padding(top = 8.dp),
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

@Composable
internal fun settingsRowColors() = ListItemDefaults.colors(containerColor = Color.Transparent)

@Composable
internal fun SettingsRow(
    headlineContent: @Composable () -> Unit,
    modifier: Modifier = Modifier,
    supportingContent: (@Composable () -> Unit)? = null,
    leadingContent: (@Composable () -> Unit)? = null,
    trailingContent: (@Composable () -> Unit)? = null,
    colors: ListItemColors = settingsRowColors(),
) {
    ListItem(
        headlineContent = headlineContent,
        modifier = modifier,
        supportingContent = supportingContent,
        leadingContent = leadingContent,
        trailingContent = trailingContent?.let { { ProvideTextStyle(MaterialTheme.typography.bodyLarge, it) } },
        colors = colors,
    )
}

/** Give a list the whole row. Scroll together if an unbroken value is wider than the screen. */
@Composable
internal fun MultilineValueRow(title: String, detail: String, values: List<String>) {
    SettingsRow(
        headlineContent = { Text(title) },
        supportingContent = {
            Column(Modifier.fillMaxWidth()) {
                Text(detail)
                Column(Modifier.padding(top = 6.dp).horizontalScroll(rememberScrollState())) {
                    for (value in values) Text(value, softWrap = false, color = MaterialTheme.colorScheme.onSurface)
                }
            }
        },
    )
}

@Composable
internal fun ValueRow(
    title: String,
    value: String,
    onClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    detail: String? = null,
    action: (@Composable () -> Unit)? = null,
) {
    SettingsRow(
        headlineContent = { Text(text = title) },
        supportingContent = detail?.let { { Text(it) } },
        trailingContent = {
            Row(Modifier.widthIn(max = 200.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(value, Modifier.weight(1f, fill = false), maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (onClick != null) Icon(Icons.Filled.ExpandMore, contentDescription = null)
                action?.invoke()
            }
        },
        modifier = if (onClick != null) modifier.clickable(enabled = enabled, role = Role.Button, onClick = onClick) else modifier,
    )
}

internal class MenuChoice(
    val label: String,
    val selected: Boolean = false,
    val modifier: Modifier = Modifier,
    val onClick: (() -> Unit)? = null,
)

@Composable
internal fun DropdownRow(title: String, choices: List<MenuChoice>, modifier: Modifier = Modifier, detail: String? = null) {
    var expanded by rememberSaveable { mutableStateOf(false) }
    val colors = MaterialTheme.colorScheme
    ValueRow(
        title = title,
        detail = detail,
        value = choices.firstOrNull { it.selected }?.label.orEmpty(),
        onClick = { expanded = true },
        modifier = modifier,
        action = {
            Box {
                DropdownMenu(
                    expanded = expanded,
                    onDismissRequest = { expanded = false },
                    shape = MaterialTheme.shapes.large,
                    containerColor = colors.surfaceContainerHighest,
                    shadowElevation = 8.dp,
                    border = BorderStroke(1.dp, colors.outlineVariant),
                ) {
                    choices.forEach { choice ->
                        DropdownMenuItem(
                            text = { Text(choice.label) },
                            modifier = choice.modifier.semantics { selected = choice.selected },
                            enabled = choice.onClick != null,
                            trailingIcon = if (choice.selected) ({ Icon(Icons.Filled.Check, contentDescription = null) }) else null,
                            onClick = {
                                expanded = false
                                choice.onClick?.invoke()
                            },
                        )
                    }
                }
            }
        },
    )
}

data class SettingsEngine(val id: String, val name: String, val online: Boolean)

@Composable
internal fun EnginePicker(
    engines: List<SettingsEngine>,
    current: String?,
    hidden: List<String>,
    tag: String,
    allowOffline: Boolean,
    onSelect: (String) -> Unit,
) {
    val offline = stringResource(R.string.engine_offline)
    val needsPro = stringResource(R.string.engines_state_needs_pro)
    SettingsGroup(stringResource(R.string.agents_engine), Icons.Filled.Dns) {
        DropdownRow(
            title = stringResource(R.string.settings_view_engine),
            modifier = Modifier.testTag(tag),
            choices = engines.map { engine ->
                MenuChoice(
                    label = if (engine.online) engine.name else "${engine.name} · $offline",
                    selected = engine.id == current,
                    modifier = Modifier.testTag("$tag-${engine.id}"),
                    onClick = if (allowOffline || engine.online) ({ onSelect(engine.id) }) else null,
                )
            } + hidden.map { MenuChoice("$it · $needsPro") },
        )
    }
}

// The pending orange needs a darker tone on light cards for small supporting text.
@Composable
internal fun settingsWarningColor(): Color =
    if (MaterialTheme.colorScheme.surfaceContainer.luminance() > 0.5f) Color(0xFF884A00) else KcColors.StatusPending

/** Keep the top bar and side cutouts clear. The bottom inset belongs inside the scroll. */
@Composable
internal fun Modifier.settingsFrame(padding: PaddingValues): Modifier {
    val direction = LocalLayoutDirection.current
    return padding(
        start = padding.calculateStartPadding(direction),
        top = padding.calculateTopPadding(),
        end = padding.calculateEndPadding(direction),
    ).fillMaxSize()
}

@Composable
internal fun Modifier.settingsScroll(): Modifier =
    verticalScroll(rememberScrollState()).navigationBarsPadding()
