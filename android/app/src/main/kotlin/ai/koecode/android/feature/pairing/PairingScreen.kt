// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.pairing

import ai.koecode.android.feature.onboarding.WelcomeBar
import ai.koecode.android.feature.onboarding.Heading
import ai.koecode.android.settings.OnboardingStep
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.Icon
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.Box
import ai.koecode.android.feature.account.CodeBoxes
import ai.koecode.android.feature.common.SettingsGroup
import ai.koecode.android.feature.common.SettingsRow
import androidx.compose.material.icons.Icons
import androidx.compose.ui.platform.LocalContext

import ai.koecode.android.R
import ai.koecode.android.connection.EngineDiscovery
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.connection.ErrorAction
import ai.koecode.testtags.PairingTestTags
import ai.koecode.ui.scaffoldContent
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/**
 * Pairing, in one screen:
 * - **QR code or link** (engines): the camera, a pasted link, or the link that opened the screen (that
 *   one after the user confirms who it pairs with);
 * - **PIN** (engines on the LAN): a host found on the LAN or typed, then
 *   the PIN.
 */
@Composable
fun PairingScreen(
    viewModel: PairingViewModel,
    discovery: EngineDiscovery,
    repairName: String? = null,
    settings: Boolean = false,
    limited: Boolean = false,
    onUnpair: (() -> Unit)? = null,
    onDone: () -> Unit,
    onAccount: () -> Unit,
    onBack: () -> Unit,
) {
    val step by viewModel.step.collectAsStateWithLifecycle()
    if (step == PairingStep.NeedsPro || (settings && limited && step == PairingStep.Choose)) {
        val dismiss = if (step == PairingStep.NeedsPro) viewModel::reset else onBack
        androidx.compose.material3.AlertDialog(
            modifier = Modifier.testTag(PairingTestTags.NEEDS_PRO),
            onDismissRequest = dismiss,
            title = { Text(stringResource(R.string.engine_card_window_one)) },
            text = { Text(stringResource(R.string.engine_mobile_limit)) },
            confirmButton = { TextButton(onClick = { viewModel.reset(); onAccount() }) { Text(stringResource(R.string.account_sign_in)) } },
            dismissButton = {
                if (onUnpair != null) TextButton(onClick = { viewModel.reset(); onUnpair() }) {
                    Text(stringResource(R.string.unpair), color = MaterialTheme.colorScheme.error)
                }
            },
        )
        return
    }

    // The LAN is searched only while the screen is visible.
    LifecycleStartEffect(discovery) {
        discovery.start()
        onStopOrDispose { discovery.stop() }
    }

    var manual by rememberSaveable { mutableStateOf(false) }
    val context = LocalContext.current
    val paste = {
        val clipboard = context.getSystemService(android.content.ClipboardManager::class.java)
        viewModel.previewLink(clipboard.primaryClip?.getItemAt(0)?.text?.toString().orEmpty().trim())
    }
    val choosing = step == PairingStep.Choose && !manual
    val back: () -> Unit = {
        when {
            step is PairingStep.Paired -> onDone()
            !choosing -> { manual = false; viewModel.reset() }
            else -> onBack()
        }
    }
    androidx.activity.compose.BackHandler(onBack = back)
    PairingPage(step, manual, back, settings, repairName) {
        when (val current = step) {
            PairingStep.Choose -> when {
                manual -> ManualHost { host, port -> manual = false; viewModel.connectForPin(host, port) }
                else -> {
                    val hosts by discovery.hosts.collectAsStateWithLifecycle()
                    ChooseWay(hosts, viewModel::startScanning, paste, { manual = true }, viewModel::connectForPin)
                }
            }
            PairingStep.Scanning -> QrScanner(viewModel::pairWithLink, paste)
            is PairingStep.ConfirmLink -> ConfirmLink(current, onConfirm = viewModel::confirmLink, onCancel = viewModel::reset)
            is PairingStep.Linking -> Working(
                message = current.name?.let { stringResource(R.string.add_engine_linking, it) }
                    ?: stringResource(R.string.add_engine_linking_unnamed),
                onCancel = viewModel::reset,
            )
            is PairingStep.Connecting -> Working(
                message = stringResource(R.string.add_engine_connecting, stringResource(R.string.host_address, current.host, current.port)),
                onCancel = viewModel::reset,
            )
            is PairingStep.EnterPin -> EnterPin(current, onClaim = viewModel::claim)
            is PairingStep.Paired -> Paired(current, onDone)
            is PairingStep.Failed -> Failed(current, onAction = viewModel::act, onCancel = viewModel::reset)
            PairingStep.NeedsPro -> Unit // Dialog above.
        }
    }
}

@Composable
private fun Working(message: String, onCancel: () -> Unit) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        CircularProgressIndicator(modifier = Modifier.size(24.dp))
        Text(text = message, style = MaterialTheme.typography.bodyLarge)
    }
    CancelButton(onCancel)
}

