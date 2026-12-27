// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.painter.Painter
import androidx.compose.ui.unit.dp

/** Whether a menu is open: kept by the caller when something besides the menu's own button opens it (a long press). */
@Stable
class MenuState {
    var isOpen by mutableStateOf(false)
        private set

    fun open() {
        isOpen = true
    }

    fun close() {
        isOpen = false
    }
}

@Composable
fun rememberMenuState(): MenuState = remember { MenuState() }

/** What a menu holds. Every [item] closes the menu before it acts. */
class MenuScope internal constructor(private val state: MenuState) {
    /**
     * An entry: [label] from the caller's string resources, with [icon] (or another [leading] mark) before it
     * and a check after it when [checked]; [destructive] draws it in the error colour.
     */
    @Composable
    fun item(
        label: String,
        modifier: Modifier = Modifier,
        icon: Painter? = null,
        leading: @Composable (() -> Unit)? = null,
        checked: Boolean = false,
        destructive: Boolean = false,
        enabled: Boolean = true,
        onClick: () -> Unit,
    ) {
        val tint = if (destructive) MaterialTheme.colorScheme.error else Color.Unspecified
        DropdownMenuItem(
            text = { Text(text = label, color = tint) },
            leadingIcon = leading ?: icon?.let { painter ->
                { Icon(painter, contentDescription = null, tint = if (destructive) tint else MaterialTheme.colorScheme.onSurfaceVariant) }
            },
            trailingIcon = if (checked) {
                { Icon(Icons.Filled.Check, contentDescription = null) }
            } else {
                null
            },
            enabled = enabled,
            onClick = {
                state.close()
                onClick()
            },
            modifier = modifier,
        )
    }

    /** A group's title, which does nothing when touched. */
    @Composable
    fun section(title: String) {
        Text(
            text = title,
            style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
        )
    }

    @Composable
    fun divider() {
        HorizontalDivider()
    }
}

/**
 * [anchor] with a menu of [items] under it: the anchor gets the function that opens the menu (a button, or a
 * long press on a row).
 */
@Composable
fun MenuBox(
    modifier: Modifier = Modifier,
    state: MenuState = rememberMenuState(),
    anchor: @Composable (open: () -> Unit) -> Unit,
    items: @Composable MenuScope.() -> Unit,
) {
    Box(modifier = modifier) {
        anchor(state::open)
        DropdownMenu(expanded = state.isOpen, onDismissRequest = state::close) {
            remember(state) { MenuScope(state) }.items()
        }
    }
}

/** An icon button, [icon] read as [description], that opens a menu of [items]. */
@Composable
fun MenuButton(
    icon: Painter,
    description: String,
    modifier: Modifier = Modifier,
    state: MenuState = rememberMenuState(),
    items: @Composable MenuScope.() -> Unit,
) {
    MenuBox(state = state, anchor = { open ->
        IconButton(onClick = open, modifier = modifier) { Icon(icon, contentDescription = description) }
    }, items = items)
}
