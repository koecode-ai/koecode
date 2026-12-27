// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.agents

import ai.koecode.android.feature.common.settingsFrame
import ai.koecode.android.feature.common.settingsScroll

import ai.koecode.android.R
import ai.koecode.android.common.problemText
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.EnginePicker
import ai.koecode.android.feature.common.FailedState
import ai.koecode.android.feature.common.PickerDialog
import ai.koecode.android.feature.common.SettingsGroup
import ai.koecode.android.feature.common.SettingsRow
import ai.koecode.android.feature.common.SwitchRow
import ai.koecode.android.feature.common.ValueRow
import ai.koecode.android.feature.koe.KoeAgentSetting
import ai.koecode.android.feature.koe.KoeSettingsViewModel
import ai.koecode.android.feature.sessions.AgentIconView
import ai.koecode.android.feature.sessions.AgentStatus
import ai.koecode.android.feature.sessions.agentStatusText
import ai.koecode.android.text.engineTextRenderer
import ai.koecode.koewire.PermissionMode
import ai.koecode.testtags.AgentsTestTags
import ai.koecode.ui.ConfirmationDialog
import ai.koecode.ui.EmptyState
import ai.koecode.ui.LoadingState
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Apps
import androidx.compose.material.icons.filled.AutoAwesome
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material.icons.filled.Groups
import androidx.compose.material.icons.filled.Star
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/**
 * The selected engine's catalogue, expandable rows and common settings.
 * With more than one engine paired, an engine picker heads the screen. Everything is read from and written to the engine.
 */
@Composable
fun AgentsScreen(viewModel: AgentSettingsViewModel, koe: KoeSettingsViewModel, hidden: List<String>, onHelp: () -> Unit, onBack: () -> Unit) {
    val screen by viewModel.state.collectAsStateWithLifecycle()
    val addForm by viewModel.addForm.collectAsStateWithLifecycle()
    val rechecking by viewModel.rechecking.collectAsStateWithLifecycle()

    AgentsScaffold(
        title = stringResource(R.string.agents_settings_title),
        screen = screen,
        viewModel = viewModel,
        onBack = onBack,
        onHelp = onHelp,
        header = {
            if (screen.showsEnginePicker || hidden.isNotEmpty()) {
                EnginePicker(screen.engines, screen.engineId, hidden, AgentsTestTags.ENGINE, allowOffline = false, onSelect = viewModel::selectEngine)
            }
        },
    ) { content ->
        key(screen.engineId) {
            AgentsList(content, rechecking, viewModel, screen.engineName)
            CommonSettings(content, viewModel) {
                screen.engineId?.let { KoeAgentSetting(koe, it) }
            }
        }
    }

    if (addForm != null && (screen.content as? AgentsContent.Ready)?.online == true) {
        AddAgentDialog(addForm!!, screen.engineName, onAdd = viewModel::addAgent, onDismiss = viewModel::closeAddAgent)
    }
}

@Composable
private fun AgentsScaffold(
    title: String,
    screen: AgentsScreenState,
    viewModel: AgentSettingsViewModel,
    onBack: () -> Unit,
    onHelp: () -> Unit,
    header: @Composable () -> Unit = {},
    ready: @Composable (AgentsContent.Ready) -> Unit,
) {
    val problem by viewModel.problem.collectAsStateWithLifecycle()
    val added by viewModel.added.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    val resources = LocalResources.current

    LaunchedEffect(added) {
        added?.let {
            snackbar.showSnackbar(resources.getString(R.string.agents_check_success, it))
            viewModel.dismissAdded()
        }
    }

    LaunchedEffect(problem) {
        problem?.let {
            snackbar.showSnackbar(resources.problemText(it))
            viewModel.dismissProblem()
        }
    }

    KcScaffold(
        topBar = { BackTopBar(title = title, onBack = onBack, onHelp = onHelp) },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        Column(modifier = Modifier.settingsFrame(padding).settingsScroll()) {
            header()
            when (val content = screen.content) {
                AgentsContent.NoEngine -> EmptyState(message = stringResource(R.string.agents_no_engine))
                AgentsContent.Offline -> OfflineAgents(screen)
                AgentsContent.Loading -> LoadingState(text = stringResource(R.string.agents_loading))
                AgentsContent.Failed -> FailedState(message = stringResource(R.string.agents_load_failed), onRetry = viewModel::retry)
                is AgentsContent.Ready -> {
                    if (!content.online) OfflineAgents(screen) else ready(content)
                }
            }
        }
    }
}

