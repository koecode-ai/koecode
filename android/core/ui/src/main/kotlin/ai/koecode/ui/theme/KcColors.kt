// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.ui.theme

import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color

/**
 * The colour tokens: the KC brand colours for the marks
 * and accents, and the iPhone app's own surfaces, text and accent (iOS's system colours) for the screens.
 * The screens never use these directly: they read MaterialTheme.colorScheme, built from them in KoeCodeTheme.
 * The exception is the status colours at the end, which Material's scheme has no role for.
 */
object KcColors {
    // Brand.
    val Blue = Color(0xFF0A84FF) // brand-primary / brand-blue: actions, links, active states
    val BlueLight = Color(0xFF4FA6FF) // hover
    val BlueDark = Color(0xFF0659B5) // button edge, pressed state
    val Indigo = Color(0xFF4A2BB0) // icon field
    val IndigoDeep = Color(0xFF23208A) // icon field (deep end), hard shadows
    val Purple = Color(0xFFBF5AF2) // thinking, brand ramp
    val Pink = Color(0xFFFF6B9D) // soft errors, brand ramp
    val Cyan = Color(0xFF00D4AA) // listening
    val Ice = Color(0xFFEEF4FF) // emphasis on dark
    val KoeWhite = Color(0xFFF4F8FF) // the K
    val Core = Color(0xFF05070C) // the icon's core
    val OnBlue = Color(0xFF050912) // text on Blue (white falls short of contrast)

    // Surfaces and text: the iPhone app's, which are iOS's system colours (apple/Shared/Views/AppBackground.swift
    // draws systemBackground; rows and cards are system materials; text is label / secondaryLabel). The values
    // are Apple's published ones for each system colour, so both apps read the same in the same theme.
    // Dark.
    val SystemBackgroundDark = Color(0xFF000000) // systemBackground
    val SecondaryBackgroundDark = Color(0xFF1C1C1E) // secondarySystemBackground, systemGray6
    val TertiaryBackgroundDark = Color(0xFF2C2C2E) // tertiarySystemBackground, systemGray5
    val Gray4Dark = Color(0xFF3A3A3C) // systemGray4
    val SeparatorDark = Color(0xFF38383A) // opaqueSeparator
    val LabelDark = Color(0xFFFFFFFF) // label
    val SecondaryLabelDark = Color(0x99EBEBF5) // secondaryLabel
    val BlueDarkMode = Color(0xFF0A84FF) // systemBlue (the accent: the asset catalog leaves AccentColor to the system)
    val PurpleDarkMode = Color(0xFFBF5AF2) // systemPurple
    val RedDarkMode = Color(0xFFFF453A) // systemRed
    // Light.
    val SystemBackgroundLight = Color(0xFFFFFFFF) // systemBackground
    val SecondaryBackgroundLight = Color(0xFFF2F2F7) // secondarySystemBackground, systemGray6
    val Gray5Light = Color(0xFFE5E5EA) // systemGray5
    val Gray4Light = Color(0xFFD1D1D6) // systemGray4
    val SeparatorLight = Color(0xFFC6C6C8) // opaqueSeparator
    val LabelLight = Color(0xFF000000) // label
    val SecondaryLabelLight = Color(0x993C3C43) // secondaryLabel
    val BlueLightMode = Color(0xFF007AFF) // systemBlue
    val PurpleLightMode = Color(0xFFAF52DE) // systemPurple
    val RedLightMode = Color(0xFFFF3B30) // systemRed
    val SystemGray = Color(0xFF8E8E93) // systemGray, the same in both

    // Status, the same in both themes (read on dark and on light surfaces alike): fixed values of the system
    // colours, so a status reads like the same colour elsewhere. One green for every success.
    val StatusOnline: Color get() = SystemColor.Green.light // connected, ready, done, allowed, added
    val StatusPending: Color get() = SystemColor.Orange.dark // connecting, waiting, modified
    val StatusError: Color get() = SystemColor.Red.dark // failed, deleted, conflicted
    val StatusUntracked: Color get() = SystemColor.Yellow.dark // git: a file git does not track yet
}

/** Only expanded chat steps use these colours, including their shared diff rows. */
class ThreadDetailColors(dark: Boolean) {
    val background = if (dark) Color(0xFF09090B) else Color(0xFFE4E4EA)
    val secondary = if (dark) Color(0xFFB8B8C2) else Color(0xFF505058)
    val added = if (dark) Color(0xFF72DF97) else Color(0xFF105C32)
    val removed = if (dark) Color(0xFFFF938C) else Color(0xFF92202A)
}

val LocalThreadDetail = staticCompositionLocalOf<ThreadDetailColors?> { null }
