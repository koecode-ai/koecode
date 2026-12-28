// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.account

import ai.koecode.android.feature.common.privacyPolicyAction
import ai.koecode.android.feature.common.settingsFrame
import ai.koecode.android.feature.common.settingsScroll

import ai.koecode.account.Account
import ai.koecode.account.AccountFailure
import ai.koecode.account.AccountView
import ai.koecode.account.ProState
import ai.koecode.account.SignInStep
import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.SettingsGroup
import ai.koecode.android.feature.common.SettingsRow
import ai.koecode.testtags.AccountTestTags
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.AccountCircle
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import ai.koecode.connection.engine.EngineRegistry
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.ui.theme.SystemColor
import androidx.compose.material.icons.filled.Person
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.border
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.contentType
import androidx.compose.ui.semantics.semantics
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.temporal.ChronoUnit
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.graphics.luminance
import ai.koecode.android.feature.common.settingsWarningColor
import java.text.DateFormat
import java.util.Date

@Composable
fun AccountScreen(viewModel: AccountViewModel, paired: List<PairedEngine>, onHelp: () -> Unit, onBack: () -> Unit) {
    val view by viewModel.view.collectAsStateWithLifecycle()
    val hidden = EngineRegistry.hiddenOf(paired, EngineRegistry.shownOf(paired, false)).map { it.name }
    AccountPage(view, viewModel, hidden, onHelp, onBack)
}

@Composable
internal fun AccountPage(view: AccountView, actions: AccountViewModel, hidden: List<String>, onHelp: () -> Unit, onBack: () -> Unit) {
    KcScaffold(topBar = { BackTopBar(title = stringResource(R.string.pro_mobile_title), onBack = onBack, onHelp = onHelp) }) { padding ->
        Column(Modifier.settingsFrame(padding).settingsScroll().testTag(AccountTestTags.SCREEN)) {
            if (view.state == ProState.SignedOut) {
                SignIn(view, actions)
            } else {
                Plan(view, actions::retry)
                if (view.state == ProState.Pro || view.state == ProState.NoPro) Sessions(view, actions, hidden)
            }
            if (view.replacementOptions.isEmpty()) Failure(view.failure)
        }
    }
}

@Composable
private fun SignIn(view: AccountView, actions: AccountViewModel) {
    var address by rememberSaveable { mutableStateOf((view.step as? SignInStep.Code)?.email.orEmpty()) }
    SettingsGroup(stringResource(R.string.account_sign_in), Icons.Filled.Person) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            when (val step = view.step) {
                SignInStep.Address -> {
                    val ready = Account.looksLikeAnAddress(Account.trimmedAddress(address)) && !view.busy
                    OutlinedTextField(
                        value = address, onValueChange = { address = it }, singleLine = true,
                        label = { Text(stringResource(R.string.pro_desktop_address)) },
                        supportingText = { Text(stringResource(R.string.pro_mobile_send)) },
                        enabled = !view.busy,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email, imeAction = ImeAction.Go),
                        keyboardActions = KeyboardActions(onGo = { if (ready) actions.sendCode(address) }),
                        modifier = Modifier.fillMaxWidth().testTag(AccountTestTags.ADDRESS),
                    )
                    TextButton(onClick = privacyPolicyAction()) {
                        Text(stringResource(R.string.settings_privacy_policy), style = MaterialTheme.typography.bodySmall)
                    }
                    Button(onClick = { actions.sendCode(address) }, enabled = ready, modifier = Modifier.testTag(AccountTestTags.SEND_CODE)) {
                        Text(stringResource(R.string.account_send_code))
                    }
                }
                is SignInStep.Code -> {
                    var code by remember(step, view.failure) { mutableStateOf("") }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(stringResource(R.string.pro_desktop_address), style = MaterialTheme.typography.labelMedium)
                            Text(step.email)
                        }
                        TextButton(onClick = actions::useAnotherAddress, enabled = !view.busy) { Text(stringResource(R.string.pro_desktop_change)) }
                    }
                    val label = stringResource(R.string.account_code_placeholder)
                    Text(label)
                    val codeField = Modifier.testTag(AccountTestTags.CODE).semantics {
                        // AndroidX HintConstants.AUTOFILL_HINT_EMAIL_OTP has no Compose shortcut.
                        contentType = ContentType("emailOTPCode")
                    }
                    CodeBoxes(code, Account.CODE_DIGITS, label, !view.busy, codeField) { input ->
                        val next = Account.normalizedCode(input)
                        if (next.length > Account.CODE_DIGITS) return@CodeBoxes
                        if (next != code && Account.isCode(next)) actions.signIn(next)
                        code = next
                    }
                    Text(stringResource(R.string.pro_desktop_sent), style = MaterialTheme.typography.bodySmall)
                    Row {
                        TextButton(onClick = { code = ""; actions.sendCodeAgain() }, enabled = !view.busy) { Text(stringResource(R.string.account_send_code_again)) }
                        TextButton(onClick = actions::useAnotherAddress, enabled = !view.busy) { Text(stringResource(R.string.cancel)) }
                    }
                    if (view.replacementOptions.isNotEmpty()) {
                        Replacement(view.replacementOptions, actions::useAnotherAddress, actions::replace)
                    }
                }
            }
        }
    }
    Text(stringResource(R.string.pro_mobile_info), Modifier.padding(horizontal = 28.dp), style = MaterialTheme.typography.bodySmall)
}

private val AccountView.ending get() = endsAt != null || subscription == "canceling"
private val AccountView.trial get() = !ending && subscription == "trialing"

