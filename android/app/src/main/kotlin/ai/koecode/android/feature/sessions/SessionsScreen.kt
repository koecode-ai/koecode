// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import ai.koecode.android.appGraph
import android.content.ActivityNotFoundException
import android.content.Intent
import android.net.Uri
import androidx.compose.ui.platform.LocalContext
import ai.koecode.android.common.key
import ai.koecode.android.common.problem
import ai.koecode.android.common.refusal
import ai.koecode.android.feature.common.*
import ai.koecode.android.feature.common.problemText
import ai.koecode.android.feature.common.rememberProblemSnackbar
import ai.koecode.android.settings.SessionListFilter
import ai.koecode.android.text.engineTextRenderer
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.state.ActionResult
import ai.koecode.state.SessionRef
import ai.koecode.testtags.HomeTestTags
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.ui.ConfirmationDialog
import ai.koecode.ui.EmptyListItem
import ai.koecode.ui.EmptyState
import ai.koecode.ui.KoeFox
import ai.koecode.ui.RadioList
import ai.koecode.ui.StatusDot
import ai.koecode.ui.theme.KcScaffold
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.FlashOff
import androidx.compose.material.icons.filled.Folder
import androidx.compose.material.icons.filled.Inbox
import androidx.compose.material.icons.filled.Info
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExposedDropdownMenuAnchorType
import androidx.compose.material3.ExposedDropdownMenuBox
import androidx.compose.material3.ExposedDropdownMenuDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.launch

/** [ref]'s card wherever the list shows it (a project, «Activas», the sessions outside any project). */
fun SessionsTestTags.session(ref: SessionRef) = session(ref.key)

/** [ref]'s card with its menu (a long press opens it). */
fun SessionsTestTags.actions(ref: SessionRef) = actions(ref.key)

/** The item of [action] in a session's menu. */
fun SessionsTestTags.action(action: SessionAction) = this.action(action.name.lowercase())

