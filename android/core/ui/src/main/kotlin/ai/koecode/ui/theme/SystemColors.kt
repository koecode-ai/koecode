// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.ui.theme

import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.ui.graphics.Color

/**
 * iOS's named system colours, which the iPhone app uses for project colours, status dots and area chips
 * (`Color.blue`, `.orange`…), each with its light and dark value as Apple publishes them: the same colour
 * reads the same in both apps and both themes.
 */
enum class SystemColor(val light: Color, val dark: Color) {
    Blue(KcColors.BlueLightMode, KcColors.BlueDarkMode),
    Purple(KcColors.PurpleLightMode, KcColors.PurpleDarkMode),
    Pink(Color(0xFFFF2D55), Color(0xFFFF375F)),
    Red(KcColors.RedLightMode, KcColors.RedDarkMode),
    Orange(Color(0xFFFF9500), Color(0xFFFF9F0A)),
    Yellow(Color(0xFFFFCC00), Color(0xFFFFD60A)),
    Green(Color(0xFF34C759), Color(0xFF30D158)),
    Teal(Color(0xFF30B0C7), Color(0xFF40C8E0)),
    Gray(KcColors.SystemGray, KcColors.SystemGray),
    Indigo(Color(0xFF5856D6), Color(0xFF5E5CE6)),
    Brown(Color(0xFFA2845E), Color(0xFFAC8E68)),
    Mint(Color(0xFF00C7BE), Color(0xFF63E6E2)),
    Cyan(Color(0xFF32ADE6), Color(0xFF64D2FF)),
    ;

    /** This colour in the theme on screen. */
    val current: Color
        @Composable @ReadOnlyComposable
        get() = if (LocalDarkTheme.current) dark else light

    companion object {
        /** The colours a project can have, as the iPhone's `ProjectIconView.color(fromName:)` knows them. */
        private val PROJECT = listOf(Blue, Purple, Pink, Red, Orange, Yellow, Green, Teal, Gray)

        /** The colour of a project's stored name (`blue`, `teal`…); null for another value. */
        fun named(name: String): SystemColor? = PROJECT.firstOrNull { it.name.equals(name, ignoreCase = true) }
    }
}
