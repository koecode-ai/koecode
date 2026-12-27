// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.account

import ai.koecode.account.AccountDevice
import ai.koecode.account.AccountView
import ai.koecode.account.ProState
import ai.koecode.android.R
import ai.koecode.android.feature.common.SettingsGroup
import ai.koecode.android.feature.common.SettingsRow
import ai.koecode.testtags.AccountTestTags
import ai.koecode.ui.RadioList
import android.icu.text.ListFormatter
import android.icu.text.RelativeDateTimeFormatter
import android.icu.text.RelativeDateTimeFormatter.RelativeUnit
import ai.koecode.android.feature.common.settingsRowColors
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material.icons.filled.Person
import androidx.compose.material.icons.filled.Devices
import androidx.compose.material.icons.filled.Dns
import androidx.compose.material.icons.filled.Star
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp

@Composable
private fun deviceName(device: AccountDevice): String {
    val platform = when (device.platform) {
        "android" -> stringResource(R.string.account_platform_android)
        "ios" -> stringResource(R.string.account_platform_ios)
        "ipados" -> stringResource(R.string.account_platform_ipados)
        "linux" -> stringResource(R.string.account_platform_linux)
        "windows" -> stringResource(R.string.account_platform_windows)
        "macos" -> stringResource(R.string.account_platform_macos)
        else -> device.platform
    }
    return listOfNotNull(device.label, platform).filter(String::isNotBlank).distinct().joinToString(" · ")
}

@Composable
private fun activity(device: AccountDevice): String? {
    if (device.isThis) return stringResource(R.string.account_device_this)
    val time = device.lastActive ?: return null
    val formatter = RelativeDateTimeFormatter.getInstance(LocalResources.current.configuration.locales[0])
    val minutes = (System.currentTimeMillis() / 1000 - time) / 60
    val relative = when {
        minutes < 1 -> formatter.format(RelativeDateTimeFormatter.Direction.PLAIN, RelativeDateTimeFormatter.AbsoluteUnit.NOW)
        else -> {
            val (count, unit) = when {
                minutes < 60 -> minutes to RelativeUnit.MINUTES
                minutes < 1440 -> minutes / 60 to RelativeUnit.HOURS
                else -> minutes / 1440 to RelativeUnit.DAYS
            }
            formatter.format(count.toDouble(), RelativeDateTimeFormatter.Direction.LAST, unit)
        }
    }
    return stringResource(R.string.account_device_active, relative)
}

@Composable
internal fun Replacement(devices: List<AccountDevice>, dismiss: () -> Unit, replace: (String) -> Unit) {
    var selected by remember(devices) { mutableStateOf(devices.first()) }
    AlertDialog(
        onDismissRequest = dismiss,
        title = { Text(stringResource(R.string.pro_desktop_limit, devices.size.toString())) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                Text(stringResource(R.string.pro_mobile_choose))
                RadioList(colors = settingsRowColors(), options = devices, selected = selected, onSelect = { selected = it }, label = { deviceName(it) }, detail = { activity(it) })
                Text(stringResource(R.string.pro_mobile_replace))
            }
        },
        confirmButton = { TextButton(onClick = { replace(selected.id) }) { Text(stringResource(R.string.pro_desktop_replace)) } },
        dismissButton = { TextButton(onClick = dismiss) { Text(stringResource(R.string.cancel)) } },
    )
}

private data class Target(val device: AccountDevice? = null, val all: Boolean = false)

@Composable
internal fun Sessions(view: AccountView, actions: AccountViewModel, hidden: List<String>) {
    var target by remember(view.email) { mutableStateOf<Target?>(null) }
    SettingsGroup(stringResource(R.string.pro_desktop_sessions), Icons.Filled.Devices) {
        view.devices.sortedByDescending { it.isThis }.forEach { device ->
            val info = activity(device)
            SettingsRow(
                headlineContent = { Text(deviceName(device)) },
                supportingContent = info?.let { { Text(it) } },
                trailingContent = if (device.isThis || view.subscription != null) {
                    {
                        TextButton(
                            onClick = { target = Target(device) }, enabled = !view.busy,
                            modifier = if (device.isThis) Modifier.testTag(AccountTestTags.SIGN_OUT) else Modifier,
                        ) { Text(stringResource(R.string.pro_desktop_leave), maxLines = 1) }
                    }
                } else null,
            )
        }
        // An offline relaunch can still have a valid proof, but never a stored list of devices.
        if (view.devices.none { it.isThis }) {
            TextButton(onClick = { target = Target() }, modifier = Modifier.padding(horizontal = 12.dp)) {
                Text(stringResource(R.string.pro_desktop_leave))
            }
        }
        TextButton(onClick = { target = Target(all = true) }, enabled = !view.busy, modifier = Modifier.padding(horizontal = 12.dp)) {
            Text(stringResource(R.string.pro_desktop_all))
        }
    }
    target?.let { choice ->
        val device = choice.device
        val all = choice.all
        val remote = device?.takeUnless { it.isThis }
        val pro = view.state == ProState.Pro
        val title = when {
            all -> stringResource(R.string.pro_desktop_ask_all)
            remote != null -> stringResource(R.string.pro_desktop_ask, deviceName(remote))
            else -> stringResource(R.string.pro_mobile_ask)
        }
        AlertDialog(
            onDismissRequest = { target = null },
            title = { Text(title) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    if (all) Fact(Icons.Filled.Person, stringResource(R.string.account_sign_out_everywhere_note))
                    if (remote != null) {
                        Text(stringResource(if (pro) R.string.pro_desktop_remote else R.string.pro_desktop_remote_free))
                    } else {
                        if (pro && hidden.isNotEmpty()) {
                            val names = ListFormatter.getInstance(LocalResources.current.configuration.locales[0]).format(hidden)
                            Fact(Icons.Filled.Dns, stringResource(R.string.pro_desktop_hidden, names))
                        }
                        if (view.hasPush) Fact(Icons.Filled.Notifications, stringResource(if (all) R.string.pro_mobile_push_all else R.string.pro_mobile_push))
                        Fact(Icons.Filled.Star, stringResource(when {
                            !pro -> R.string.pro_desktop_again
                            view.endsAt != null || view.subscription == "canceling" -> R.string.pro_desktop_until
                            else -> R.string.pro_mobile_keep
                        }))
                    }
                }
            },
            confirmButton = {
                TextButton(onClick = {
                    target = null
                    when {
                        all -> actions.signOutEverywhere()
                        remote != null -> actions.removeDevice(remote.id)
                        else -> actions.signOut()
                    }
                }) { Text(stringResource(R.string.account_sign_out), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { target = null }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}

@Composable
private fun Fact(icon: ImageVector, text: String) {
    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Icon(icon, contentDescription = null)
        Text(text)
    }
}
