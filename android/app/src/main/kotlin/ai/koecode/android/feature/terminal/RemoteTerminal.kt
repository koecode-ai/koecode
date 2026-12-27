// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.terminal

import ai.koecode.android.R
import ai.koecode.android.common.problemText
import ai.koecode.android.feature.common.rememberLinks
import ai.koecode.koewire.ClientKind
import ai.koecode.state.terminals.TerminalDevice
import ai.koecode.testtags.RemoteTerminalTestTags
import ai.koecode.ui.LoadingState
import android.content.res.Resources
import android.widget.Toast
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Computer
import androidx.compose.material.icons.filled.Laptop
import androidx.compose.material.icons.filled.Smartphone
import androidx.compose.material.icons.filled.TabletAndroid
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.flow.Flow

/**
 * A remote terminal on screen, the one component of the process's and the agent's,
 * showing [terminal]: [TerminalPane] filling it, with the key row while it can take input; while it is open on
 * another device and its owner shows nothing else, in its place where ([TerminalOpenElsewhere]) and «Abrir aquí»
 * (the user's take); a spinner (with [loadingText],
 * if any) until the engine's buffer is painted, or what went wrong when it would not open. Its links open where
 * [TerminalFollower.link] says; [onLeave] when its owner says the screen goes back ([RemoteTerminalState.leave]).
 * [overlay] floats over the terminal's text, above its key row.
 */
@Composable
fun RemoteTerminal(
    terminal: TerminalFollower<EmulatorScreen>,
    onLeave: () -> Unit,
    modifier: Modifier = Modifier,
    loadingText: String? = null,
    online: Boolean = true,
    overlay: @Composable BoxScope.() -> Unit = {},
) {
    val state by terminal.state.collectAsStateWithLifecycle()
    val links = rememberLinks()
    LaunchedEffect(state.leave) { if (state.leave) onLeave() }
    val pastingImages by terminal.pastingImages.collectAsStateWithLifecycle()
    Box(modifier) {
        val elsewhere = state.openElsewhere
        TerminalPane(
            screen = terminal.screen,
            input = online && !state.ended && !state.failed && elsewhere == null,
            onLink = { url -> links(terminal.link(url)) },
            modifier = Modifier.fillMaxSize(),
            overlay = {
                overlay()
                if (pastingImages) PastingImages(Modifier.align(Alignment.TopCenter).padding(12.dp))
            },
        )
        when {
            !online -> Unit
            elsewhere != null && !state.failed -> TerminalOpenElsewhere(elsewhere.device, onOpenHere = terminal::take, modifier = Modifier.fillMaxSize())
            state.failed -> Text(
                text = stringResource(R.string.terminal_failed),
                color = TerminalForeground,
                textAlign = TextAlign.Center,
                modifier = Modifier.align(Alignment.Center).padding(24.dp),
            )
            !state.ready -> LoadingState(loadingText, Modifier.testTag(RemoteTerminalTestTags.LOADING), color = TerminalForeground)
        }
    }
}

/** Says why images were not pasted, wherever the user is now: the terminal may have left the screen. */
@Composable
fun ImagePasteProblems(problems: Flow<ImagePasteProblem>) {
    val context = LocalContext.current
    LaunchedEffect(problems, context) {
        problems.collect { Toast.makeText(context, it.shown(context.resources), Toast.LENGTH_LONG).show() }
    }
}

private fun ImagePasteProblem.shown(resources: Resources): String = when (this) {
    is ImagePasteProblem.Text -> resources.getString(id)
    is ImagePasteProblem.Action -> resources.problemText(problem)
}

/** Over the terminal while the images pasted in it are on their way. */
@Composable
internal fun PastingImages(modifier: Modifier = Modifier) {
    Surface(modifier.testTag(RemoteTerminalTestTags.PASTING), shape = CircleShape, color = MaterialTheme.colorScheme.surfaceContainerHigh) {
        Row(Modifier.padding(horizontal = 16.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
            Spacer(Modifier.width(8.dp))
            Text(stringResource(R.string.terminal_images_pasting), style = MaterialTheme.typography.bodyMedium)
        }
    }
}

/**
 * In place of a terminal with no chat to fall back to (a process's) open on another device: that device, «Abierta en
 * ‹dispositivo›» (or «en otro dispositivo» when the engine does not say which), why, and «Abrir aquí» ([onOpenHere]),
 * the gesture that takes it. The same notice as the iPhone's, the Mac's and the desktop's, on the terminal's own
 * colours.
 */
@Composable
fun TerminalOpenElsewhere(device: TerminalDevice?, onOpenHere: () -> Unit, modifier: Modifier = Modifier) {
    Box(modifier.background(TerminalBackground).testTag(RemoteTerminalTestTags.OPEN_ELSEWHERE), contentAlignment = Alignment.Center) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
            modifier = Modifier.padding(24.dp),
        ) {
            Icon(deviceIcon(device), contentDescription = null, tint = TerminalForeground.copy(alpha = 0.8f), modifier = Modifier.size(40.dp))
            Spacer(Modifier.height(12.dp))
            Text(
                text = device?.let { stringResource(R.string.terminal_open_on, it.name) } ?: stringResource(R.string.terminal_open_on_another_device),
                color = TerminalForeground,
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold,
                textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(4.dp))
            Text(
                text = stringResource(R.string.terminal_one_device_at_a_time),
                color = TerminalForeground.copy(alpha = 0.7f),
                style = MaterialTheme.typography.bodyMedium,
                textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(16.dp))
            OutlinedButton(
                onClick = onOpenHere,
                colors = ButtonDefaults.outlinedButtonColors(contentColor = TerminalForeground),
                border = BorderStroke(1.dp, TerminalForeground.copy(alpha = 0.4f)),
                modifier = Modifier.testTag(RemoteTerminalTestTags.OPEN_HERE),
            ) {
                Text(stringResource(R.string.terminal_open_here))
            }
        }
    }
}

/** The device's icon, as every client draws it: a laptop for the Mac, a tablet, a phone, else a computer. */
private fun deviceIcon(device: TerminalDevice?): ImageVector =
    when (device?.kind) {
        ClientKind.MacApp -> Icons.Filled.Laptop
        ClientKind.Ipad -> Icons.Filled.TabletAndroid
        ClientKind.Ios -> Icons.Filled.Smartphone
        ClientKind.Android -> if (device.isTablet) Icons.Filled.TabletAndroid else Icons.Filled.Smartphone
        else -> Icons.Filled.Computer
    }
