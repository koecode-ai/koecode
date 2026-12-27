// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.navigation

import ai.koecode.android.R
import ai.koecode.testtags.PaneTestTags
import ai.koecode.ui.EmptyState
import ai.koecode.ui.theme.KcScaffold
import ai.koecode.ui.theme.appBackground
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Chat
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp

/** The width of the session list on the left, with two panes (the iPad's sidebar). */
val ListPaneWidth = 360.dp

/** How wide a form screen's content goes on a wide window (Settings, pairing, the guide…), centred. */
val FormMaxWidth = 640.dp

/** The right pane while no session is chosen. */
@Composable
fun NoSessionPane() {
    KcScaffold { padding ->
        EmptyState(
            title = stringResource(R.string.pane_no_session),
            message = stringResource(R.string.pane_no_session_detail),
            image = {
                Icon(
                    Icons.AutoMirrored.Outlined.Chat,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(bottom = 4.dp),
                )
            },
            modifier = Modifier.padding(padding).testTag(PaneTestTags.EMPTY),
        )
    }
}

/**
 * A form screen ([content]) no wider than [FormMaxWidth] and centred, on the app's background: on a phone it
 * changes nothing; on a tablet it reads as a column, not a phone stretched.
 */
@Composable
fun FormWidth(content: @Composable () -> Unit) {
    Box(modifier = Modifier.fillMaxSize().appBackground(), contentAlignment = Alignment.TopCenter) {
        Box(modifier = Modifier.widthIn(max = FormMaxWidth).fillMaxHeight()) { content() }
    }
}
