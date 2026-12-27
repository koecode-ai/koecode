// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.ui

import ai.koecode.ui.theme.KcColors
import ai.koecode.ui.theme.LocalThreadDetail
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

/** A unified-diff line (the chat's diffs and git's): added, removed, a hunk's header, or context. */
enum class DiffLineKind {
    Added, Removed, Header, Context;

    /** Its text's colour. */
    val color: Color
        @Composable get() = when (this) {
            Added -> LocalThreadDetail.current?.added ?: KcColors.StatusOnline
            Removed -> LocalThreadDetail.current?.removed ?: MaterialTheme.colorScheme.error
            Header -> MaterialTheme.colorScheme.outline
            Context -> Color.Unspecified
        }

    /** Its row's background, where a diff is shown as rows. */
    val background: Color
        @Composable get() = when (this) {
            Added -> KcColors.StatusOnline.copy(alpha = 0.12f)
            Removed -> MaterialTheme.colorScheme.error.copy(alpha = 0.12f)
            Header -> MaterialTheme.colorScheme.surfaceContainerHighest
            Context -> Color.Transparent
        }

    companion object {
        fun of(line: String): DiffLineKind = when {
            line.startsWith("+") -> Added
            line.startsWith("-") -> Removed
            line.startsWith("@@") -> Header
            else -> Context
        }
    }
}
