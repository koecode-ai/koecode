// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import ai.koecode.android.feature.common.NoticeAction
import ai.koecode.android.feature.common.updateIntent
import ai.koecode.connection.ConnectionReason
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.animation.Crossfade
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.LineBreak
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp

/** An engine as the connection screen needs it. */
data class ConnectingEngine(
    val engineId: String,
    val name: String,
    /** A failure stays through the automatic retries. */
    val notice: ConnectionNotice?,
    /** Its last attempt is over, and failed: false again during each retry. */
    val attemptFailed: Boolean = false,
)

/** What the connection screen shows, while there is no list to show instead. */
data class Connecting(val engines: List<ConnectingEngine>, val online: Boolean = true) {
    /**
     * What it says, as the iPhone's. The app calls every engine at once and opens with the first that answers, so it
     * has failed only when all of them have, and an engine is named only when there is no other.
     */
    val state: ConnectingState
        get() {
            val name = engines.singleOrNull()?.name
            val notices = engines.map { it.notice }.distinct()
            val reasons = notices.map { (it as? ConnectionNotice.Failed)?.reason }.distinct()
            return when {
                !online -> ConnectingState.NoNetwork
                notices.any { it !is ConnectionNotice.Failed && it != ConnectionNotice.Disconnected } -> ConnectingState.Trying(name)
                notices.singleOrNull() == ConnectionNotice.Disconnected -> ConnectingState.TurnedOff(name)
                // Pairing again or updating an engine is done engine by engine, in Settings.
                else -> ConnectingState.Failed(name, reasons.singleOrNull()?.takeIf {
                    name != null || it == ConnectionReason.Unreachable || it == ConnectionReason.UpdateApp
                })
            }
        }
}

sealed interface ConnectingState {
    val engine: String?

    data class Trying(override val engine: String?) : ConnectingState

    /** The connections come back by themselves with the network. */
    data object NoNetwork : ConnectingState {
        override val engine = null
    }

    /** Disconnected by hand, in the engine's page. */
    data class TurnedOff(override val engine: String?) : ConnectingState

    /** [reason] is null when several engines need different things. */
    data class Failed(override val engine: String?, val reason: ConnectionReason?) : ConnectingState

    val action: NoticeAction?
        get() = when (this) {
            is Trying, NoNetwork -> null
            is TurnedOff -> NoticeAction.Connect
            is Failed -> when (reason) {
                ConnectionReason.PairAgain -> NoticeAction.PairAgain
                ConnectionReason.UpdateApp -> NoticeAction.UpdateApp
                ConnectionReason.Unreachable, ConnectionReason.UpdateEngine, null -> NoticeAction.Retry
            }
        }
}

/** The list once an engine has answered, and [ConnectingScreen] until then: only the content changes, over the same background. */
@Composable
fun ConnectingOr(
    connecting: Connecting?,
    onRetry: (String) -> Unit,
    onRepair: (String) -> Unit,
    onSettings: () -> Unit,
    list: @Composable () -> Unit,
) {
    // What it said stays on screen while it fades out.
    var last by remember { mutableStateOf(connecting) }
    LaunchedEffect(connecting) { if (connecting != null) last = connecting }
    Crossfade(targetState = connecting != null, label = "connecting") { waits ->
        val shown = connecting ?: last
        if (waits && shown != null) ConnectingScreen(shown, onRetry, onRepair, onSettings) else list()
    }
}

