// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature

import ai.koecode.android.R
import ai.koecode.android.feature.common.GuideTitle
import androidx.compose.foundation.layout.RowScope
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow

/** The top bar of a screen below the session list: its title and Back. */
@Composable
fun BackTopBar(title: String, onBack: () -> Unit, onHelp: (() -> Unit)? = null, actions: @Composable RowScope.() -> Unit = {}) {
    BackTopBar(onBack = onBack, actions = actions) {
        if (onHelp == null) Text(text = title, maxLines = 1, overflow = TextOverflow.Ellipsis)
        else GuideTitle(title, onHelp)
    }
}

/**
 * [BackTopBar] with a title drawn by the screen (the chat's: the session, its engine and what it does)
 * and its [actions].
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun BackTopBar(onBack: () -> Unit, actions: @Composable RowScope.() -> Unit = {}, title: @Composable () -> Unit) {
    TopAppBar(
        title = title,
        actions = actions,
        // On the app's background, as the iPhone's navigation bar.
        colors = TopAppBarDefaults.topAppBarColors(containerColor = Color.Transparent, scrolledContainerColor = Color.Transparent),
        navigationIcon = {
            IconButton(onClick = onBack) {
                Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = stringResource(R.string.back))
            }
        },
    )
}
