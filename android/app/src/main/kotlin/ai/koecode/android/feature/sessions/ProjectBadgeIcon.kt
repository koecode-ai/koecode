// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.ui.theme.SystemColor
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Apps
import androidx.compose.material.icons.filled.Bolt
import androidx.compose.material.icons.filled.Bookmark
import androidx.compose.material.icons.filled.Cloud
import androidx.compose.material.icons.filled.Code
import androidx.compose.material.icons.filled.Description
import androidx.compose.material.icons.filled.Dns
import androidx.compose.material.icons.filled.Eco
import androidx.compose.material.icons.filled.Favorite
import androidx.compose.material.icons.filled.Flag
import androidx.compose.material.icons.filled.Folder
import androidx.compose.material.icons.filled.GraphicEq
import androidx.compose.material.icons.filled.Image
import androidx.compose.material.icons.filled.Memory
import androidx.compose.material.icons.filled.MusicNote
import androidx.compose.material.icons.filled.Public
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material.icons.filled.SportsEsports
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.filled.Terminal
import androidx.compose.material.icons.filled.ViewInAr
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * A project's badge, as the iPhone's `ProjectIconView`: its [image] (the project's picture, held by [ProjectImages]
 * and handed down by [LocalProjectImages]) when there is one; the
 * monogram of its name on its colour when its icon is the default folder; otherwise its symbol in its colour. An
 * emoji as its own icon is drawn as it is.
 */
@Composable
fun ProjectBadgeIcon(
    badge: ProjectBadge,
    size: Dp,
    modifier: Modifier = Modifier,
    image: ImageBitmap? = badge.imageHash?.let { LocalProjectImages.current[it] },
) {
    val color = badgeColor(badge.color)
    val emoji = badge.customIcon?.takeIf(::isEmoji)
    val initials = ProjectMonogram.of(badge.name).let { if (size < 16.dp) it.take(1) else it }
    Box(modifier = modifier.size(size), contentAlignment = Alignment.Center) {
        when {
            image != null -> Image(
                bitmap = image,
                contentDescription = null,
                contentScale = ContentScale.Fit,
                modifier = Modifier.size(size).clip(RoundedCornerShape(size * 0.15f)),
            )
            emoji != null -> Text(text = emoji, fontSize = (size.value * 0.7f).sp, maxLines = 1)
            badge.icon == DEFAULT_SYMBOL && initials.isNotEmpty() -> Monogram(initials, color, darkText = badge.color in DARK_TEXT, size = size)
            else -> Icon(
                imageVector = symbol(badge.icon),
                contentDescription = null,
                tint = color,
                modifier = Modifier.size(size * 0.65f),
            )
        }
    }
}

@Composable
private fun Monogram(initials: String, color: Color, darkText: Boolean, size: Dp) {
    val side = size * 0.9f
    // SwiftUI's `.gradient`: the colour, a little lighter at the top.
    val fill = Brush.verticalGradient(listOf(lerpWhite(color, 0.12f), color))
    Box(
        modifier = Modifier.size(side).clip(RoundedCornerShape(size * 0.24f)).background(fill).padding(size * 0.08f),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = initials,
            color = if (darkText) Color.Black.copy(alpha = 0.75f) else Color.White,
            fontSize = (size.value * if (initials.length > 1) 0.42f else 0.52f).sp,
            fontWeight = FontWeight.Bold,
            maxLines = 1,
            overflow = TextOverflow.Clip,
        )
    }
}

private fun lerpWhite(color: Color, fraction: Float) = Color(
    red = color.red + (1 - color.red) * fraction,
    green = color.green + (1 - color.green) * fraction,
    blue = color.blue + (1 - color.blue) * fraction,
    alpha = color.alpha,
)

/** The project's colour: a system colour by name, or a hex; blue otherwise, as on the iPhone. */
@Composable
private fun badgeColor(stored: String): Color =
    SystemColor.named(stored)?.current ?: parseHex(stored) ?: SystemColor.Blue.current

private fun parseHex(value: String): Color? {
    val hex = value.removePrefix("#")
    if (hex.length != 6) return null
    return hex.toLongOrNull(16)?.let { Color(0xFF000000 or it) }
}

/** An emoji (not an asset name): no letter or digit in it. */
private fun isEmoji(value: String): Boolean = value.isNotBlank() && value.length <= 8 && value.none { it.isLetterOrDigit() }

/** The Mac's project symbols (`ProjectIcon`), as Material draws them; the folder for any other (Android has no SF Symbols). */
private fun symbol(name: String): ImageVector = SYMBOLS[name] ?: Icons.Filled.Folder

private const val DEFAULT_SYMBOL = "folder.fill"

/** The colours whose monogram is written dark, as on the iPhone. */
private val DARK_TEXT = setOf("yellow", "teal")

private val SYMBOLS: Map<String, ImageVector> = mapOf(
    "folder.fill" to Icons.Filled.Folder,
    "chevron.left.forwardslash.chevron.right" to Icons.Filled.Code,
    "terminal.fill" to Icons.Filled.Terminal,
    "app.fill" to Icons.Filled.Apps,
    "gearshape.fill" to Icons.Filled.Settings,
    "star.fill" to Icons.Filled.Star,
    "heart.fill" to Icons.Filled.Favorite,
    "bookmark.fill" to Icons.Filled.Bookmark,
    "flag.fill" to Icons.Filled.Flag,
    "bolt.fill" to Icons.Filled.Bolt,
    "leaf.fill" to Icons.Filled.Eco,
    "globe" to Icons.Filled.Public,
    "cloud.fill" to Icons.Filled.Cloud,
    "server.rack" to Icons.Filled.Dns,
    "cpu.fill" to Icons.Filled.Memory,
    "doc.fill" to Icons.Filled.Description,
    "cube.fill" to Icons.Filled.ViewInAr,
    "gamecontroller.fill" to Icons.Filled.SportsEsports,
    "music.note" to Icons.Filled.MusicNote,
    "photo.fill" to Icons.Filled.Image,
    // Not in the Mac's picker, but in the engine's examples (and any SF Symbol can be stored).
    "waveform" to Icons.Filled.GraphicEq,
)

/** The initials of a project's name, as the iPhone's `ProjectIconView.monogram(for:)`. */
object ProjectMonogram {
    private val SEPARATORS = Regex("[\\s_/-]+")

    /**
     * The first letter of the first two words («koecode app» → «KA»); with one word, its first letter and the
     * first capital after a lower-case one («KoeCode» → «KC»), or just the first letter. Words are split on
     * spaces, `-`, `_` and `/`, and only those starting with a letter or a digit count. Empty when none does.
     */
    fun of(name: String): String {
        val words = name.split(SEPARATORS)
            .filter { it.firstOrNull()?.isLetterOrDigit() == true }
        val first = words.firstOrNull() ?: return ""
        val initial = first.first()
        if (words.size > 1) return (initial.toString() + words[1].first()).uppercase()
        for (index in 1 until first.length) {
            if (first[index].isUpperCase() && first[index - 1].isLowerCase()) return initial.uppercase() + first[index]
        }
        return initial.uppercase()
    }
}
