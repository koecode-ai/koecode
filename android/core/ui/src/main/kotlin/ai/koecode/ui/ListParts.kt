// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemColors
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/**
 * The header of a section of a list: [title] as a heading (TalkBack jumps between headings), with
 * [leading] before it and [trailing] after it. The texts come from the caller's string resources.
 */
@Composable
fun SectionHeader(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    color: Color = MaterialTheme.colorScheme.primary,
    leading: @Composable (() -> Unit)? = null,
    trailing: @Composable (() -> Unit)? = null,
) {
    Row(
        modifier = modifier
            .fillMaxWidth()
            .heightIn(min = 48.dp)
            .padding(horizontal = 16.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        leading?.invoke()
        Text(
            text = title,
            style = MaterialTheme.typography.titleSmall,
            color = color,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.semantics { heading() },
        )
        if (subtitle != null) {
            Text(
                text = subtitle,
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
        }
        if (trailing != null) {
            Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterEnd) { trailing() }
        }
    }
}

/** A small round dot of [color]: a state at a glance (always next to a text that says it). */
@Composable
fun StatusDot(color: Color, modifier: Modifier = Modifier) {
    Box(modifier = modifier.size(10.dp).background(color, CircleShape))
}

/**
 * Asks before something that cannot be undone. [confirm] is the button that does it, drawn in the error
 * colour when [destructive]; [dismiss] closes the dialog without doing anything. Without [message] the
 * title alone asks.
 */
@Composable
fun ConfirmationDialog(
    title: String,
    message: String?,
    confirm: String,
    dismiss: String,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    destructive: Boolean = true,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        modifier = modifier,
        title = { Text(text = title) },
        text = message?.let { { Text(text = it) } },
        confirmButton = {
            TextButton(onClick = onConfirm) {
                Text(
                    text = confirm,
                    color = if (destructive) MaterialTheme.colorScheme.error else Color.Unspecified,
                )
            }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(text = dismiss) } },
    )
}

/**
 * One choice among [options], as a list of radio rows that TalkBack reads as one group: the whole row
 * selects, the radio button only shows it. [label] names each option, from the caller's string resources, and
 * [detail], when it gives one, adds a line under it, and [trailing] something at the row's end (a state's dot).
 */
@Composable
fun <T> RadioList(
    options: List<T>,
    selected: T,
    onSelect: (T) -> Unit,
    label: @Composable (T) -> String,
    modifier: Modifier = Modifier,
    colors: ListItemColors = ListItemDefaults.colors(),
    detail: @Composable (T) -> String? = { null },
    trailing: (@Composable (T) -> Unit)? = null,
) {
    Column(modifier = modifier.selectableGroup()) {
        options.forEach { option ->
            val isSelected = option == selected
            ListItem(
                modifier = Modifier.selectable(selected = isSelected, role = Role.RadioButton) { onSelect(option) },
                headlineContent = { Text(text = label(option), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                supportingContent = detail(option)?.let { text -> { Text(text = text) } },
                leadingContent = { RadioButton(selected = isSelected, onClick = null) },
                trailingContent = trailing?.let { content -> { content(option) } },
                colors = colors,
            )
        }
    }
}
