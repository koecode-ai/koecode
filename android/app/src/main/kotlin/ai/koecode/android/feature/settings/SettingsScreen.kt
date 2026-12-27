// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.settings

import ai.koecode.android.common.problemText
import ai.koecode.android.feature.agents.AgentSettingsViewModel
import ai.koecode.android.feature.agents.AgentsContent
import ai.koecode.android.feature.agents.CommonChange
import ai.koecode.android.feature.common.EnginePicker
import ai.koecode.android.feature.common.SwitchRow
import ai.koecode.testtags.AgentsTestTags
import ai.koecode.android.feature.common.settingsFrame
import ai.koecode.android.feature.common.settingsScroll
import androidx.compose.material3.MaterialTheme

import ai.koecode.android.feature.connection.EngineRow
import ai.koecode.android.feature.connection.display
import ai.koecode.connection.engine.PairedEngine

import ai.koecode.account.AccountView
import ai.koecode.account.ProState
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.Icon
import ai.koecode.android.R
import ai.koecode.android.connection.DeviceDescription
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.chat.SessionView
import ai.koecode.android.feature.common.NoticeMark
import ai.koecode.android.feature.common.SettingsGroup
import ai.koecode.android.feature.common.SettingsRow
import ai.koecode.android.feature.common.settingsRowColors
import ai.koecode.android.feature.connection.ConnectionErrorTexts
import ai.koecode.android.feature.connection.EnginesViewModel
import ai.koecode.android.feature.connection.NeedsProDot
import ai.koecode.android.feature.connection.connectionStateText
import ai.koecode.android.feature.sessions.selectedMark
import ai.koecode.android.navigation.SettingsSection
import ai.koecode.android.settings.AppSettings
import ai.koecode.android.ScreenDuration
import ai.koecode.android.feature.common.DropdownRow
import ai.koecode.android.feature.common.MenuChoice
import ai.koecode.android.settings.Appearance
import android.widget.Toast
import androidx.compose.ui.platform.LocalContext
import java.io.IOException
import ai.koecode.testtags.SettingsTestTags
import ai.koecode.ui.RadioList
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.ui.Alignment
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Dns
import androidx.compose.material.icons.filled.Forum
import androidx.compose.material.icons.filled.Palette
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch

@Composable
fun SettingsScreen(
    hosts: EnginesViewModel,
    account: StateFlow<AccountView>,
    onSection: (SettingsSection) -> Unit,
    onBack: () -> Unit,
) {
    EnginesScaffold(title = stringResource(R.string.settings), hosts = hosts, onBack = onBack) {
        SectionRows(account) { Modifier.clickable { onSection(it) } }
    }
}

/**
 * The sections of Settings on a wide window, in the session list's place: the phone's rows and their order, with
 * [selected], the section of the page on the right, marked. Back is the page's arrow, the only one.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsSideBar(
    selected: SettingsSection?,
    account: StateFlow<AccountView>,
    onSection: (SettingsSection) -> Unit,
) {
    KcScaffold(
        topBar = {
            TopAppBar(
                // In line with the rows' names, which their mark sets in.
                title = { Text(text = stringResource(R.string.settings), modifier = Modifier.padding(start = 8.dp)) },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = Color.Transparent, scrolledContainerColor = Color.Transparent),
            )
        },
    ) { padding ->
        Column(
            modifier = Modifier
                .settingsFrame(padding).settingsScroll()
                .selectableGroup(),
        ) {
            SectionRows(account) { section ->
                Modifier.clip(RoundedCornerShape(12.dp))
                    .selectedMark(section == selected)
                    .selectable(selected = section == selected, role = Role.Tab) { onSection(section) }
            }
        }
    }
}

/** Settings › Connection on a wide window: the paired engines and «Add an engine». */
@Composable
fun ConnectionScreen(hosts: EnginesViewModel, onPair: () -> Unit, onHost: (String) -> Unit, onHelp: () -> Unit, onBack: () -> Unit) {
    EnginesScaffold(title = stringResource(SettingsSection.Connection.title), hosts = hosts, onHelp = onHelp, onBack = onBack) {
        val rows by hosts.hosts.collectAsStateWithLifecycle()
        val hidden by hosts.hidden.collectAsStateWithLifecycle()
        EngineList(rows, hidden, onPair, onHost)
    }
}