@Composable
fun stateText(view: AccountView): String = stringResource(
    when (view.state) {
        ProState.Pro -> when {
            view.ending -> R.string.pro_desktop_cancel
            view.trial -> R.string.pro_desktop_trial
            else -> R.string.account_state_pro
        }
        ProState.SignedOut, ProState.NoPro -> R.string.pro_mobile_free
        ProState.Unreachable, ProState.ClockWrong -> R.string.pro_desktop_unknown
    },
)

@Composable
private fun Plan(view: AccountView, retry: () -> Unit) {
    val unchecked = view.state == ProState.Unreachable || view.state == ProState.ClockWrong
    val pro = view.state == ProState.Pro
    val detail = when {
        view.state == ProState.ClockWrong -> stringResource(R.string.account_state_clock_wrong)
        view.state == ProState.Unreachable -> stringResource(R.string.pro_mobile_offline)
        view.state == ProState.NoPro && view.endedAt != null -> stringResource(R.string.pro_desktop_ended, date(requireNotNull(view.endedAt)))
        view.state == ProState.NoPro && view.subscription == "never" -> stringResource(R.string.pro_mobile_never)
        pro && view.ending && view.endsAt != null -> stringResource(R.string.account_state_pro_ends, date(requireNotNull(view.endsAt)))
        pro && view.trial -> {
            val end = view.trialEndsAt?.let { Instant.ofEpochSecond(it).atZone(ZoneId.systemDefault()).toLocalDate() }
            val days = end?.let { ChronoUnit.DAYS.between(LocalDate.now(), it) }
            when {
                days == null || days < 0 -> null
                days == 0L -> stringResource(R.string.pro_desktop_today)
                days == 1L -> stringResource(R.string.pro_desktop_day)
                else -> stringResource(R.string.pro_desktop_days, days.toString())
            }
        }
        else -> null
    }
    val color = when {
        view.state == ProState.NoPro && view.subscription == "never" -> MaterialTheme.colorScheme.onSurfaceVariant
        unchecked || !pro -> MaterialTheme.colorScheme.error
        view.ending -> settingsWarningColor()
        view.trial -> MaterialTheme.colorScheme.primary
        else -> if (MaterialTheme.colorScheme.surfaceContainer.luminance() > 0.5f) Color(0xFF14733B) else SystemColor.Green.current
    }
    SettingsGroup(stringResource(R.string.pro_desktop_plan), Icons.Filled.AccountCircle) {
        SettingsRow(
            modifier = Modifier.testTag(AccountTestTags.STATE),
            headlineContent = { Text(stringResource(if (pro || unchecked) R.string.account_pro_title else R.string.pro_desktop_free)) },
            supportingContent = detail?.let { { Text(it, color = color) } },
            trailingContent = if (pro || unchecked) {
                { Text(stringResource(R.string.account_state_marked, stateText(view)), color = color) }
            } else null,
        )
        SettingsRow(headlineContent = { Text(stringResource(R.string.pro_desktop_email)) }, trailingContent = { Text(view.email.orEmpty()) })
        if (unchecked) TextButton(onClick = retry, modifier = Modifier.padding(horizontal = 12.dp)) { Text(stringResource(R.string.retry)) }
    }
}

@Composable
private fun date(seconds: Long): String = DateFormat.getDateInstance(DateFormat.LONG, LocalResources.current.configuration.locales[0]).format(Date(seconds * 1000))

@Composable
private fun Failure(failure: AccountFailure?) {
    val text = when (failure ?: return) {
        AccountFailure.WrongCode -> R.string.account_error_wrong_code
        AccountFailure.Unreachable -> R.string.account_failure_unreachable
        AccountFailure.ClockWrong -> R.string.account_state_clock_wrong
        AccountFailure.RateLimited -> R.string.account_failure_rate_limited
        AccountFailure.InstallationLimit -> R.string.account_failure_limit
        AccountFailure.Other -> R.string.account_error_other
    }
    Text(stringResource(text), Modifier.padding(horizontal = 28.dp).testTag(AccountTestTags.FAILURE), color = MaterialTheme.colorScheme.error)
}

@Composable
internal fun CodeBoxes(
    code: String, length: Int, label: String, enabled: Boolean,
    modifier: Modifier = Modifier, grouped: Boolean = false, error: Boolean = false, onChange: (String) -> Unit,
) {
    BasicTextField(
        value = code, onValueChange = onChange,
        modifier = modifier.fillMaxWidth().semantics { contentDescription = label },
        enabled = enabled, singleLine = true,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword),
        textStyle = MaterialTheme.typography.bodyMedium.copy(color = Color.Transparent),
        cursorBrush = SolidColor(Color.Transparent),
        decorationBox = { field ->
            Box {
                field()
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    repeat(length) { i ->
                        if (grouped && i == 3) Spacer(Modifier.width(10.dp))
                        val active = i == code.length
                        val color = when {
                            error -> MaterialTheme.colorScheme.error
                            active -> MaterialTheme.colorScheme.primary
                            else -> MaterialTheme.colorScheme.outlineVariant
                        }
                        val cell = if (grouped) Modifier.height(56.dp).background(
                            MaterialTheme.colorScheme.surfaceContainerHigh, RoundedCornerShape(topStart = 4.dp, topEnd = 4.dp),
                        ) else Modifier.height(44.dp).border(1.dp, color, RoundedCornerShape(8.dp))
                        Box(Modifier.weight(1f).then(cell), contentAlignment = Alignment.Center) {
                            if (grouped) Spacer(Modifier.align(Alignment.BottomCenter).fillMaxWidth()
                                .height(if (error || active) 2.dp else 1.dp).background(color))
                            Text(code.getOrNull(i)?.toString().orEmpty(), style = MaterialTheme.typography.titleLarge)
                        }
                    }
                }
            }
        },
    )
}