/**
 * The session list, as the iPhone's (SessionListView.swift): every engine's together, with a strip of engines
 * above the general lists to filter them to one (and a card explaining the one filtered to when it is not
 * connected), three views chosen by the icons on the left of the bar (the projects,
 * the running sessions by project, «Te necesitan»), a project opened as a second level with its open plans and
 * its sessions, and Koe in its band at the foot. With no engine paired yet, Koe (the pixel fox) and the way to
 * pair one.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SessionsScreen(
    viewModel: SessionsViewModel,
    /** Opens a chat, with the project open in the list or «Te necesitan» as its view: what its pager swipes through. */
    onOpen: (ref: SessionRef, projectId: String?, fromInbox: Boolean) -> Unit,
    onPair: () -> Unit,
    onRepair: (String) -> Unit,
    onSettings: () -> Unit,
    /** Opens the engine's page in Settings: «Detalles del motor» of the card of an engine without connection. */
    onEngineDetails: (engineId: String) -> Unit,
    onProcesses: (engineId: String, projectId: String) -> Unit,
    onKnowledge: (engineId: String, projectId: String) -> Unit,
    /** Opens a plan's view, from its card. */
    onPlan: (engineId: String, projectId: String, planId: String) -> Unit = { _, _, _ -> },
    /** Opens «What Koe did» of the engine. */
    onKoeLog: (engineId: String) -> Unit = {},
    /** Opens Settings › Agentes of the engine: «Más agentes…» of «Nueva sesión». */
    onAgentSettings: (engineId: String) -> Unit = {},
    /** The session open next to the list, with two panes: its row is marked. */
    selected: SessionRef? = null,
    /**
     * Whether Back closes the project open (true when the list is the screen). Beside a session, Back goes
     * through the right pane first: its callback would come after the pane's, and win.
     */
    backClosesProject: Boolean = true,
    snackbar: SnackbarHostState = rememberProblemSnackbar(viewModel),
) {
    val model by viewModel.model.collectAsStateWithLifecycle()
    val filter by viewModel.filter.collectAsStateWithLifecycle()
    val openProjectId by viewModel.openProject.collectAsStateWithLifecycle()
    val images by viewModel.images.collectAsStateWithLifecycle()
    var creating by rememberSaveable { mutableStateOf(false) }
    var deleting by remember { mutableStateOf<SessionRow?>(null) }
    // A project removed while open goes back to the first level.
    val project = openProjectId?.let(model::project)

    // The chats of the sessions on screen come live: the last message of each row.
    val visible = model.visible
    LaunchedEffect(visible) { viewModel.watch(visible) }
    // As on the iPhone: the swipe goes through the project open, or the inbox when it is the view shown.
    val open: (SessionRef) -> Unit = { ref -> onOpen(ref, project?.projectId, project == null && filter == SessionListFilter.Inbox) }
    val opener by rememberUpdatedState(open)
    LaunchedEffect(viewModel) { viewModel.created.collect { opener(it) } }
    BackHandler(enabled = project != null && backClosesProject) { viewModel.openProject(null) }

    val onAction: (SessionRow, SessionAction) -> Unit = { row, action ->
        if (action == SessionAction.Delete) deleting = row else viewModel.perform(row.ref, action)
    }

    CompositionLocalProvider(LocalProjectImages provides images) {
        KcScaffold(
            topBar = {
                CenterAlignedTopAppBar(
                    colors = TopAppBarDefaults.topAppBarColors(containerColor = Color.Transparent, scrolledContainerColor = Color.Transparent),
                    navigationIcon = {
                        when {
                            project != null -> IconButton(onClick = { viewModel.openProject(null) }, modifier = Modifier.testTag(SessionsTestTags.PROJECT_BACK)) {
                                Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = stringResource(R.string.back))
                            }
                            !model.noEngines -> SessionListFilterSelector(filter, viewModel::selectFilter, modifier = Modifier.padding(start = 12.dp), waitingCount = model.waiting.count)
                        }
                    },
                    title = {
                        Text(text = project?.name ?: stringResource(R.string.sessions), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    },
                    actions = {
                        if (project != null) {
                            val engineId = project.engineId
                            // Inside a project, its processes and its context, as the iPhone's ▶ and ⓘ.
                            if (project.online) {
                                ProcessesButton(project.processes, onClick = { onProcesses(engineId, project.projectId) })
                                IconButton(onClick = { onKnowledge(engineId, project.projectId) }) {
                                    Icon(Icons.Filled.Info, contentDescription = stringResource(R.string.project_context))
                                }
                            }
                        } else {
                            if (model.showsNewSession) {
                                IconButton(onClick = {
                                    creating = true
                                }, modifier = Modifier.testTag(SessionsTestTags.NEW_SESSION)) {
                                    Icon(Icons.Filled.Add, contentDescription = stringResource(R.string.new_session))
                                }
                            }
                            IconButton(onClick = onSettings) {
                                Icon(Icons.Filled.Settings, contentDescription = stringResource(R.string.settings))
                            }
                        }
                    },
                )
            },
            snackbarHost = { SnackbarHost(snackbar) },
        ) { padding ->
            if (model.noEngines) {
                EmptyState(
                    message = stringResource(R.string.sessions_empty_message),
                    modifier = Modifier.padding(padding).testTag(SessionsTestTags.EMPTY),
                    image = { KoeFox() },
                    action = {
                        Button(onClick = onPair, modifier = Modifier.testTag(SessionsTestTags.PAIR)) {
                            Text(text = stringResource(R.string.pairing))
                        }
                    },
                )
            } else {
                Column(modifier = Modifier.fillMaxSize().padding(padding)) {
                    // The engines above the general lists, never inside a project (all of it is one engine's).
                    if (project == null && model.showsEngineStrip) {
                        EngineStrip(model, onAll = { viewModel.showEngines() }, onEngine = viewModel::toggleEngineFilter)
                    }
                    val headers = model.offlineHeaders.filter { project == null || project.engineId == it.engineId }
                    if (project == null && headers.isEmpty()) StoreUpdateRow()
                    val inline = project == null && model.showsInlineNotice
                    if (headers.isNotEmpty()) {
                        val limit = if (inline) Modifier.weight(1f) else Modifier.heightIn(max = 144.dp)
                        Column(limit.verticalScroll(rememberScrollState())) {
                            headers.forEach { notice ->
                                EngineHeader(notice, inline, viewModel::retry, onRepair, onEngineDetails)
                            }
                        }
                    }
                    if (!inline) {
                        // Pulled down, as the iPhone's: the engines not connected try now, the others send their lists again.
                        val refreshing by viewModel.refreshing.collectAsStateWithLifecycle()
                        PullToRefreshBox(
                            isRefreshing = refreshing,
                            onRefresh = viewModel::refresh,
                            modifier = Modifier.weight(1f).testTag(SessionsTestTags.REFRESH),
                        ) {
                            SessionListBody(
                                model, filter, project, open, onAction, viewModel::openProject, selected,
                                InboxCallbacks { target ->
                                    when (target) {
                                        is WaitingTarget.Escalation -> viewModel.openDecision(target.item)
                                        is WaitingTarget.Session -> open(target.ref)
                                        is WaitingTarget.Plan -> onPlan(target.engineId, target.projectId, target.planId)
                                        WaitingTarget.Nothing -> Unit
                                    }
                                },
                                onPlan = { card, plan -> onPlan(card.engineId, card.projectId, plan.id) },
                            )
                        }
                    }
                    // Koe at the foot, outside projects and views and whatever the engine filter (as on the iPhone and the Mac).
                    model.engines.forEach { engine ->
                        val band = model.koe.firstOrNull { it.koe.ref.engineId == engine.engineId }
                        KoeBand(
                            engineId = engine.engineId,
                            engineName = engine.name.takeIf { model.showsEngineStrip },
                            koe = band?.koe,
                            onOpen = { viewModel.openKoe(engine.engineId) },
                            onLog = if (band != null) ({ onKoeLog(engine.engineId) }) else null,
                            paused = band?.paused,
                            onPause = { paused -> viewModel.setKoePaused(engine.engineId, paused) },
                        )
                    }
                }
            }
        }
    }

    // The item open, until the engine closes it or the user leaves it.
    val decision by viewModel.openDecision.collectAsStateWithLifecycle()
    decision?.let { item ->
        DecisionDetailSheet(
            item = item,
            onAnswer = { option, text -> viewModel.answer(item, option, text) },
            onGoToSession = {
                viewModel.openDecision(null)
                item.session?.let(open)
            },
            onDismiss = { viewModel.openDecision(null) },
        )
    }

    // An engine that drops while the dialog is open stays in it, explained; only one unpaired leaves it.
    if (creating && model.createTargets.isNotEmpty()) {
        CreateSessionDialog(
            targets = model.createTargets,
            initialEngine = model.newSessionEngine,
            onRetry = viewModel::retry,
            onDetails = { creating = false; onEngineDetails(it) },
            onPairAgain = {
                creating = false
                onRepair(it)
            },
            onAgents = viewModel::loadAgents,
            onCreate = { engineId, projectId, name, agent, subfolder ->
                creating = false
                viewModel.create(engineId, projectId, name, agent, subfolder)
            },
            // The dialog stays while the engine makes the project, and when it refuses.
            onCreateInNewProject = { engineId, project, name, agent, subfolder ->
                viewModel.createInNewProject(engineId, project, name, agent, subfolder).also { if (it is ActionResult.Done) creating = false }
            },
            // Inside a project, its root.
            startFolder = { engineId ->
                model.createTargets.firstOrNull { it.engineId == engineId && engineId == project?.engineId }
                    ?.projects?.firstOrNull { it.projectId == project?.projectId }?.root.orEmpty()
            },
            onMoreAgents = { engineId ->
                creating = false
                onAgentSettings(engineId)
            },
            onDismiss = { creating = false },
        )
    }
    val koeFailure by viewModel.koeFailure.collectAsStateWithLifecycle()
    koeFailure?.let { reason ->
        AlertDialog(
            onDismissRequest = viewModel::dismissKoeFailure,
            title = { Text(text = stringResource(R.string.home_ask_koe_failed)) },
            text = { Text(text = stringResource(reason)) },
            confirmButton = { TextButton(onClick = viewModel::dismissKoeFailure) { Text(text = stringResource(R.string.ok)) } },
            modifier = Modifier.testTag(HomeTestTags.ASK_KOE_FAILED),
        )
    }
    deleting?.let { row ->
        ConfirmationDialog(
            title = stringResource(R.string.delete_session),
            message = stringResource(R.string.delete_session_confirm_named, row.name),
            confirm = stringResource(R.string.delete),
            dismiss = stringResource(R.string.cancel),
            onConfirm = {
                deleting = null
                viewModel.perform(row.ref, SessionAction.Delete)
            },
            onDismiss = { deleting = null },
        )
    }
}