/** Settings › General. */
@Composable
fun GeneralScreen(settings: AppSettings, agents: AgentSettingsViewModel, onHelp: () -> Unit, onBack: () -> Unit) {
    KcScaffold(topBar = { BackTopBar(title = stringResource(SettingsSection.General.title), onBack = onBack, onHelp = onHelp) }) { padding ->
        Column(modifier = Modifier.settingsFrame(padding).settingsScroll()) {
            SettingsGroup(stringResource(R.string.appearance), Icons.Filled.Palette) {
                AppearanceOptions(settings)
                val selected by settings.screenDuration.collectAsStateWithLifecycle(initialValue = ScreenDuration.System)
                val scope = rememberCoroutineScope()
                val context = LocalContext.current
                DropdownRow(
                    title = stringResource(R.string.keep_screen_on),
                    detail = stringResource(R.string.keep_screen_help),
                    choices = ScreenDuration.entries.map { option ->
                        val label = when (option) {
                            ScreenDuration.System -> stringResource(R.string.keep_screen_system)
                            ScreenDuration.Always -> stringResource(R.string.always)
                            else -> stringResource(R.string.keep_screen_minutes, option.minutes)
                        }
                        MenuChoice(label, selected == option) {
                            scope.launch {
                                try {
                                    settings.setScreenDuration(option)
                                } catch (_: IOException) {
                                    Toast.makeText(context, R.string.organization_action_failed, Toast.LENGTH_SHORT).show()
                                }
                            }
                        }
                    },
                )
            }
            SettingsGroup(stringResource(R.string.sessions_section), Icons.Filled.Forum) {
                SettingsRow(
                    headlineContent = { Text(stringResource(R.string.open_sessions_in)) },
                    supportingContent = { Text(stringResource(R.string.open_sessions_in_device_description)) },
                )
                val tablet = DeviceDescription.isTablet(LocalConfiguration.current)
                val opening by remember(settings, tablet) { settings.openingView(tablet) }
                    .collectAsStateWithLifecycle(initialValue = SessionView.own(tablet))
                val scope = rememberCoroutineScope()
                RadioList(
                    colors = settingsRowColors(),
                    options = SessionView.entries,
                    selected = opening,
                    onSelect = { scope.launch { settings.setOpeningView(it) } },
                    label = { stringResource(if (it == SessionView.Chat) R.string.open_sessions_in_chat else R.string.open_sessions_in_terminal) },
                )
                val screen by agents.state.collectAsStateWithLifecycle()
                if (screen.showsEnginePicker) {
                    EnginePicker(screen.engines, screen.engineId, emptyList(), AgentsTestTags.ENGINE, allowOffline = false, onSelect = agents::selectEngine)
                }
                (screen.content as? AgentsContent.Ready)?.let { ready ->
                    val writable = ready.online
                    ready.settings.restoreSessions?.let { restore ->
                        SwitchRow(
                            title = stringResource(R.string.restore_sessions),
                            description = stringResource(R.string.restore_sessions_description),
                            checked = restore,
                            enabled = writable,
                            onChanged = { agents.change(CommonChange.RestoreSessions(it)) },
                        )
                        if (restore) ready.settings.startOnUse?.let { on ->
                            SwitchRow(
                                modifier = Modifier.testTag(SettingsTestTags.START_ON_USE),
                                title = stringResource(R.string.start_on_use),
                                description = stringResource(R.string.start_on_use_description),
                                checked = on,
                                enabled = writable,
                                onChanged = { agents.change(CommonChange.StartOnUse(it)) },
                            )
                        }
                    }
                }
                val problem by agents.problem.collectAsStateWithLifecycle()
                problem?.let { Text(LocalResources.current.problemText(it), color = MaterialTheme.colorScheme.error) }
            }
        }
    }
}

/**
 * A screen with the paired engines in it. A host the connection unpaired on its own (it forgot this device, or its
 * certificate changed) is reported in a snackbar.
 */
@Composable
private fun EnginesScaffold(title: String, hosts: EnginesViewModel, onBack: () -> Unit, onHelp: (() -> Unit)? = null, content: @Composable ColumnScope.() -> Unit) {
    val snackbar = remember { SnackbarHostState() }
    val resources = LocalResources.current

    LaunchedEffect(hosts) {
        hosts.removed.collect { removed ->
            val reason = removed.reason ?: return@collect
            snackbar.showSnackbar(
                resources.getString(
                    R.string.host_removed_by_connection,
                    removed.engine.name,
                    resources.getString(ConnectionErrorTexts.connection(reason)),
                ),
            )
        }
    }

    KcScaffold(
        topBar = { BackTopBar(title = title, onBack = onBack, onHelp = onHelp) },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        Column(modifier = Modifier.settingsFrame(padding).settingsScroll(), content = content)
    }
}