@Composable
internal fun ConfirmLink(step: PairingStep.ConfirmLink, onConfirm: () -> Unit, onCancel: () -> Unit) {
    Heading(R.string.welcome_link_confirm, R.string.welcome_link_confirm_hint)
    SettingsGroup(horizontalPadding = 0.dp) {
        SettingsRow({ Text(step.name ?: stringResource(R.string.engines_this_computer)) }, leadingContent = { Laptop() })
        if (step.host.isNotBlank()) SettingsRow({ Text(stringResource(R.string.engine_card_window_network)) },
            leadingContent = { Icon(Icons.Filled.Home, null, tint = MaterialTheme.colorScheme.primary) })
        if (step.remote) SettingsRow({ Text(stringResource(R.string.remote_access)) },
            leadingContent = { Icon(Icons.Filled.Public, null, tint = MaterialTheme.colorScheme.primary) })
    }
    Button(onConfirm, Modifier.testTag(PairingTestTags.CONFIRM_LINK)) { Text(stringResource(R.string.engine_card_window_confirm)) }
    TextButton(onCancel) { Text(stringResource(R.string.cancel)) }
}

@Composable
internal fun EnterPin(step: PairingStep.EnterPin, onClaim: (String) -> Unit) {
    var pin by remember { mutableStateOf("") }
    val title = step.hostName?.takeIf { it.isNotBlank() } ?: step.host
    Heading(R.string.welcome_pin, R.string.welcome_pin_hint)
    SettingsGroup(horizontalPadding = 0.dp) { SettingsRow({ Text(title) }, leadingContent = { Laptop() }) }

    PinDigits(step, pin, { pin = it }, onClaim)
}

@Composable
internal fun Paired(step: PairingStep.Paired, onDone: () -> Unit) {
    Column(Modifier.testTag(PairingTestTags.PAIRED), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(14.dp)) {
        PairResult(Icons.Filled.Check, stringResource(R.string.welcome_linked, step.name), R.string.welcome_follow, R.string.next, onDone)
    }
}

@Composable
internal fun Failed(step: PairingStep.Failed, onAction: (ErrorAction) -> Unit, onCancel: () -> Unit) {
    Column(Modifier.testTag(PairingTestTags.FAILED), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(14.dp)) {
        when {
            step.error.message == R.string.pairing_error_invalid_link -> PairResult(Icons.Filled.LinkOff,
                stringResource(R.string.welcome_error_link), R.string.welcome_error_link_hint, R.string.welcome_connect_scan,
                { onAction(ErrorAction.ScanAgain) }, back = onCancel)
            step.error.action == ErrorAction.ScanAgain || step.error.message == R.string.pairing_error_closed -> PairResult(Icons.Filled.Timer,
                stringResource(R.string.welcome_error_expired), R.string.welcome_error_expired_hint, R.string.welcome_connect_scan,
                { onAction(ErrorAction.ScanAgain) }, back = onCancel)
            else -> PairResult(Icons.Filled.WifiOff, stringResource(R.string.welcome_error_connect),
                if (step.error.message == R.string.error_unreachable) R.string.welcome_error_connect_hint else step.error.message,
                if (step.error.action == ErrorAction.UseQr) R.string.welcome_connect_scan else R.string.retry,
                { onAction(if (step.error.action == ErrorAction.UseQr) ErrorAction.UseQr else ErrorAction.Retry) }, back = onCancel)
        }
    }
}

/** Abandons the step under way: back to the ways to pair. */
@Composable
private fun CancelButton(onCancel: () -> Unit) {
    OutlinedButton(onClick = onCancel) { Text(text = stringResource(R.string.cancel)) }
}

@Composable
private fun PinDigits(step: PairingStep.EnterPin, pin: String, edit: (String) -> Unit, claim: (String) -> Unit) {
    val error = step.wrongPin && pin.isEmpty()
    CodeBoxes(pin, 6, stringResource(R.string.engines_add_pin), !step.claiming,
        Modifier.testTag(PairingTestTags.PIN_FIELD), grouped = true, error = error) { input ->
        val digits = input.filter { it in '0'..'9' }.take(6)
        if (digits.length == 6) {
            edit("")
            claim(digits)
        } else edit(digits)
    }
    if (step.claiming) Text(stringResource(R.string.add_engine_checking))
    else if (error) Text(stringResource(R.string.welcome_pin_error), color = MaterialTheme.colorScheme.error)
    else Text(stringResource(R.string.welcome_pin_auto))
}

@Composable
internal fun PairingPage(
    step: PairingStep, manual: Boolean, back: () -> Unit, settings: Boolean = false, repairName: String? = null,
    content: @Composable androidx.compose.foundation.layout.ColumnScope.() -> Unit,
) {
    val choosing = step == PairingStep.Choose && !manual
    KcScaffold(topBar = {
        if (settings || (!choosing && step !is PairingStep.Paired && step !is PairingStep.ConfirmLink)) {
            val title = when {
                step == PairingStep.Scanning -> stringResource(R.string.welcome_connect_scan)
                repairName != null -> stringResource(R.string.dot_joined, stringResource(R.string.host_repair_action), repairName)
                settings -> stringResource(R.string.add_mac)
                else -> ""
            }
            BackTopBar(title, onBack = back)
        }
    }, bottomBar = {
        if (choosing && !settings) WelcomeBar(OnboardingStep.Pairing, back) {
            Button({}, enabled = false) { Text(stringResource(R.string.next)) }
        }
    }) { padding ->
        val top = manual || step is PairingStep.EnterPin
        Box(Modifier.scaffoldContent(padding).fillMaxSize(), contentAlignment = if (top) Alignment.TopCenter else Alignment.Center) {
            Column(Modifier.widthIn(max = 560.dp).fillMaxWidth().verticalScroll(rememberScrollState()).padding(20.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(12.dp)) {
                content()
            }
        }
    }
}
