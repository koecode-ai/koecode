// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.guide.GuidePage
import ai.koecode.testtags.ProjectHeaderTestTags
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.HelpOutline
import androidx.compose.material.icons.automirrored.filled.MenuBook
import androidx.compose.material.icons.filled.AccountTree
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/**
 * The project's own screens, as the Mac's and the iPhone's project tabs: the icon of each, and its page of the guide.
 * The page ids are the ones Apple's guide uses for the same screens (`plans`, `knowledge`, and `mcp` for a screen
 * Android does not have); each app bundles its own text.
 */
enum class ProjectScreen(val icon: ImageVector, val help: GuidePage) {
    Plan(Icons.Filled.AccountTree, GuidePage.Plans),
    Knowledge(Icons.AutoMirrored.Filled.MenuBook, GuidePage.Knowledge),
}

/**
 * The header shared by the project's own screens, so the user knows where they are: Back, the screen's icon and
 * [title] with «?» right after it, to the guide's page about the screen, and the screen's [actions] on the right.
 */
@Composable
fun ProjectScreenTopBar(
    screen: ProjectScreen,
    title: String,
    onHelp: (GuidePage) -> Unit,
    onBack: () -> Unit,
    actions: @Composable RowScope.() -> Unit = {},
) {
    BackTopBar(onBack = onBack, actions = actions) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Icon(screen.icon, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
            GuideTitle(title, { onHelp(screen.help) }, Modifier.testTag(ProjectHeaderTestTags.TITLE), Modifier.testTag(ProjectHeaderTestTags.HELP))
        }
    }
}

@Composable
internal fun GuideTitle(title: String, onHelp: () -> Unit, titleModifier: Modifier = Modifier, buttonModifier: Modifier = Modifier) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = titleModifier.weight(1f, fill = false))
        IconButton(onClick = onHelp, modifier = buttonModifier) {
            Icon(
                Icons.AutoMirrored.Filled.HelpOutline,
                contentDescription = stringResource(R.string.guide_open_page, title),
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}
