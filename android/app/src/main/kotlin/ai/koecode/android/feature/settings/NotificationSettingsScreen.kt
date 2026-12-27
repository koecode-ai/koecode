// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.settings

import ai.koecode.android.feature.common.settingsFrame
import ai.koecode.android.feature.common.settingsScroll

import ai.koecode.android.R
import ai.koecode.android.common.problemText
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.SettingsGroup
import ai.koecode.android.feature.common.SettingsRow
import ai.koecode.android.feature.common.SwitchRow
import ai.koecode.android.feature.common.settingsWarningColor
import ai.koecode.android.notifications.AlertSwitch
import ai.koecode.android.notifications.NotificationChannels
import ai.koecode.android.notifications.NotificationPermission
import ai.koecode.android.notifications.NotificationPermissionState
import ai.koecode.android.notifications.channelSettingsIntent
import ai.koecode.android.notifications.notificationSettingsIntent
import ai.koecode.android.notifications.postTestNotification
import ai.koecode.android.notifications.rememberNotificationPermissionRequest
import ai.koecode.android.push.PushAvailability
import ai.koecode.testtags.NotificationSettingsTestTags
import ai.koecode.ui.theme.KcColors
import ai.koecode.ui.theme.KcScaffold
import android.app.NotificationManager
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.media.RingtoneManager
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.AutoAwesome
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.launch

/** Local notification permission and channels are independent of the engines' alert settings. */
@Composable
fun NotificationSettingsScreen(
    permission: NotificationPermission,
    engineSwitches: NotificationSwitchesViewModel,
    onBack: () -> Unit,
    onHelp: () -> Unit,
    /** Whether this phone can get push through FCM; without Google Play services the reminder says so. */
    push: PushAvailability = PushAvailability.NotBuilt,
    /** Whether the account's proof is valid for push: without it, alerts with the app closed are Pro's. */
    pushPro: Boolean = false,
) {
    val context = LocalContext.current
    val resources = LocalResources.current
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }
    val switches by engineSwitches.state.collectAsStateWithLifecycle()
    val switchProblem by engineSwitches.problem.collectAsStateWithLifecycle()
    val allowed by permission.allowed.collectAsStateWithLifecycle()
    val loaded by permission.state.collectAsStateWithLifecycle(initialValue = null)
    val permissionState = loaded ?: if (allowed) NotificationPermissionState.Granted else NotificationPermissionState.Denied
    val request = rememberNotificationPermissionRequest(permission)
    // Read again on every return to the screen (the user may have changed them in Android's settings).
    var reads by remember { mutableIntStateOf(0) }
    LifecycleResumeEffect(Unit) {
        reads++
        permission.refresh()
        onPauseOrDispose { }
    }
    fun open(intent: Intent) {
        try {
            context.startActivity(intent)
        } catch (_: ActivityNotFoundException) {
            scope.launch { snackbar.showSnackbar(resources.getString(R.string.notifications_test_failed)) }
        }
    }
    val allow: () -> Unit = {
        if (permissionState == NotificationPermissionState.NotAsked) request.request() else open(notificationSettingsIntent(context))
    }

    LaunchedEffect(switchProblem) {
        switchProblem?.let {
            snackbar.showSnackbar(resources.problemText(it))
            engineSwitches.dismissProblem()
        }
    }

    val sounds = remember(reads, resources.configuration.locales) {
        listOf(NotificationChannels.ATTENTION, NotificationChannels.TURNS).associateWith { channelSound(context, it) }
    }
    NotificationForm(
        permissionState, switches, push, pushPro, sounds, snackbar, onBack, onHelp, allow,
        openChannel = { open(channelSettingsIntent(context, it)) },
        test = {
            val result = if (postTestNotification(context)) R.string.notifications_test_sent else R.string.notifications_test_failed
            reads++
            permission.refresh()
            scope.launch { snackbar.showSnackbar(resources.getString(result)) }
        },
        set = engineSwitches::set,
    )
}

internal fun deliveryDetail(push: PushAvailability, hasPush: Boolean): Int = when (push) {
    PushAvailability.NoGooglePlay -> R.string.notifications_no_google_play
    PushAvailability.NotBuilt -> R.string.notifications_no_push
    PushAvailability.Ready -> if (hasPush) R.string.notice_anytime else R.string.notice_closed
}