// --- Engine ----------------------------------------------------------------------------------------------

@Composable
private fun OfflineAgents(screen: AgentsScreenState) {
    SettingsGroup(stringResource(R.string.agents_in_engine, screen.engineName), Icons.Filled.AutoAwesome) {
        Note(stringResource(R.string.engine_remedy_unreachable), Modifier.padding(16.dp))
    }
}

// --- The list --------------------------------------------------------------------------------------------

@Composable
private fun AgentsList(content: AgentsContent.Ready, rechecking: Boolean, viewModel: AgentSettingsViewModel, engine: String) {
    val page = content.page
    SettingsGroup(stringResource(R.string.agents_in_engine, engine), Icons.Filled.AutoAwesome) {
        page.detected.forEach { entry -> key(entry.id) { AgentRow(entry, content, viewModel) } }

        FlowRow(
            modifier = Modifier.padding(horizontal = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.Center,
        ) {
            TextButton(
                onClick = viewModel::recheck,
                enabled = content.online && !rechecking,
                modifier = Modifier.testTag(AgentsTestTags.RECHECK),
            ) {
                val unchanged by viewModel.unchanged.collectAsStateWithLifecycle()
                Text(stringResource(when {
                    rechecking -> R.string.agents_searching_now
                    unchanged -> R.string.agents_none_new
                    else -> R.string.agents_check_again
                }))
            }
            if (content.online) {
                TextButton(onClick = viewModel::openAddAgent, modifier = Modifier.testTag(AgentsTestTags.ADD)) {
                    Text(text = stringResource(R.string.agents_add_agent))
                }
            }
        }
    }
    if (page.more.isNotEmpty()) {
        SettingsGroup(stringResource(R.string.agents_other_agents), Icons.Filled.Apps) {
            page.more.forEach { entry -> key(entry.id) { AgentRow(entry, content, viewModel) } }
        }
    }
}

@Composable
private fun AgentRow(entry: AgentEntry, content: AgentsContent.Ready, viewModel: AgentSettingsViewModel) {
    var expanded by rememberSaveable(entry.id) { mutableStateOf(false) }
    val available = entry.choice.canCreate
    val expandable = available || entry.userAdded
    val install = entry.agent.installUrl?.takeIf { !entry.agent.installed && it.startsWith("https://") }
    val uri = LocalUriHandler.current
    // An installed agent the engine cannot run says why, which names its version.
    val blocked = entry.choice.reason?.takeIf { entry.choice.status == AgentStatus.Unavailable }?.let { engineTextRenderer().render(it) }
    val detail = blocked ?: listOfNotNull(entry.agent.version, if (available && !expanded) summary(entry) else null)
        .joinToString("\u00a0· ").ifEmpty { null }
    SettingsRow(
        headlineContent = { Text(text = entry.agent.name, maxLines = 1, overflow = TextOverflow.Ellipsis) },
        supportingContent = detail?.let { { Text(it) } },
        leadingContent = { AgentIconView(entry.choice.icon) },
        trailingContent = {
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (!available) {
                    agentStatusText(entry.choice.status)?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                }
                if (install != null) {
                    TextButton(onClick = { uri.openUri(install) }) { Text(stringResource(R.string.install)) }
                } else if (expandable) {
                    Icon(if (expanded) Icons.Filled.ExpandLess else Icons.Filled.ExpandMore, contentDescription = null)
                }
            }
        },
        modifier = Modifier
            .then(if (expandable) Modifier.clickable(role = Role.Button) { expanded = !expanded } else Modifier)
            .testTag(AgentsTestTags.agent(entry.id)),
    )
    if (expanded && expandable) {
        Column(Modifier.padding(start = 32.dp)) {
            if (available) AgentFields(entry, content, viewModel)
            if (entry.userAdded) UserAgent(entry, content, viewModel)
        }
    }
}