/** Launch without a session or project to show yet, as the iPhone's (DisconnectedView.swift): connecting, or why it cannot. */
@Composable
fun ConnectingScreen(
    connecting: Connecting,
    onRetry: (String) -> Unit,
    onRepair: (String) -> Unit,
    onSettings: () -> Unit,
) {
    val context = LocalContext.current
    val engines = connecting.engines
    val failed = engines.filter { it.attemptFailed }.mapTo(mutableSetOf()) { it.engineId }.toSet()
    // The engines the user asked to retry whose new attempt has not failed yet.
    var retrying by remember { mutableStateOf(emptySet<String>()) }
    var failedBefore by remember { mutableStateOf(failed) }
    LaunchedEffect(failed) {
        retrying = retrying - (failed - failedBefore)
        failedBefore = failed
    }
    val state = connecting.state.let { if (it is ConnectingState.Failed && (retrying - failed).isNotEmpty()) ConnectingState.Trying(it.engine) else it }

    KcScaffold(modifier = Modifier.testTag(SessionsTestTags.CONNECTING)) { padding ->
        Column(
            modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState())
                // The same above and below: the bars' insets arrive after the first frame, and must not move the content.
                .padding(vertical = maxOf(padding.calculateTopPadding(), padding.calculateBottomPadding()))
                .padding(24.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            // The launcher's icon: a mask shows 72 of its 108 dp.
            Box(Modifier.size(48.dp).clip(RoundedCornerShape(11.dp)), contentAlignment = Alignment.Center) {
                Image(painterResource(R.drawable.ic_launcher_background), null, Modifier.requiredSize(72.dp))
                Image(painterResource(R.drawable.ic_launcher_foreground), null, Modifier.requiredSize(72.dp))
            }
            Spacer(Modifier.height(16.dp))
            Text(
                text = state.title(),
                style = MaterialTheme.typography.titleMedium.copy(lineBreak = LineBreak.Heading),
                textAlign = TextAlign.Center,
                modifier = Modifier.widthIn(max = 320.dp).semantics { heading() },
            )
            state.detail()?.let {
                Spacer(Modifier.height(6.dp))
                Text(
                    text = it,
                    style = MaterialTheme.typography.bodyMedium.copy(lineBreak = LineBreak.Heading),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.widthIn(max = 320.dp),
                )
            }
            Spacer(Modifier.height(20.dp))
            if (state is ConnectingState.Trying) {
                CircularProgressIndicator(Modifier.size(24.dp).clearAndSetSemantics {}, strokeWidth = 2.5.dp)
            } else {
                state.action?.let { action ->
                    Button(onClick = {
                        when (action) {
                            NoticeAction.PairAgain -> engines.firstOrNull()?.let { onRepair(it.engineId) }
                            NoticeAction.UpdateApp -> context.startActivity(updateIntent(context.packageName))
                            else -> {
                                retrying = engines.mapTo(mutableSetOf()) { it.engineId }
                                engines.forEach { onRetry(it.engineId) }
                            }
                        }
                    }) { Text(stringResource(action.label)) }
                    Spacer(Modifier.height(4.dp))
                }
                TextButton(onClick = onSettings) { Text(stringResource(R.string.settings)) }
            }
        }
    }
}

@Composable
private fun ConnectingState.title(): String = when (this) {
    is ConnectingState.Trying -> engine ?: stringResource(R.string.connecting)
    ConnectingState.NoNetwork -> stringResource(R.string.connection_no_network)
    is ConnectingState.TurnedOff -> engine ?: stringResource(R.string.disconnected)
    is ConnectingState.Failed -> engine?.let { stringResource(R.string.connection_failed_engine, it) } ?: stringResource(R.string.connection_failed_engines)
}

@Composable
private fun ConnectingState.detail(): String? = when (this) {
    is ConnectingState.Trying -> R.string.connecting.takeIf { engine != null }
    ConnectingState.NoNetwork -> R.string.connection_no_network_advice
    is ConnectingState.TurnedOff -> R.string.disconnected.takeIf { engine != null }
    is ConnectingState.Failed -> when (reason) {
        ConnectionReason.Unreachable -> if (engine != null) R.string.connection_check_engine else R.string.connection_check_engines
        ConnectionReason.PairAgain -> R.string.connection_pair_again
        ConnectionReason.UpdateEngine -> R.string.engine_remedy_update_engine
        ConnectionReason.UpdateApp -> R.string.connection_update_app
        null -> R.string.connection_see_settings
    }
}?.let { stringResource(it) }