/** The paired engines, each with its live state, and «Add an engine». */
@Composable
internal fun EngineList(rows: List<EngineRow>, hidden: List<PairedEngine>, onPair: () -> Unit, onHost: (String) -> Unit) {
    SettingsGroup(stringResource(R.string.engine_card_list), Icons.Filled.Dns) {
        if (rows.isEmpty() && hidden.isEmpty()) {
            SettingsRow(headlineContent = { Text(text = stringResource(R.string.settings_connection_empty)) })
        }
        for (row in rows) key(row.engine.id) {
            val engine = row.engine
            val status = connectionStateText(row.notice)
            SettingsRow(
                headlineContent = { Text(text = engine.name) },
                supportingContent = { engine.routes.rows.firstOrNull()?.let { Text(it.display()) } },
                trailingContent = { Text(status) },
                leadingContent = { NoticeMark(row.notice) },
                modifier = Modifier
                    .clickable { onHost(engine.id) }
                    .testTag(SettingsTestTags.HOST),
            )
        }
        // Out of view without Pro: listed after the shown ones, never connected; the page says why.
        for (engine in hidden) key(engine.id) {
            SettingsRow(
                headlineContent = { Text(text = engine.name) },
                supportingContent = {
                    engine.routes.rows.firstOrNull()?.let { Text(it.display()) }
                },
                leadingContent = { NeedsProDot() },
                trailingContent = { Text(stringResource(R.string.engines_state_needs_pro)) },
                modifier = Modifier
                    .clickable { onHost(engine.id) }
                    .testTag(SettingsTestTags.HIDDEN_HOST),
            )
        }
        TextButton(
            onClick = onPair,
            modifier = Modifier.padding(horizontal = 8.dp).testTag(SettingsTestTags.ADD_HOST),
        ) {
            Text(text = stringResource(R.string.engines_add))
        }
    }
    if (rows.isNotEmpty()) {
        Text(stringResource(if (hidden.isEmpty()) R.string.engine_card_auto else R.string.engine_card_free),
            Modifier.padding(horizontal = 28.dp), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun AppearanceOptions(settings: AppSettings) {
    val appearance by settings.appearance.collectAsStateWithLifecycle(initialValue = Appearance.Default)
    val scope = rememberCoroutineScope()
    SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(12.dp)) {
        Appearance.entries.forEachIndexed { index, option ->
            SegmentedButton(
                selected = appearance == option,
                onClick = { scope.launch { settings.setAppearance(option) } },
                shape = SegmentedButtonDefaults.itemShape(index, Appearance.entries.size),
                label = { Text(stringResource(option.label)) },
            )
        }
    }
}

private val SettingsSection.title: Int
    get() = when (this) {
        SettingsSection.Connection -> R.string.settings_engines
        SettingsSection.Conversation -> R.string.settings_conversation
        SettingsSection.Notifications -> R.string.settings_notifications
        SettingsSection.Agents -> R.string.agents_settings_title
        SettingsSection.Mcp -> R.string.mcp_servers_title
        SettingsSection.Account -> R.string.pro_mobile_title
        SettingsSection.General -> R.string.settings_general
        SettingsSection.About -> R.string.settings_help_about
    }

/** Each row's tag, the one the instrumented tests know it by. */
private val SettingsSection.tag: String
    get() = when (this) {
        SettingsSection.Connection -> SettingsTestTags.CONNECTION
        SettingsSection.Conversation -> SettingsTestTags.CONVERSATION
        SettingsSection.Notifications -> SettingsTestTags.NOTIFICATIONS
        SettingsSection.Agents -> SettingsTestTags.AGENTS
        SettingsSection.Mcp -> SettingsTestTags.MCP
        SettingsSection.Account -> SettingsTestTags.ACCOUNT
        SettingsSection.General -> SettingsTestTags.GENERAL
        SettingsSection.About -> SettingsTestTags.ABOUT
    }

private val Appearance.label: Int
    get() = when (this) {
        Appearance.System -> R.string.theme_system
        Appearance.Light -> R.string.theme_light
        Appearance.Dark -> R.string.theme_dark
    }

private val groups =
    listOf(
        listOf(SettingsSection.General, SettingsSection.Account, SettingsSection.Conversation, SettingsSection.Notifications),
        listOf(SettingsSection.Connection, SettingsSection.Agents, SettingsSection.Mcp),
        listOf(SettingsSection.About),
    )

@Composable
private fun SectionRows(account: StateFlow<AccountView>, row: @Composable (SettingsSection) -> Modifier) {
    val view by account.collectAsStateWithLifecycle()
    for (group in groups) SettingsGroup {
        for (section in group) SettingsRow(
            headlineContent = { Text(stringResource(section.title)) },
            leadingContent = { Icon(section.icon, null) },
            trailingContent = {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (section == SettingsSection.Account) {
                        val label = when (view.state) {
                            ProState.Pro -> R.string.account_pro
                            ProState.SignedOut -> R.string.account_sign_in
                            ProState.NoPro -> R.string.pro_mobile_free
                            ProState.ClockWrong, ProState.Unreachable -> R.string.pro_desktop_unknown
                        }
                        Text(stringResource(label))
                    }
                    Icon(Icons.Outlined.ChevronRight, null)
                }
            },
            modifier = row(section).testTag(section.tag),
        )
    }
}

private val SettingsSection.icon
    get() = when (this) {
        SettingsSection.General -> Icons.Outlined.Settings
        SettingsSection.Account -> Icons.Outlined.AccountCircle
        SettingsSection.Conversation -> Icons.Outlined.Forum
        SettingsSection.Notifications -> Icons.Outlined.Notifications
        SettingsSection.Connection -> Icons.Outlined.Dns
        SettingsSection.Agents -> Icons.Outlined.AutoAwesome
        SettingsSection.Mcp -> Icons.Outlined.Power
        SettingsSection.About -> Icons.Outlined.HelpOutline
    }
