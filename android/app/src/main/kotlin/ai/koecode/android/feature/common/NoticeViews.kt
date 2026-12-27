// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.R
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.ui.StatusDot
import ai.koecode.ui.theme.SystemColor
import android.content.Intent
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.*
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.input.key.*
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.*
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import kotlinx.coroutines.launch

// Connection text sits on elevated cards as well as the window background.
internal val ColorScheme.connectionAccent: Color
    get() = lerp(primary, onSurface, 0.25f)

internal val ColorScheme.connectionHint: Color
    get() = lerp(onSurface, surface, 0.22f)

@Composable
internal fun connectionButtonColors() = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.connectionAccent)

@Composable
fun EngineNotice.label(): String {
    val titleText = stringResource(title)
    val reason = displayDetail?.let { stringResource(R.string.engine_notice_detail, titleText, stringResource(it)) } ?: titleText
    val status = if (primary == null || disconnected) reason else stringResource(R.string.engine_notice_failed, reason)
    return stringResource(R.string.engine_status_label, name, status)
}

@Composable
fun NoticeMark(notice: ConnectionNotice?, modifier: Modifier = Modifier) {
    when (notice) {
        ConnectionNotice.Connecting, ConnectionNotice.Reconnecting -> AttemptArc(modifier.size(16.dp))
        is ConnectionNotice.Failed -> StatusDot(SystemColor.Red.current, modifier)
        ConnectionNotice.Connected -> StatusDot(SystemColor.Green.current, modifier)
        ConnectionNotice.Disconnected, null -> StatusDot(SystemColor.Gray.current, modifier)
    }
}

@Composable
fun NoticeContent(
    notice: EngineNotice,
    onRetry: (String) -> Unit,
    onPair: (String) -> Unit,
    onDetails: ((String) -> Unit)? = null,
    actionTag: String? = null,
    showName: Boolean = true,
    modifier: Modifier = Modifier,
    onDismiss: () -> Unit = {},
) {
    val context = LocalContext.current
    Column(modifier, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
            notice.icon?.let { Icon(it, null, tint = if (notice.disconnected) SystemColor.Gray.current else SystemColor.Red.current) } ?: AttemptArc(Modifier.size(20.dp))
            Column {
                Text(stringResource(notice.title), color = MaterialTheme.colorScheme.onSurface, style = MaterialTheme.typography.titleSmall, modifier = Modifier.testTag(SessionsTestTags.ENGINE_STATE))
                if (showName) Text(notice.name, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.connectionHint)
            }
        }
        notice.displayDetail?.let { Text(stringResource(it), style = MaterialTheme.typography.bodyMedium) }
        Text(stringResource(notice.advice), color = MaterialTheme.colorScheme.onSurface, style = MaterialTheme.typography.bodyMedium)
        FlowRow(horizontalArrangement = Arrangement.Start, modifier = Modifier.fillMaxWidth()) {
            if (onDetails != null) {
                TextButton(colors = connectionButtonColors(), onClick = { onDetails(notice.engineId) }, modifier = Modifier.testTag(SessionsTestTags.ENGINE_DETAILS)) {
                    Text(stringResource(notice.secondary.label))
                }
            }
            notice.primary?.let { action ->
                TextButton(
                    colors = if (action == NoticeAction.PairAgain) ButtonDefaults.buttonColors() else connectionButtonColors(),
                    onClick = {
                        onDismiss()
                        when (action) {
                            NoticeAction.Connect, NoticeAction.Retry -> onRetry(notice.engineId)
                            NoticeAction.PairAgain -> onPair(notice.engineId)
                            NoticeAction.UpdateApp -> context.startActivity(updateIntent(context.packageName))
                            NoticeAction.Details -> onDetails?.invoke(notice.engineId)
                        }
                    },
                    modifier = if (actionTag == null) Modifier else Modifier.testTag(actionTag),
                ) { Text(stringResource(action.label)) }
            }
        }
    }
}

internal fun updateIntent(packageName: String) =
    Intent(Intent.ACTION_VIEW, "https://play.google.com/store/apps/details?id=${packageName.removeSuffix(".minified")}".toUri())

/** One explicit trigger. TooltipBox supplies outside/back dismissal and keyboard focus. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NoticeAnchor(
    notice: EngineNotice,
    retry: (String) -> Unit,
    pair: (String) -> Unit,
    details: (String) -> Unit,
    anchor: @Composable (Modifier) -> Unit,
) = androidx.compose.runtime.key(notice.engineId) {
    val state = rememberTooltipState(isPersistent = true)
    val scope = rememberCoroutineScope()
    val focus = remember { FocusRequester() }
    fun close() {
        state.dismiss()
        focus.requestFocus()
    }
    BackHandler(enabled = state.isVisible) { close() }
    TooltipBox(
        positionProvider = TooltipDefaults.rememberRichTooltipPositionProvider(),
        state = state,
        onDismissRequest = { state.dismiss() },
        focusable = true,
        enableUserInput = false,
        tooltip = {
            RichTooltip(modifier = Modifier.onPreviewKeyEvent {
                if (it.key == Key.Escape || it.key == Key.Back) {
                    if (it.type == KeyEventType.KeyUp) close()
                    true
                } else false
            }) {
                Box(Modifier.heightIn(max = 360.dp).verticalScroll(rememberScrollState())) {
                    NoticeContent(notice, retry, pair, { state.dismiss(); details(it) }, onDismiss = { close() })
                }
            }
        },
    ) {
        val label = notice.label()
        anchor(Modifier.focusRequester(focus)
            .clickable(role = Role.Button, onClickLabel = stringResource(R.string.engine_notice_hint)) {
                scope.launch { state.show() }
            }.clearAndSetSemantics { contentDescription = label })
    }
}