@Composable
internal fun NotificationForm(
    permission: NotificationPermissionState,
    switches: NotificationSwitches,
    push: PushAvailability,
    hasPush: Boolean,
    sounds: Map<String, String>,
    snackbar: SnackbarHostState,
    onBack: () -> Unit,
    onHelp: () -> Unit,
    allow: () -> Unit,
    openChannel: (String) -> Unit,
    test: () -> Unit,
    set: (AlertSwitch, Boolean) -> Unit,
) {
    val allowed = permission == NotificationPermissionState.Granted
    val detail = deliveryDetail(push, hasPush)
    val always = detail == R.string.notice_anytime
    KcScaffold(
        topBar = { BackTopBar(title = stringResource(R.string.settings_notifications), onBack = onBack, onHelp = onHelp) },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        Column(
            modifier = Modifier
                .settingsFrame(padding).settingsScroll()
                .testTag(NotificationSettingsTestTags.SCREEN),
        ) {
            SettingsGroup(stringResource(R.string.notice_device), Icons.Filled.Notifications) {
                SettingsRow(
                    headlineContent = { Text(stringResource(R.string.settings_notifications)) },
                    supportingContent = if (allowed) null else ({
                        Text(stringResource(R.string.notice_missing), color = settingsWarningColor())
                    }),
                    trailingContent = {
                        if (allowed) {
                            Text(stringResource(R.string.notifications_permission_allowed), color = KcColors.StatusOnline)
                        } else {
                            OutlinedButton(onClick = allow, modifier = Modifier.testTag(NotificationSettingsTestTags.PERMISSION_BUTTON)) {
                                Text(stringResource(if (permission == NotificationPermissionState.NotAsked) R.string.allow else R.string.notice_system))
                            }
                        }
                    },
                    modifier = Modifier.testTag(NotificationSettingsTestTags.PERMISSION),
                )
                Column(modifier = Modifier.alpha(if (allowed) 1f else 0.5f)) {
                    SettingsRow(
                        headlineContent = { Text(stringResource(R.string.notice_when)) },
                        supportingContent = { Text(stringResource(detail)) },
                        trailingContent = {
                            Text(
                                stringResource(if (always) R.string.always else R.string.notice_open),
                                color = if (always && allowed) KcColors.StatusOnline else MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        },
                    )
                    ChannelRow(
                        R.string.notice_waiting_sound, R.string.notice_waiting_detail, NotificationChannels.ATTENTION,
                        sounds[NotificationChannels.ATTENTION].orEmpty(), allowed, openChannel,
                    )
                    ChannelRow(
                        R.string.notice_other_sound, R.string.notice_other_detail, NotificationChannels.TURNS,
                        sounds[NotificationChannels.TURNS].orEmpty(), allowed, openChannel,
                    )
                    SettingsRow(
                        headlineContent = { Text(stringResource(R.string.notice_check)) },
                        supportingContent = { Text(stringResource(R.string.notice_test_detail)) },
                        trailingContent = {
                            OutlinedButton(onClick = test, enabled = allowed, modifier = Modifier.testTag(NotificationSettingsTestTags.TEST)) {
                                Text(stringResource(R.string.notice_try))
                            }
                        },
                    )
                }
            }
            SettingsGroup(stringResource(R.string.notice_events), Icons.Filled.AutoAwesome) {
                for (switch in AlertSwitch.entries) {
                    val (title, description, tag) = when (switch) {
                        AlertSwitch.NeedsYou -> Triple(R.string.notice_waiting, R.string.notice_waiting_info, NotificationSettingsTestTags.NEEDS_YOU)
                        AlertSwitch.PlanFinished -> Triple(R.string.notice_plan, R.string.notice_plan_info, NotificationSettingsTestTags.PLAN)
                        AlertSwitch.KoeMessage -> Triple(R.string.notice_koe, R.string.notice_koe_info, NotificationSettingsTestTags.KOE)
                        AlertSwitch.TurnEnded -> Triple(R.string.notice_turn, R.string.notice_turn_info, NotificationSettingsTestTags.TURN)
                    }
                    SwitchRow(
                        title = stringResource(title),
                        description = stringResource(description),
                        checked = switches.valueOf(switch),
                        onChanged = { set(switch, it) },
                        enabled = switches.enabled,
                        modifier = Modifier.testTag(tag),
                    )
                }
            }
            val footer = when (switches.locked) {
                SwitchesLocked.NoEngine -> R.string.notifications_switches_no_engine
                SwitchesLocked.Loading -> R.string.notifications_switches_loading
                null -> null
            }
            if (footer != null) Text(
                stringResource(footer),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp)
                    .testTag(NotificationSettingsTestTags.SWITCHES_LOCKED),
            )
        }
    }
}

@Composable
private fun ChannelRow(title: Int, detail: Int, id: String, sound: String, enabled: Boolean, open: (String) -> Unit) {
    SettingsRow(
        headlineContent = { Text(stringResource(title)) },
        supportingContent = { Text(stringResource(detail)) },
        trailingContent = {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(sound, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.widthIn(max = 136.dp))
                Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, contentDescription = null)
            }
        },
        modifier = Modifier.clickable(enabled = enabled) { open(id) }.testTag(NotificationSettingsTestTags.sound(id)),
    )
}

internal fun channelSound(context: Context, id: String): String {
    val channel = context.getSystemService(NotificationManager::class.java).getNotificationChannel(id)
    val uri = channel?.sound
    return when {
        uri == null || channel.importance == NotificationManager.IMPORTANCE_NONE -> context.getString(R.string.notification_sound_silent)
        uri == NotificationChannels.tone(context, R.raw.notice_chime) -> context.getString(R.string.notification_sound_chime)
        uri == NotificationChannels.tone(context, R.raw.notice_soft) -> context.getString(R.string.notification_sound_soft)
        RingtoneManager.isDefault(uri) -> context.getString(R.string.notification_sound_standard)
        else -> runCatching { RingtoneManager.getRingtone(context, uri)?.getTitle(context) }.getOrNull()
            ?: context.getString(R.string.notice_system)
    }
}