@Composable
private fun summary(entry: AgentEntry): String {
    val model = entry.chosenModel()
    val effort = entry.chosenEffort()?.takeIf { entry.effortChoices().isNotEmpty() }
    return listOfNotNull(
        entry.agent.models?.firstOrNull { it.value == model }?.displayName ?: model ?: stringResource(R.string.agents_default_summary),
        effort?.let { level -> stringResource(R.string.agents_effort_summary, entry.agent.efforts?.firstOrNull { it.value == level }?.displayName ?: level) },
        entry.chosenMode()?.takeIf { entry.modeChoices().isNotEmpty() }?.let { modeName(it) },
        stringResource(R.string.agents_hidden_summary).takeUnless { entry.shownInNewSession },
        stringResource(R.string.agents_plans_summary).takeIf { entry.config?.plans == false },
    ).joinToString("\u00a0· ")
}

@Composable
private fun AgentFields(entry: AgentEntry, content: AgentsContent.Ready, viewModel: AgentSettingsViewModel) {
    val writable = content.online
    val texts = engineTextRenderer()

    entry.agent.lastError?.let { error ->
        Labeled(title = stringResource(R.string.agent_last_error), text = texts.render(error), error = true)
    }
    entry.agent.limitations?.let { limitations ->
        Labeled(title = stringResource(R.string.agent_limitations), text = texts.render(limitations))
    }

    ModelField(entry, writable) { viewModel.change(entry.id, AgentChange.Model(it)) }
    val efforts = entry.effortChoices()
    if (efforts.isNotEmpty()) EffortField(entry, efforts, writable) { viewModel.change(entry.id, AgentChange.Effort(it)) }
    ModeField(entry, writable) { viewModel.change(entry.id, AgentChange.Mode(it)) }

    val newSessionLock = entry.newSessionLock()
    SwitchRow(
        title = stringResource(R.string.agent_show_in_new_session),
        checked = entry.shownInNewSession,
        onChanged = { viewModel.change(entry.id, AgentChange.NewSession(it)) },
        description = newSessionLock?.let { lockText(it) },
        enabled = writable && newSessionLock == null,
        modifier = Modifier.testTag(AgentsTestTags.NEW_SESSION),
    )
    val plansLock = entry.plansLock()
    SwitchRow(
        title = stringResource(R.string.agent_use_in_plans),
        checked = entry.config?.plans == true,
        onChanged = { viewModel.change(entry.id, AgentChange.Plans(it)) },
        description = plansLock?.let { lockText(it) },
        enabled = writable && plansLock == null,
        modifier = Modifier.testTag(AgentsTestTags.PLANS),
    )
}

@Composable
private fun lockText(lock: SwitchLock): String = when (lock) {
    SwitchLock.SessionDefault, SwitchLock.PlanDefault -> stringResource(R.string.agent_is_default_reason)
    SwitchLock.NoPlans -> stringResource(R.string.agent_lock_no_plans)
}

