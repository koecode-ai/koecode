// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.pairing

import ai.koecode.android.R
import ai.koecode.android.connection.DiscoveredHost
import ai.koecode.android.feature.common.SettingsGroup
import ai.koecode.android.feature.common.SettingsRow
import ai.koecode.android.feature.onboarding.Heading
import ai.koecode.android.feature.onboarding.WelcomeIcon
import ai.koecode.connection.engine.DirectRoutes
import ai.koecode.testtags.PairingTestTags
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp

@Composable
internal fun ChooseWay(hosts: List<DiscoveredHost>, scan: () -> Unit, paste: () -> Unit, manual: () -> Unit, connect: (String, Int) -> Unit) {
    Heading(R.string.welcome_connect, R.string.welcome_connect_hint)
    Button(scan, Modifier.fillMaxWidth().heightIn(min = 52.dp).testTag(PairingTestTags.SCAN)) {
        Icon(Icons.Filled.QrCodeScanner, null)
        Spacer(Modifier.width(10.dp))
        Text(stringResource(R.string.welcome_connect_scan))
    }
    SettingsGroup(stringResource(R.string.welcome_connect_alternatives), horizontalPadding = 0.dp) {
        SettingsRow({ Text(stringResource(R.string.welcome_connect_paste)) }, trailingContent = {
            TextButton(paste) { Text(stringResource(R.string.edit_paste)) }
        })
        SettingsRow({ Text(stringResource(R.string.engine_card_window_address)) }, Modifier.clickable(onClick = manual),
            trailingContent = { Icon(Icons.Filled.ChevronRight, null) })
    }
    if (hosts.isNotEmpty()) SettingsGroup(stringResource(R.string.engine_card_window_network), horizontalPadding = 0.dp) {
        for (host in hosts) SettingsRow({ Text(host.name) }, leadingContent = { Laptop() }, trailingContent = {
            TextButton({ connect(host.host, host.port) }) { Text(stringResource(R.string.engine_card_window_confirm)) }
        })
    }
    Column(horizontalAlignment = Alignment.CenterHorizontally) {
        Text(stringResource(R.string.welcome_connect_install), style = MaterialTheme.typography.bodyMedium, textAlign = TextAlign.Center)
        // Plain text, never a link: Google Play's payments policy (NoPurchaseTextsTest).
        Text(stringResource(R.string.welcome_connect_download), style = MaterialTheme.typography.bodyMedium, textAlign = TextAlign.Center)
    }
}

@Composable
internal fun Laptop() {
    Icon(Icons.Filled.Laptop, null, tint = MaterialTheme.colorScheme.primary)
}

@Composable
internal fun ColumnScope.ManualHost(connect: (String, Int) -> Unit) {
    var input by rememberSaveable { mutableStateOf("") }
    val route = DirectRoutes.additional(input.trim(), 8765)
    val submit = { route?.let { connect(it.host, it.port) }; Unit }
    Heading(R.string.welcome_address, R.string.welcome_address_hint)
    Text(stringResource(R.string.welcome_address_path), style = MaterialTheme.typography.titleMedium)
    TextField(input, { input = it }, Modifier.fillMaxWidth().testTag(PairingTestTags.HOST_FIELD),
        label = { Text(stringResource(R.string.welcome_address_field)) }, singleLine = true,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
        keyboardActions = KeyboardActions(onGo = { submit() }),
        isError = input.isNotEmpty() && route == null,
        supportingText = { Text(stringResource(R.string.welcome_address_example)) })
    Button(submit, Modifier.align(Alignment.End), enabled = route != null) {
        Text(stringResource(R.string.engine_card_window_continue))
    }
}

@Composable
internal fun PairResult(icon: ImageVector, title: String, hint: Int, action: Int, run: () -> Unit,
                        secondary: Int = R.string.welcome_error_back, back: (() -> Unit)? = null) {
    WelcomeIcon(icon, success = back == null)
    Text(title, style = MaterialTheme.typography.headlineSmall, textAlign = TextAlign.Center)
    Text(stringResource(hint), color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
    Button(run) { Text(stringResource(action)) }
    if (back != null) TextButton(back) { Text(stringResource(secondary)) }
}
