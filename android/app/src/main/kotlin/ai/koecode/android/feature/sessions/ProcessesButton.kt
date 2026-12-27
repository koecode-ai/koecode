// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import ai.koecode.android.feature.processes.ProcessIconTint
import ai.koecode.android.feature.processes.ProcessSummary
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.ui.theme.KcColors
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Slideshow
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp

private val ICON_SIZE = 24.dp

/**
 * The processes icon of an open project's top bar (the iPhone's ▶): red when one failed, else green with the number
 * running on a Material badge, else as always. The badge stays with the red. TalkBack reads «Procesos», how many run
 * and whether one failed.
 */
@Composable
fun ProcessesButton(summary: ProcessSummary, onClick: () -> Unit) {
    val description = processesDescription(summary)
    Box(contentAlignment = Alignment.Center) {
        IconButton(
            onClick = onClick,
            modifier = Modifier
                .testTag(SessionsTestTags.PROJECT_PROCESSES)
                .clearAndSetSemantics {
                    contentDescription = description
                    role = Role.Button
                },
        ) {
            Icon(Icons.Filled.Slideshow, contentDescription = null, tint = processesTint(summary.tint), modifier = Modifier.size(ICON_SIZE))
        }
        // Over the button and not in it: its circle clips what it holds, and two digits reach past it.
        BadgedBox(
            modifier = Modifier.clearAndSetSemantics {},
            badge = {
                summary.badge?.let { count ->
                    Badge(modifier = Modifier.testTag(SessionsTestTags.PROJECT_PROCESSES_BADGE)) { Text(count.toString()) }
                }
            },
        ) {
            Spacer(Modifier.size(ICON_SIZE))
        }
    }
}

/** The icon's tint: the processes screen's red and green, or the top bar's usual colour. */
@Composable
private fun processesTint(tint: ProcessIconTint): Color = when (tint) {
    ProcessIconTint.Failed -> KcColors.StatusError
    ProcessIconTint.Running -> KcColors.StatusOnline
    ProcessIconTint.Plain -> LocalContentColor.current
}

/** «Procesos», then «2 procesos en marcha» and «Alguno falló» when they apply. */
@Composable
private fun processesDescription(summary: ProcessSummary): String = listOfNotNull(
    stringResource(R.string.project_tab_processes),
    summary.badge?.let { pluralStringResource(R.plurals.processes_running, it, it) },
    if (summary.failed) stringResource(R.string.processes_some_failed) else null,
).joinToString(", ")