/** What the top of «Te necesitan» does: an item opened. */
private class InboxCallbacks(val onWaiting: (WaitingTarget) -> Unit)

/** What the list shows under the bar: the project open, or the view chosen. */
@Composable
private fun SessionListBody(
    model: SessionListModel,
    filter: SessionListFilter,
    project: ProjectCard?,
    onOpen: (SessionRef) -> Unit,
    onAction: (SessionRow, SessionAction) -> Unit,
    onProject: (ProjectKey?) -> Unit,
    selected: SessionRef?,
    inbox: InboxCallbacks,
    onPlan: (ProjectCard, PlanCard) -> Unit,
) {
    // Nothing to pick: what the engines have said decides, whatever the view, as the iPhone's.
    val placeholder = if (project == null) model.placeholder else NoSessionPlaceholder.PickSession
    when {
        placeholder == NoSessionPlaceholder.Loading -> Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
        // Nothing to open yet but Koe: the home.
        placeholder == NoSessionPlaceholder.Home -> EmptyState(
            title = stringResource(R.string.welcome_empty),
            message = stringResource(R.string.welcome_empty_hint),
            image = { KoeFox(size = 84.dp) },
            modifier = Modifier.testTag(HomeTestTags.SCREEN),
        )
        project == null && model.isEmpty -> EmptyListItem(rememberVectorPainter(Icons.Filled.Inbox), stringResource(R.string.no_sessions))
        else -> LazyColumn(
            modifier = Modifier.fillMaxSize().testTag(SessionsTestTags.LIST),
            contentPadding = PaddingValues(top = 4.dp, bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            val session: LazyListScope.(List<SessionRow>) -> Unit = { rows ->
                items(rows, key = { "session/${it.ref.key}" }) { row ->
                    SessionCardRow(row, onOpen = { onOpen(row.ref) }, onAction = onAction, modifier = Modifier.testTag(SessionsTestTags.session(row.ref)), selected = row.ref == selected)
                }
            }
            when {
                project != null -> {
                    // What is worth seeing at a glance: its open plans, then its sessions, the main one first.
                    items(project.openPlans, key = { "plan/${it.number}" }) {
                        PlanCardRow(it, onOpen = { onPlan(project, it) }, modifier = Modifier.testTag(SessionsTestTags.plan(it.number)))
                    }
                    if (project.sessions.isEmpty()) {
                        item(key = "no_sessions") { EmptyListItem(rememberVectorPainter(Icons.Filled.Inbox), stringResource(R.string.no_sessions)) }
                    } else {
                        session(project.sessions)
                    }
                }
                filter == SessionListFilter.Active -> if (model.noneRunning) {
                    item(key = "none_running") { EmptyListItem(rememberVectorPainter(Icons.Filled.FlashOff), stringResource(R.string.no_active_sessions)) }
                } else {
                    model.projects.filter { it.running.isNotEmpty() }.forEach { card ->
                        item(key = "active/${card.engineId}/${card.projectId}") { ActiveProjectHeader(card, onOpen = { onProject(card.key) }) }
                        session(card.running)
                    }
                    session(model.looseRunning)
                }
                filter == SessionListFilter.Inbox -> {
                    // The engines' list as it is, newest first: the app adds and removes nothing.
                    if (model.waiting.items.isEmpty()) {
                        item(key = "waiting_empty") { EmptyListItem(rememberVectorPainter(Icons.Filled.Inbox), stringResource(R.string.waiting_empty_title)) }
                    } else {
                        item(key = "waiting_header") { Spacer(Modifier.size(0.dp).testTag(SessionsTestTags.WAITING)) }
                        items(model.waiting.items, key = { "waiting/${it.engineId}/${it.id}" }) { item ->
                            WaitingRowCard(item, onOpen = { inbox.onWaiting(item.target) }, modifier = Modifier.testTag(SessionsTestTags.waiting(item.engineId, item.id)))
                        }
                    }
                }
                else -> {
                    items(model.projects, key = { "project/${it.engineId}/${it.projectId}" }) { card ->
                        ProjectCardRow(card, onOpen = { onProject(card.key) })
                    }
                    session(model.loose)
                }
            }
        }
    }
}

@Composable
private fun EngineHeader(
    notice: EngineNotice,
    empty: Boolean,
    retry: (String) -> Unit,
    pair: (String) -> Unit,
    details: (String) -> Unit,
) {
    val modifier = Modifier.padding(horizontal = 16.dp).testTag(SessionsTestTags.engine(notice.engineId))
    if (empty) {
        Column(modifier) {
            Text(notice.name, style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(vertical = 8.dp))
            Card { Box(Modifier.padding(16.dp)) { NoticeContent(notice, retry, pair, details) } }
        }
    } else {
        NoticeAnchor(notice, retry, pair, details) { trigger ->
            Row(modifier.then(trigger).heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                when {
                    notice.disconnected -> StatusDot(ai.koecode.ui.theme.SystemColor.Gray.current)
                    notice.icon == null -> AttemptArc(Modifier.size(16.dp))
                    else -> StatusDot(ai.koecode.ui.theme.SystemColor.Red.current)
                }
                Text(notice.name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

// --- New session -------------------------------------------------------------------------------------

/**
 * «Nueva sesión», as the Mac's and desktop's: the engine first (when more than one is paired, each with its state's
 * dot; it starts on [initialEngine] and never changes alone), the name (optional), the agent (a drop-down of the
 * engine's catalogue, when it has one: only the installed ones, starting on the agent of the folder's project or, without
 * one, on the engine's default agent of sessions, with «Más agentes…» to Settings › Agentes)
 * and the folder, which decides the project: the innermost one whose root holds it, named under it ([FolderPlace]).
 * No type, permission mode or model: new sessions are agent sessions with the agent's defaults. The engine keeps
 * sessions per project, so a folder in none offers «Nuevo proyecto…» with it, which only drafts the project: back here
 * everything is as it was, in that project, pending, and «Crear» makes the project with this session as its main one
 * (`project.create`), the form waiting meanwhile and saying why when the engine refuses. On an engine not connected
 * there is nothing to choose: it says why, with its action (as the card above its list), and «Crear» is off until it
 * connects.
 */
@Composable
internal fun CreateSessionDialog(
    targets: List<CreateTarget>,
    onAgents: (engineId: String) -> Unit,
    onCreate: (engineId: String, projectId: String, name: String, agent: String?, subfolder: String) -> Unit,
    /** «Crear» in the project «Nuevo proyecto…» drafted: the project with this session as its main one; refused, why. */
    onCreateInNewProject: suspend (
        engineId: String,
        project: NewProjectDraft,
        name: String,
        agent: String?,
        subfolder: String,
    ) -> ActionResult<SessionRef>,
    onMoreAgents: (engineId: String) -> Unit,
    onDismiss: () -> Unit,
    /** The folder the form starts with on an engine: the root of the project open in the list, if any. */
    startFolder: (engineId: String) -> String = { "" },
    /** The engine it starts on ([SessionListModel.newSessionEngine]); the first target without it. */
    initialEngine: String? = null,
    onRetry: (engineId: String) -> Unit = {},
    onPairAgain: (String) -> Unit = {},
    onDetails: (String) -> Unit = {},
) {
    var engineId by rememberSaveable { mutableStateOf(initialEngine ?: targets.first().engineId) }
    val target = targets.firstOrNull { it.engineId == engineId } ?: targets.first()
    var folder by rememberSaveable(target.engineId) { mutableStateOf(startFolder(target.engineId)) }
    var name by rememberSaveable { mutableStateOf("") }
    // The one chosen by hand, if any. Kept across engines: another engine's catalogue keeps it when it lists it, else the
    // form shows the one that engine starts on.
    var agent by rememberSaveable { mutableStateOf<String?>(null) }
    // The project «Nuevo proyecto…» drafted from this form on this engine, not on it yet: «Crear» makes it with the session.
    var pendingName by rememberSaveable(target.engineId) { mutableStateOf<String?>(null) }
    var pendingRoot by rememberSaveable(target.engineId) { mutableStateOf<String?>(null) }
    val pending = pendingName?.let { projectName -> pendingRoot?.let { NewProjectDraft(projectName, it) } }
    // «Nuevo proyecto…» on top of this form, which keeps all it holds meanwhile.
    var newProject by rememberSaveable { mutableStateOf(false) }
    // «Crear» in the pending project, until the engine answers; and why it refused.
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ActionResult<*>?>(null) }
    val scope = rememberCoroutineScope()
    val place = FolderPlace.of(target.projects + listOfNotNull(pending?.choice()), folder)
    val agents = target.agentsAt(place, agent)
    val pick = AgentPick.of(agents, agent)
    // Its catalogue once it is connected: on opening, or when it connects with the dialog open.
    LaunchedEffect(target.engineId, target.offline) { if (!target.offline) onAgents(target.engineId) }

    if (newProject && !target.offline) {
        NewProjectDialog(
            target = target,
            folder = folder,
            onContinue = { draft ->
                pendingName = draft.name
                pendingRoot = draft.folder
                folder = draft.folder
                failure = null
                newProject = false
            },
            onBack = { newProject = false },
        )
        return
    }

    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text(text = stringResource(R.string.create_session)) },
        text = {
            Column(modifier = Modifier.verticalScroll(rememberScrollState())) {
                if (targets.size > 1) EngineGroup(targets, selected = target.engineId, onSelect = { engineId = it })
                if (target.offline) {
                    OfflineTarget(target, otherEngines = targets.size > 1, onRetry, onPairAgain, onDetails)
                    return@Column
                }
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = { Text(text = stringResource(R.string.session_name)) },
                    placeholder = { Text(text = stringResource(R.string.create_session_name_hint)) },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                )
                AgentGroup(agents, agent, onSelect = { agent = it })
                // The agents not installed, with how to install them, are in Settings › Agentes.
                if (target.agents is AgentOptions.Catalog) {
                    TextButton(onClick = { onMoreAgents(target.engineId) }, modifier = Modifier.testTag(SessionsTestTags.MORE_AGENTS)) {
                        Text(text = stringResource(R.string.new_session_more_agents))
                    }
                }
                FolderField(
                    target,
                    folder,
                    place,
                    onFolder = {
                        folder = it
                        failure = null
                    },
                    onNewProject = { newProject = true },
                )
                // What the engine said when it did not make the pending project with this session.
                failure?.let { projectFailureText(it) }?.let {
                    Text(
                        text = it,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.error,
                        modifier = Modifier.padding(vertical = 4.dp).testTag(SessionsTestTags.PROJECT_PROBLEM),
                    )
                }
            }
        },
        confirmButton = {
            val ready = pick as? AgentPick.Ready
            val inProject = place as? FolderPlace.InProject
            TextButton(
                onClick = {
                    if (ready != null && inProject != null) {
                        if (inProject.project.pending && pending != null) {
                            busy = true
                            failure = null
                            scope.launch {
                                val result = onCreateInNewProject(target.engineId, pending, name, ready.agent, inProject.subfolder)
                                busy = false
                                if (result !is ActionResult.Done) failure = result
                            }
                        } else {
                            onCreate(target.engineId, inProject.project.projectId, name, ready.agent, inProject.subfolder)
                        }
                    }
                },
                enabled = !busy && !target.offline && ready != null && inProject != null,
                modifier = Modifier.testTag(SessionsTestTags.CREATE),
            ) { Text(text = stringResource(R.string.create)) }
        },
        dismissButton = { TextButton(onClick = onDismiss, enabled = !busy) { Text(text = stringResource(R.string.cancel)) } },
    )
}

/** A path of the engine's machine is typed as it is: no corrections, and the keyboard with `/`. */
private val ENGINE_PATH_KEYBOARD = KeyboardOptions(autoCorrectEnabled = false, keyboardType = KeyboardType.Uri)

/**
 * The folder of «Nueva sesión», written whole (the engine's machine is not this device's): the project roots that
 * complete it, then where it is: «En el proyecto «X»», or in none, with «Nuevo proyecto…» when the engine can make one.
 */
@Composable
private fun FolderField(target: CreateTarget, folder: String, place: FolderPlace, onFolder: (String) -> Unit, onNewProject: () -> Unit) {
    OutlinedTextField(
        value = folder,
        onValueChange = onFolder,
        label = { Text(text = stringResource(R.string.new_session_folder)) },
        placeholder = { Text(text = stringResource(R.string.new_session_folder_hint)) },
        supportingText = { Text(text = stringResource(R.string.create_session_folder_note)) },
        isError = place == FolderPlace.NotAbsolute,
        singleLine = true,
        keyboardOptions = ENGINE_PATH_KEYBOARD,
        modifier = Modifier.fillMaxWidth().padding(top = 8.dp).testTag(SessionsTestTags.FOLDER),
    )
    if (place !is FolderPlace.InProject) {
        folderSuggestions(target.projects, folder).forEach { project ->
            ListItem(
                headlineContent = { Text(text = project.name, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                supportingContent = { Text(text = project.root.orEmpty(), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                leadingContent = { Icon(Icons.Filled.Folder, contentDescription = null) },
                // On the dialog's own surface.
                colors = ListItemDefaults.colors(containerColor = Color.Transparent),
                modifier = Modifier
                    .clickable(role = Role.Button) { onFolder(project.root.orEmpty()) }
                    .testTag(SessionsTestTags.folderSuggestion(project.projectId)),
            )
        }
    }
    val note = Modifier.padding(vertical = 4.dp).testTag(SessionsTestTags.FOLDER_PLACE)
    when (place) {
        FolderPlace.Empty, FolderPlace.NotAbsolute -> Unit
        is FolderPlace.InProject -> Text(
            text = stringResource(
                if (place.project.pending) R.string.new_session_in_new_project else R.string.new_session_in_project,
                place.project.name,
            ),
            style = MaterialTheme.typography.bodySmall,
            modifier = note,
        )
        FolderPlace.NoProject -> {
            Text(
                text = stringResource(R.string.new_session_folder_no_project),
                style = MaterialTheme.typography.bodySmall,
                modifier = note,
            )
            TextButton(onClick = onNewProject, modifier = Modifier.testTag(SessionsTestTags.NEW_PROJECT)) {
                Text(text = stringResource(R.string.new_project_ellipsis))
            }
        }
    }
}

/**
 * «Nuevo proyecto» opened from «Nueva sesión» for [folder], which is in no project: named after it, the root editable.
 * It makes nothing on the engine: it goes back with the draft ([onContinue], trimmed), which «Nueva sesión» holds as its
 * pending project until «Crear» makes it with the session.
 */
@Composable
private fun NewProjectDialog(
    target: CreateTarget,
    folder: String,
    onContinue: (NewProjectDraft) -> Unit,
    onBack: () -> Unit,
) {
    val start = remember(folder) { NewProjectDraft.of(folder) }
    var name by rememberSaveable { mutableStateOf(start.name) }
    var root by rememberSaveable { mutableStateOf(start.folder) }
    val draft = NewProjectDraft(name, root)
    val taken = draft.takenBy(target.projects)

    AlertDialog(
        onDismissRequest = onBack,
        title = { Text(text = stringResource(R.string.new_project)) },
        text = {
            Column(modifier = Modifier.verticalScroll(rememberScrollState())) {
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = { Text(text = stringResource(R.string.project_name)) },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth().testTag(SessionsTestTags.PROJECT_NAME),
                )
                OutlinedTextField(
                    value = root,
                    onValueChange = { root = it },
                    label = { Text(text = stringResource(R.string.new_project_folder)) },
                    placeholder = { Text(text = stringResource(R.string.new_session_folder_hint)) },
                    supportingText = { Text(text = stringResource(R.string.create_session_folder_note)) },
                    isError = taken != null || (root.isNotBlank() && !EnginePaths.isAbsolute(root)),
                    singleLine = true,
                    keyboardOptions = ENGINE_PATH_KEYBOARD,
                    modifier = Modifier.fillMaxWidth().padding(top = 8.dp).testTag(SessionsTestTags.PROJECT_FOLDER),
                )
                taken?.let {
                    Text(
                        text = stringResource(R.string.new_project_folder_taken, it.name),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.error,
                        modifier = Modifier.padding(vertical = 4.dp).testTag(SessionsTestTags.PROJECT_PROBLEM),
                    )
                }
                Text(
                    text = stringResource(R.string.new_project_for_session_note),
                    style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.padding(top = 4.dp),
                )
            }
        },
        confirmButton = {
            TextButton(
                onClick = { onContinue(draft.trimmed()) },
                enabled = draft.canCreate(target.projects),
                modifier = Modifier.testTag(SessionsTestTags.CREATE_PROJECT),
            ) { Text(text = stringResource(R.string.new_project_continue)) }
        },
        dismissButton = { TextButton(onClick = onBack) { Text(text = stringResource(R.string.cancel)) } },
    )
}

/** Why the project was not made: a folder the engine did not take without saying why, or what it said. */
@Composable
private fun projectFailureText(result: ActionResult<*>): String? {
    val refusal = result.refusal
    if (refusal?.code == RpcErrorCode.InvalidParams && refusal.detail == null) return stringResource(R.string.new_session_invalid_folder)
    return result.problem?.let { problemText(it) }
}

/**
 * The agent picker: a drop-down field that shows the agent chosen, with its icon; it starts on the one the
 * engine says ([AgentOptions.Catalog.starting]). Touched, it lists the installed agents of the catalogue in its order, each with its icon, its name on one line and its status. One that cannot run now (signed out, or the engine
 * says why) is listed but cannot be chosen; when the one chosen stops running, why is said under the field.
 */
@Composable
private fun AgentGroup(options: AgentOptions, chosen: String?, onSelect: (String) -> Unit) {
    when (options) {
        AgentOptions.Loading -> {
            Text(text = stringResource(R.string.agent), style = MaterialTheme.typography.labelLarge, modifier = Modifier.padding(top = 8.dp))
            Text(
                text = stringResource(R.string.create_session_agents_loading),
                style = MaterialTheme.typography.bodyMedium,
                modifier = Modifier.padding(vertical = 8.dp).testTag(SessionsTestTags.AGENTS_LOADING),
            )
        }
        is AgentOptions.Catalog -> {
            val kept = options.kept(chosen)
            // One agent enabled (the owner's rule): no picker, the session runs it.
            if (options.picker && kept != null) AgentField(options.agents, kept, onSelect)
            val blocked = when {
                kept == null || options.agents.none { it.canCreate } -> stringResource(R.string.create_session_agent_none)
                !kept.canCreate -> agentNote(kept)
                else -> null
            }
            blocked?.let {
                Text(
                    text = it,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.padding(vertical = 4.dp).testTag(SessionsTestTags.AGENT_BLOCKED),
                )
            }
        }
    }
}

/** «Agente»: the field with the agent [kept] (its icon and name) and the menu of [agents] it opens. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AgentField(agents: List<AgentChoice>, kept: AgentChoice, onSelect: (String) -> Unit) {
    var open by rememberSaveable { mutableStateOf(false) }
    ExposedDropdownMenuBox(expanded = open, onExpandedChange = { open = it }, modifier = Modifier.padding(top = 8.dp)) {
        OutlinedTextField(
            value = kept.name,
            onValueChange = {},
            readOnly = true,
            singleLine = true,
            label = { Text(text = stringResource(R.string.agent)) },
            leadingIcon = { AgentIconView(kept.icon) },
            trailingIcon = { ExposedDropdownMenuDefaults.TrailingIcon(expanded = open) },
            supportingText = agentStatusText(kept.status)?.let { mark -> { Text(text = mark) } },
            isError = !kept.canCreate,
            modifier = Modifier
                .fillMaxWidth()
                .menuAnchor(ExposedDropdownMenuAnchorType.PrimaryNotEditable)
                .testTag(SessionsTestTags.AGENT),
        )
        ExposedDropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            agents.forEach { agent ->
                AgentMenuItem(agent, selected = agent.id == kept.id) {
                    open = false
                    onSelect(agent.id)
                }
            }
        }
    }
}

/** An agent of the menu: its icon, its name and, when it cannot run, its status; TalkBack reads them as one item. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AgentMenuItem(agent: AgentChoice, selected: Boolean, onClick: () -> Unit) {
    val status = agentStatusText(agent.status)
    DropdownMenuItem(
        text = {
            Column {
                Text(text = agent.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                status?.let { Text(text = it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error) }
            }
        },
        leadingIcon = { AgentIconView(agent.icon) },
        trailingIcon = if (selected) {
            { Icon(Icons.Filled.Check, contentDescription = null) }
        } else {
            null
        },
        enabled = agent.canCreate,
        onClick = onClick,
        contentPadding = ExposedDropdownMenuDefaults.ItemContentPadding,
        modifier = Modifier
            .semantics { this.selected = selected }
            .testTag(SessionsTestTags.agent(agent.id)),
    )
}

/** The status mark of an agent that cannot run, or null for an available one (no mark). */
@Composable
internal fun agentStatusText(status: AgentStatus): String? = when (status) {
    AgentStatus.Available -> null
    AgentStatus.NotInstalled -> stringResource(R.string.agent_state_not_installed)
    AgentStatus.Unavailable -> stringResource(R.string.agent_state_unavailable)
    AgentStatus.SignedOut -> stringResource(R.string.agent_state_signed_out)
}

/** Why [agent] cannot start a session, and what to do: install it, sign in, or the engine's own reason. */
@Composable
internal fun agentNote(agent: AgentChoice): String = when (agent.status) {
    AgentStatus.NotInstalled -> stringResource(R.string.agent_not_installed_note, agent.name)
    AgentStatus.SignedOut -> stringResource(R.string.agent_signed_out_note, agent.name)
    else -> agent.reason?.let { engineTextRenderer().render(it) } ?: stringResource(R.string.agent_unavailable_note, agent.name)
}

/** «Motor» of «Nueva sesión»: every engine it lists, each with its state's dot (said in words to TalkBack). */
@Composable
private fun EngineGroup(targets: List<CreateTarget>, selected: String, onSelect: (String) -> Unit) {
    Text(text = stringResource(R.string.agents_engine), style = MaterialTheme.typography.labelLarge, modifier = Modifier.padding(top = 8.dp))
    val names = targets.associate { it.engineId to it.engineName }
    val statuses = targets.associate { it.engineId to it }
    RadioList(
        options = targets.map { it.engineId },
        selected = selected,
        onSelect = onSelect,
        label = { names.getValue(it) },
        // On the dialog's own surface.
        colors = ListItemDefaults.colors(containerColor = Color.Transparent),
        trailing = { id ->
            val engine = statuses.getValue(id)
            val description = engine.explanation?.label() ?: stringResource(R.string.connected)
            NoticeMark(engine.notice, modifier = Modifier.semantics { contentDescription = description }.testTag(SessionsTestTags.createEngine(id)))
        },
    )
}

/**
 * «Nueva sesión» on an engine not connected: why and what to do, its action (the card's, [CreateTarget.explanation]),
 * and a note that nothing can be chosen there, which with [otherEngines] adds to retry or choose another.
 */
@Composable
private fun OfflineTarget(
    target: CreateTarget,
    otherEngines: Boolean,
    onRetry: (String) -> Unit,
    onPairAgain: (String) -> Unit,
    onDetails: (String) -> Unit,
) {
    val explanation = target.explanation
    Column(
        modifier = Modifier.fillMaxWidth().padding(top = 8.dp).testTag(SessionsTestTags.CREATE_OFFLINE),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        explanation?.let {
            NoticeContent(it, onRetry, onPairAgain, onDetails, actionTag = SessionsTestTags.CREATE_OFFLINE_ACTION)
        }
        Text(
            text = stringResource(if (otherEngines) R.string.new_session_engine_offline_other else R.string.new_session_engine_offline),
            style = MaterialTheme.typography.bodySmall,
            modifier = Modifier.testTag(SessionsTestTags.CREATE_OFFLINE_NOTE),
        )

    }
}

@Composable
private fun StoreUpdateRow() {
    val context = LocalContext.current
    val update = context.appGraph.storeUpdate
    val pending by update.pending.collectAsStateWithLifecycle()
    val version = pending ?: return
    Column(
        Modifier.fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 8.dp)
            .listCard()
            .padding(horizontal = 16.dp, vertical = 10.dp),
    ) {
        Text(stringResource(R.string.store_update), style = MaterialTheme.typography.bodyMedium)
        FlowRow {
            TextButton(onClick = {
                update.acknowledge(version)
                val url = Uri.parse("https://play.google.com/store/apps/details?id=${context.packageName}")
                try {
                    context.startActivity(Intent(Intent.ACTION_VIEW, url))
                } catch (_: ActivityNotFoundException) {
                    // Neither Play nor a browser is installed.
                }
            }) { Text(stringResource(R.string.store_update_open)) }
            TextButton(onClick = { update.acknowledge(version) }) { Text(stringResource(R.string.not_now)) }
        }
    }
}