/** The mode field, with the catalogue's modes; none when the agent takes no mode. */
@Composable
private fun ModeField(entry: AgentEntry, writable: Boolean, onChange: (PermissionMode) -> Unit) {
    val choices = entry.modeChoices()
    if (choices.isEmpty()) return
    val chosen = entry.chosenMode()
    var picking by rememberSaveable(entry.id) { mutableStateOf(false) }
    val label: @Composable (ModeChoice?) -> String = { choice ->
        val name = choice?.mode?.let { modeName(it) }.orEmpty()
        if (choice?.offered == false) stringResource(R.string.agents_not_offered, name) else name
    }
    ValueRow(
        title = stringResource(R.string.agents_permissions_label),
        detail = chosen?.let { modeDetail(it) },
        value = label(choices.firstOrNull { it.mode == chosen } ?: chosen?.let { ModeChoice(it) }),
        onClick = { picking = true },
        enabled = writable,
        modifier = Modifier.testTag(AgentsTestTags.MODE),
    )
    if (picking) {
        PickerDialog(
            title = stringResource(R.string.agents_permissions_label),
            options = choices,
            selected = choices.firstOrNull { it.mode == chosen },
            label = { label(it) },
            detail = { it?.mode?.let { mode -> modeDetail(mode) } },
            onSelect = { it?.let { choice -> if (choice.mode != chosen) onChange(choice.mode) } },
            onDismiss = { picking = false },
        )
    }
}

/** A mode's name: the app's for the modes it knows, else the engine's id (never breaks on a new one). */
@Composable
private fun modeName(mode: PermissionMode): String = when (mode) {
    PermissionMode.Default -> stringResource(R.string.permission_mode_default)
    PermissionMode.AcceptEdits -> stringResource(R.string.permission_mode_accept_edits)
    PermissionMode.AutoMode -> stringResource(R.string.permission_mode_auto)
    PermissionMode.BypassPermissions -> stringResource(R.string.permission_mode_bypass)
    PermissionMode.Plan -> stringResource(R.string.agent_mode_plan)
    is PermissionMode.Unknown -> mode.rawValue
}

@Composable
private fun modeDetail(mode: PermissionMode): String? = when (mode) {
    PermissionMode.Default -> stringResource(R.string.agent_mode_default_detail)
    PermissionMode.AcceptEdits -> stringResource(R.string.agent_mode_accept_edits_detail)
    PermissionMode.AutoMode -> stringResource(R.string.agent_mode_auto_detail)
    PermissionMode.BypassPermissions -> stringResource(R.string.agent_mode_bypass_detail)
    PermissionMode.Plan -> stringResource(R.string.agent_mode_plan_detail)
    is PermissionMode.Unknown -> null
}

/** The model field: «El del agente» and the models the engine announces; none when it announces none. */
@Composable
private fun ModelField(entry: AgentEntry, writable: Boolean, onChange: (String?) -> Unit) {
    val choices = entry.modelChoices()
    if (choices.isEmpty()) return
    ChoiceField(
        id = entry.id,
        title = stringResource(R.string.agents_model_label),
        agentDefault = stringResource(R.string.agent_model_agents_default),
        choices = choices,
        chosen = entry.chosenModel(),
        writable = writable,
        modifier = Modifier.testTag(AgentsTestTags.MODEL),
        onChange = onChange,
    )
}

/**
 * A row with the chosen value that opens a picker of [choices]: the model and the effort fields. A choice with no
 * value shows [agentDefault]; one no longer offered says so.
 */
@Composable
private fun ChoiceField(
    id: String,
    title: String,
    agentDefault: String,
    choices: List<ModelChoice>,
    chosen: String?,
    writable: Boolean,
    modifier: Modifier,
    onChange: (String?) -> Unit,
) {
    var picking by rememberSaveable(id) { mutableStateOf(false) }
    val label: @Composable (ModelChoice?) -> String = { choice ->
        val name = choice?.option?.displayName ?: choice?.value?.let { value -> choices.mapNotNull { it.option }.modelName(value) } ?: agentDefault
        if (choice?.offered == false) stringResource(R.string.agents_not_offered, name) else name
    }
    val selected = choices.firstOrNull { it.value == chosen }
    ValueRow(title = title, value = label(selected), onClick = { picking = true }, enabled = writable, modifier = modifier)
    if (picking) {
        PickerDialog(
            title = title,
            options = choices,
            selected = selected,
            label = { label(it) },
            onSelect = { it?.let { choice -> if (choice.value != chosen) onChange(choice.value) } },
            onDismiss = { picking = false },
        )
    }
}

