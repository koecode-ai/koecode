// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.ui.theme

import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.staticCompositionLocalOf

/**
 * Dark, the default: the iPhone app's colours in dark mode (iOS's system colours, [KcColors]), so both apps look
 * the same; KC blue is also iOS's dark systemBlue. Containers are the system greys, never tinted.
 */
val KcDarkColorScheme: ColorScheme = darkColorScheme(
    primary = KcColors.BlueDarkMode,
    onPrimary = KcColors.LabelDark,
    primaryContainer = KcColors.BlueDark,
    onPrimaryContainer = KcColors.LabelDark,
    inversePrimary = KcColors.BlueLightMode,
    secondary = KcColors.PurpleDarkMode,
    onSecondary = KcColors.LabelDark,
    secondaryContainer = KcColors.TertiaryBackgroundDark,
    onSecondaryContainer = KcColors.LabelDark,
    tertiary = KcColors.Cyan,
    onTertiary = KcColors.Core,
    tertiaryContainer = KcColors.TertiaryBackgroundDark,
    onTertiaryContainer = KcColors.LabelDark,
    background = KcColors.SystemBackgroundDark,
    onBackground = KcColors.LabelDark,
    surface = KcColors.SystemBackgroundDark,
    onSurface = KcColors.LabelDark,
    surfaceVariant = KcColors.SecondaryBackgroundDark,
    onSurfaceVariant = KcColors.SecondaryLabelDark,
    surfaceTint = KcColors.SystemGray,
    inverseSurface = KcColors.LabelDark,
    inverseOnSurface = KcColors.SystemBackgroundDark,
    error = KcColors.RedDarkMode,
    onError = KcColors.LabelDark,
    errorContainer = KcColors.TertiaryBackgroundDark,
    onErrorContainer = KcColors.RedDarkMode,
    outline = KcColors.SystemGray,
    outlineVariant = KcColors.SeparatorDark,
    scrim = KcColors.SystemBackgroundDark,
    surfaceBright = KcColors.Gray4Dark,
    surfaceDim = KcColors.SystemBackgroundDark,
    surfaceContainerLowest = KcColors.SystemBackgroundDark,
    surfaceContainerLow = KcColors.SecondaryBackgroundDark,
    surfaceContainer = KcColors.SecondaryBackgroundDark,
    surfaceContainerHigh = KcColors.TertiaryBackgroundDark,
    surfaceContainerHighest = KcColors.Gray4Dark,
)

/** Light, chosen in the settings: the iPhone app's colours in light mode. */
val KcLightColorScheme: ColorScheme = lightColorScheme(
    primary = KcColors.BlueLightMode,
    onPrimary = KcColors.SystemBackgroundLight,
    primaryContainer = KcColors.Ice,
    onPrimaryContainer = KcColors.BlueLightMode,
    inversePrimary = KcColors.BlueDarkMode,
    secondary = KcColors.PurpleLightMode,
    onSecondary = KcColors.SystemBackgroundLight,
    secondaryContainer = KcColors.Gray5Light,
    onSecondaryContainer = KcColors.LabelLight,
    tertiary = KcColors.IndigoDeep,
    onTertiary = KcColors.KoeWhite,
    tertiaryContainer = KcColors.SecondaryBackgroundLight,
    onTertiaryContainer = KcColors.IndigoDeep,
    background = KcColors.SystemBackgroundLight,
    onBackground = KcColors.LabelLight,
    surface = KcColors.SystemBackgroundLight,
    onSurface = KcColors.LabelLight,
    surfaceVariant = KcColors.SecondaryBackgroundLight,
    onSurfaceVariant = KcColors.SecondaryLabelLight,
    surfaceTint = KcColors.SystemGray,
    inverseSurface = KcColors.SecondaryBackgroundDark,
    inverseOnSurface = KcColors.LabelDark,
    error = KcColors.RedLightMode,
    onError = KcColors.SystemBackgroundLight,
    errorContainer = KcColors.SecondaryBackgroundLight,
    onErrorContainer = KcColors.RedLightMode,
    outline = KcColors.SystemGray,
    outlineVariant = KcColors.SeparatorLight,
    scrim = KcColors.LabelLight,
    surfaceBright = KcColors.SystemBackgroundLight,
    surfaceDim = KcColors.Gray5Light,
    surfaceContainerLowest = KcColors.SystemBackgroundLight,
    surfaceContainerLow = KcColors.SecondaryBackgroundLight,
    surfaceContainer = KcColors.SecondaryBackgroundLight,
    surfaceContainerHigh = KcColors.Gray5Light,
    surfaceContainerHighest = KcColors.Gray4Light,
)

/**
 * The app's Material 3 theme: the iPhone app's colours, dark by default, light when the settings say so.
 * Never dynamic color (the brand colors are the same on every device).
 */
@Composable
fun KoeCodeTheme(
    darkTheme: Boolean = true,
    content: @Composable () -> Unit,
) {
    CompositionLocalProvider(LocalDarkTheme provides darkTheme) {
        MaterialTheme(
            colorScheme = if (darkTheme) KcDarkColorScheme else KcLightColorScheme,
            content = content,
        )
    }
}

/** The theme on screen is the dark one (the app picks it in its settings, not the system's). */
val LocalDarkTheme = staticCompositionLocalOf { true }
