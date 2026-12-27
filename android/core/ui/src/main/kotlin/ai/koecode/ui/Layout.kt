// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.ui

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily

/**
 * A scaffold's content: inside the scaffold's [padding], and above the keyboard. The keyboard does not pan
 * the window (adjustResize): the content makes room for it, and a form scrolls to its field.
 */
fun Modifier.scaffoldContent(padding: PaddingValues): Modifier = padding(padding).consumeWindowInsets(padding).imePadding()

/** [this] in the monospaced font: code, paths, diffs, fingerprints. */
val TextStyle.monospaced: TextStyle
    get() = copy(fontFamily = FontFamily.Monospace)