/** The effort field: «Agent's default» and the catalogue's levels, by their names. */
@Composable
private fun EffortField(entry: AgentEntry, choices: List<ModelChoice>, writable: Boolean, onChange: (String?) -> Unit) {
    ChoiceField(
        id = entry.id,
        title = stringResource(R.string.agents_effort),
        agentDefault = stringResource(R.string.agent_model_agents_default),
        choices = choices,
        chosen = entry.chosenEffort(),
        writable = writable,
        modifier = Modifier.testTag(AgentsTestTags.EFFORT),
        onChange = onChange,
    )
}

// --- An agent the user added -----------------------------------------------------------------------------

/** Its command and arguments, whole, and «Quitar agente» with its confirmation. */
@Composable
private fun UserAgent(entry: AgentEntry, content: AgentsContent.Ready, viewModel: AgentSettingsViewModel) {
    entry.agent.command?.let { command ->
        Labeled(title = stringResource(R.string.agent_user_command), text = commandLine(command, entry.agent.args.orEmpty()))
    }
    var confirming by rememberSaveable(entry.id) { mutableStateOf(false) }
    val canRemove = content.online
    TextButton(
        onClick = { confirming = true },
        enabled = canRemove,
        modifier = Modifier.padding(horizontal = 8.dp).testTag(AgentsTestTags.REMOVE),
    ) {
        Text(text = stringResource(R.string.agents_remove_action), color = if (canRemove) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
    }
    if (!canRemove) Note(text = stringResource(R.string.agents_remove_unavailable), modifier = Modifier.padding(horizontal = 16.dp))
    if (confirming) {
        ConfirmationDialog(
            title = stringResource(R.string.agent_remove_confirm, entry.agent.name),
            message = stringResource(R.string.agents_remove_detail),
            confirm = stringResource(R.string.agents_remove_button),
            dismiss = stringResource(R.string.cancel),
            onConfirm = {
                confirming = false
                viewModel.removeAgent(entry.id)
            },
            onDismiss = { confirming = false },
        )
    }
}

/** [command] and [args] as one line: an argument with spaces or quotes goes between quotes, as it would be typed. */
internal fun commandLine(command: String, args: List<String>): String =
    (listOf(command) + args).joinToString(" ") { word ->
        if (word.isEmpty() || word.any { it.isWhitespace() || it == '"' || it == '\'' }) {
            if ('"' in word) "'$word'" else "\"$word\""
        } else {
            word
        }
    }

/** «Añadir agente»: a name and a command line; the engine's refusal under the command, the form kept as written. */
@Composable
private fun AddAgentDialog(form: AddAgentForm, engine: String, onAdd: (String, String) -> Unit, onDismiss: () -> Unit) {
    var name by rememberSaveable { mutableStateOf("") }
    var line by rememberSaveable { mutableStateOf("") }
    val canSend = !form.sending && addAgentParams(name, line) != null
    val refusal = form.problem?.let { LocalResources.current.problemText(it) }
    AlertDialog(
        onDismissRequest = { if (!form.sending) onDismiss() },
        title = { Text(if (refusal == null) stringResource(R.string.agents_add_in_engine, engine) else stringResource(R.string.agents_check_failed)) },
        text = {
            Column(modifier = Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (form.sending) {
                    CircularProgressIndicator(Modifier.size(24.dp))
                    Text(stringResource(R.string.agents_checking_command))
                    return@Column
                }
                Text(text = stringResource(R.string.agents_add_intro), style = MaterialTheme.typography.bodyMedium)
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = { Text(text = stringResource(R.string.agents_add_agent_name)) },
                    placeholder = { Text(text = stringResource(R.string.agents_add_name_placeholder)) },
                    enabled = !form.sending,
                    modifier = Modifier.fillMaxWidth().testTag(AgentsTestTags.ADD_NAME),
                )
                OutlinedTextField(
                    value = line,
                    onValueChange = { line = it },
                    label = { Text(text = stringResource(R.string.agents_add_agent_command)) },
                    placeholder = { Text(text = stringResource(R.string.agents_add_command_placeholder)) },
                    enabled = !form.sending,
                    isError = refusal != null,
                    supportingText = { Text(text = refusal ?: stringResource(R.string.agents_add_command_hint)) },
                    modifier = Modifier.fillMaxWidth().testTag(AgentsTestTags.ADD_COMMAND),
                )
            }
        },
        confirmButton = {
            TextButton(onClick = { onAdd(name, line) }, enabled = canSend, modifier = Modifier.testTag(AgentsTestTags.ADD_CONFIRM)) {
                Text(text = stringResource(if (refusal == null) R.string.agents_add_agent_confirm else R.string.retry))
            }
        },
        dismissButton = { TextButton(onClick = onDismiss, enabled = !form.sending) { Text(text = stringResource(R.string.cancel)) } },
    )
}

