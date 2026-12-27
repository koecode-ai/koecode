// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.tasks

import ai.koecode.android.R
import ai.koecode.koewire.TaskPriority
import ai.koecode.ui.theme.KcColors
import ai.koecode.ui.theme.SystemColor
import androidx.annotation.StringRes
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Contrast
import androidx.compose.material.icons.outlined.Circle
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector

/** A column's title. */
@StringRes
fun columnTitle(column: TaskColumn): Int = when (column) {
    TaskColumn.Pending -> R.string.task_board_column_pending
    TaskColumn.InProgress -> R.string.task_board_column_in_progress
    TaskColumn.Done -> R.string.task_board_column_done
}

/** A column's colour (the iPhone's status colours: secondary, purple, green). */
@Composable
fun columnColor(column: TaskColumn): Color = when (column) {
    TaskColumn.Pending -> MaterialTheme.colorScheme.onSurfaceVariant
    TaskColumn.InProgress -> KcColors.Purple
    TaskColumn.Done -> KcColors.StatusOnline
}

/** A column's icon (the iPhone's: circle, half circle, check). */
fun columnIcon(column: TaskColumn): ImageVector = when (column) {
    TaskColumn.Pending -> Icons.Outlined.Circle
    TaskColumn.InProgress -> Icons.Filled.Contrast
    TaskColumn.Done -> Icons.Filled.CheckCircle
}

/** The priorities offered, in the menu's order. */
val PRIORITIES: List<TaskPriority> = listOf(TaskPriority.High, TaskPriority.Medium, TaskPriority.None)

/** A priority's label: P1, P2, or «Sin prioridad». */
@StringRes
fun priorityLabel(priority: TaskPriority): Int = when (priority) {
    TaskPriority.High -> R.string.task_board_priority_high
    TaskPriority.Medium -> R.string.task_board_priority_medium
    else -> R.string.tasks_no_priority
}

/** The colour of a priority's label on a card: P1 red, P2 orange; none is not shown. */
@Composable
fun priorityColor(priority: TaskPriority): Color? = when (priority) {
    TaskPriority.High -> MaterialTheme.colorScheme.error
    TaskPriority.Medium -> KcColors.StatusPending
    else -> null
}

/**
 * An area's chip colour, the same on every device: FNV-1a (64 bits) of its lower-cased name over the
 * iPhone's palette (blue, green, orange, pink, purple, teal, indigo, brown, mint, cyan).
 */
fun areaColor(area: String): SystemColor {
    var hash = -0x340d631b7bdddcdbL // FNV offset basis 14695981039346656037
    for (byte in area.lowercase().encodeToByteArray()) {
        hash = (hash xor (byte.toLong() and 0xff)) * 0x100000001b3L
    }
    return AREA_PALETTE[java.lang.Long.remainderUnsigned(hash, AREA_PALETTE.size.toLong()).toInt()]
}

private val AREA_PALETTE = listOf(
    SystemColor.Blue, SystemColor.Green, SystemColor.Orange, SystemColor.Pink, SystemColor.Purple,
    SystemColor.Teal, SystemColor.Indigo, SystemColor.Brown, SystemColor.Mint, SystemColor.Cyan,
)