// --- Common values ---------------------------------------------------------------------------------------

/** «Por defecto» (the agents of new sessions and of plans) and co-authorship. */
@Composable
private fun CommonSettings(content: AgentsContent.Ready, viewModel: AgentSettingsViewModel, koe: @Composable () -> Unit) {
    val writable = content.online
    SettingsGroup(stringResource(R.string.agents_defaults_section), Icons.Filled.Star) {
        DefaultAgentField(
            title = stringResource(R.string.agents_session_agent),
            hint = stringResource(R.string.agents_session_hint),
            choices = content.sessionChoices,
            chosen = content.settings.sessionAgent,
            writable = writable,
            tag = AgentsTestTags.SESSION_AGENT,
        ) { viewModel.change(CommonChange.SessionAgent(it)) }
        DefaultAgentField(
            title = stringResource(R.string.agents_plan_agent),
            hint = stringResource(R.string.agents_plan_hint),
            choices = content.planChoices,
            chosen = content.settings.planAgent,
            writable = writable,
            tag = AgentsTestTags.PLAN_AGENT,
        ) { viewModel.change(CommonChange.PlanAgent(it)) }
        koe()
    }

    SettingsGroup(stringResource(R.string.agents_co_authorship), Icons.Filled.Groups) {
        SwitchRow(
            title = stringResource(R.string.agents_co_authorship_toggle),
            checked = content.settings.coAuthorship,
            onChanged = { viewModel.change(CommonChange.CoAuthorship(it)) },
            description = stringResource(R.string.agents_co_authorship_footer),
            enabled = writable,
            modifier = Modifier.testTag(AgentsTestTags.CO_AUTHORSHIP),
        )
    }
}

/** A default agent: its value; a choice only when there is more than one agent to choose. */
@Composable
private fun DefaultAgentField(
    title: String,
    hint: String,
    choices: List<AgentEntry>,
    chosen: String,
    writable: Boolean,
    tag: String,
    onChange: (String) -> Unit,
) {
    var picking by rememberSaveable(tag) { mutableStateOf(false) }
    val name = choices.firstOrNull { it.id == chosen }?.agent?.name ?: chosen
    ValueRow(
        title = title,
        value = name,
        detail = hint,
        onClick = if (choices.size > 1) ({ picking = true }) else null,
        enabled = writable,
        modifier = Modifier.testTag(tag),
    )
    if (picking) {
        PickerDialog(
            title = title,
            options = choices.map { it.id },
            selected = chosen,
            label = { id -> choices.firstOrNull { it.id == id }?.agent?.name ?: id },
            onSelect = { if (it != chosen) onChange(it) },
            onDismiss = { picking = false },
        )
    }
}

// --- Parts -----------------------------------------------------------------------------------------------

/** A text with its label above it (limitations, last error, a command), read whole. */
@Composable
private fun Labeled(title: String, text: String, error: Boolean = false) {
    Column(modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp).semantics(mergeDescendants = true) {}) {
        Text(text = title, style = MaterialTheme.typography.labelLarge)
        Text(
            text = text,
            style = MaterialTheme.typography.bodyMedium,
            color = if (error) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun Note(text: String, modifier: Modifier = Modifier) {
    Text(text = text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = modifier)
}
