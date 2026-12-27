// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.navigation

import ai.koecode.android.feature.mcp.McpModel
import ai.koecode.android.feature.mcp.McpScreen

import ai.koecode.android.AppGraph
import ai.koecode.android.BuildConfig
import ai.koecode.android.common.key
import ai.koecode.android.feature.account.AccountScreen
import ai.koecode.android.feature.account.AccountViewModel
import ai.koecode.android.feature.account.HiddenEnginesDialog
import ai.koecode.android.feature.agents.AgentSettingsViewModel
import ai.koecode.android.feature.agents.AgentsScreen
import ai.koecode.android.feature.chat.AgentTerminals
import ai.koecode.android.feature.chat.ChatActions
import ai.koecode.android.feature.chat.ChatScope
import ai.koecode.android.feature.chat.ChatScreen
import ai.koecode.android.feature.chat.ChatViewModel
import ai.koecode.android.feature.common.ConnectionAnnouncements
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.feature.connection.EngineDetailScreen
import ai.koecode.android.feature.connection.EngineDirectory
import ai.koecode.android.feature.connection.EnginesViewModel
import ai.koecode.android.feature.files.FilesScreen
import ai.koecode.android.feature.files.FilesViewModel
import ai.koecode.android.feature.git.GitScreen
import ai.koecode.android.feature.git.GitViewModel
import ai.koecode.android.feature.guide.GuidePage
import ai.koecode.android.feature.guide.GuidePageScreen
import ai.koecode.android.feature.guide.GuideScreen
import ai.koecode.android.feature.guide.WhatsNewScreen
import ai.koecode.android.feature.knowledge.KnowledgeEditorScreen
import ai.koecode.android.feature.knowledge.KnowledgeEditorViewModel
import ai.koecode.android.feature.knowledge.KnowledgeEntryScreen
import ai.koecode.android.feature.knowledge.KnowledgeEntryViewModel
import ai.koecode.android.feature.knowledge.KnowledgeScreen
import ai.koecode.android.feature.knowledge.KnowledgeViewModel
import ai.koecode.android.feature.koe.KoeLogScreen
import ai.koecode.android.feature.koe.KoeLogViewModel
import ai.koecode.android.feature.koe.KoeSettingsViewModel
import ai.koecode.android.feature.licenses.LicenseTextScreen
import ai.koecode.android.feature.licenses.LicensesScreen
import ai.koecode.android.feature.onboarding.OnboardingDoneScreen
import ai.koecode.android.feature.onboarding.WelcomeScreen
import ai.koecode.android.feature.onboarding.AlertsScreen
import ai.koecode.android.feature.onboarding.WelcomeSummary
import ai.koecode.android.notifications.NotificationPermissionState
import androidx.lifecycle.compose.LifecycleResumeEffect
import ai.koecode.android.feature.pairing.CoordinatorPairer
import ai.koecode.android.feature.pairing.PairingScreen
import ai.koecode.android.feature.pairing.PairingViewModel
import ai.koecode.android.feature.plan.PlanScreen
import ai.koecode.android.feature.plan.PlanViewModel
import ai.koecode.android.feature.processes.ProcessScreen
import ai.koecode.android.feature.processes.ProcessViewModel
import ai.koecode.android.feature.processes.ProcessesScreen
import ai.koecode.android.feature.processes.ProcessesViewModel
import ai.koecode.android.feature.sessions.ConnectingOr
import ai.koecode.android.feature.sessions.LocalProjectImages
import ai.koecode.android.feature.sessions.SessionActions
import ai.koecode.android.feature.sessions.SessionsScreen
import ai.koecode.android.feature.common.rememberProblemSnackbar
import ai.koecode.android.feature.sessions.SessionsViewModel
import ai.koecode.android.feature.settings.AboutScreen
import ai.koecode.android.feature.settings.GeneralScreen
import ai.koecode.android.feature.settings.ConnectionScreen
import ai.koecode.android.feature.settings.NotificationSettingsScreen
import ai.koecode.android.feature.settings.NotificationSwitchesViewModel
import ai.koecode.android.feature.settings.SettingsScreen
import ai.koecode.android.feature.settings.SettingsSideBar
import ai.koecode.android.feature.tasks.TasksScreen
import ai.koecode.android.feature.tasks.TasksViewModel
import ai.koecode.android.feature.terminal.EmulatorScreen
import ai.koecode.android.feature.terminal.ImagePasteProblems
import ai.koecode.android.feature.terminal.RemoteTerminal
import ai.koecode.android.feature.voice.VoiceSettingsScreen
import ai.koecode.android.feature.voice.VoiceSettingsViewModel
import ai.koecode.android.feature.voice.VoiceTestScreen
import ai.koecode.android.feature.voice.VoiceTestViewModel
import ai.koecode.android.feature.voice.VoiceViewModel
import ai.koecode.android.feature.web.WebViewScreen
import ai.koecode.android.feature.web.rememberSessionPreviews
import ai.koecode.android.notifications.rememberNotificationPermissionRequest
import ai.koecode.android.settings.AppSettings
import ai.koecode.android.settings.AppVersion
import ai.koecode.android.settings.OnboardingStep
import ai.koecode.android.settings.WhatsNew
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.koewire.KnowledgeScope
import ai.koecode.state.SessionRef
import ai.koecode.state.knowledge.KnowledgeScopeRef
import ai.koecode.testtags.PaneTestTags
import android.annotation.SuppressLint
import android.content.res.AssetManager
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.VerticalDivider
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import ai.koecode.android.common.hasMicPermission
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.compose.dropUnlessResumed
import androidx.lifecycle.viewmodel.compose.LocalViewModelStoreOwner
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.navigation.NavBackStackEntry
import androidx.navigation.NavDestination.Companion.hasRoute
import androidx.navigation.NavGraph
import androidx.navigation.NavGraphBuilder
import androidx.navigation.NavHostController
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import androidx.navigation.toRoute
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * The app's screens and how they connect. The session list is the start, or the step of the first run the app
 * stopped at ([OnboardingStep]); [links] (from MainActivity) open pairing or a chat on top of it, so Back returns
 * to the list (a pairing link on a fresh install goes straight to pairing, and the first run goes on after it).
 */
@Composable
fun KoeCodeNavHost(
    graph: AppGraph,
    links: Flow<AppLink>,
    navController: NavHostController = rememberNavController(),
) {
    // Every screen opens once on top: a second tap (or link) to the screen on top does not stack another.
    fun open(route: Any) = navController.navigate(route) { launchSingleTop = true }

    // The first run's next page replaces every screen under it: Back does not go back through it.
    fun replaceAll(route: Any) = navController.navigate(route) {
        popUpTo(navController.graph.id) { inclusive = true }
        launchSingleTop = true
    }

    // Where the app starts: read once, before the first screen (an install from before the first run, with an
    // engine paired, is stored as done, so unpairing every engine later does not bring the welcome back).
    var start by remember { mutableStateOf<OnboardingStep?>(null) }
    // The notes of the versions not seen yet, decided at the same time: before the first run can finish, so a
    // fresh install is told apart from an update.
    var whatsNew by remember { mutableStateOf<List<AppVersion>>(emptyList()) }
    ConnectionAnnouncements(graph.client)
    ImagePasteProblems(graph.agentTerminalInputs.problems)
    val assets = LocalContext.current.assets
    LaunchedEffect(graph) {
        val step = OnboardingStep.resume(graph.settings.onboardingStep.first(), graph.registry.engines.value.isNotEmpty())
        graph.settings.setOnboardingStep(step)
        whatsNew = whatsNewAtLaunch(graph.settings, assets, freshInstall = step != OnboardingStep.Done)
        start = step
    }
    val startStep = start ?: return
    val onboardingStep by graph.settings.onboardingStep.collectAsStateWithLifecycle(initialValue = startStep)
    val onboarding = onboardingStep != OnboardingStep.Done
    val scope = rememberCoroutineScope()
    val sessionPreviews = rememberSessionPreviews(graph.webPages, graph.webPreview)
    fun reach(step: OnboardingStep, route: Any) {
        scope.launch { graph.settings.setOnboardingStep(step) }
        replaceAll(route)
    }



    // Two panes from 840 dp (PaneLayout): the list on the left while a session, or one of its places, is on top.
    // One back stack for both layouts, so a change of width keeps the session open and its draft.
    val paneLayout = rememberUpdatedState(PaneLayout.of(LocalConfiguration.current.screenWidthDp))
    val top by navController.currentBackStackEntryAsState()

    // Where Settings opens, what choosing a section does and where back goes: SettingsStack says it from the back stack
    // as it is now, and the NavHost does it. The system's back is the NavHost's own, the same one entry.
    fun stack() = SettingsStack(navController.routes(), paneLayout.value)
    fun settings(operation: (SettingsStack) -> StackChange) = stack().let { navController.change(it.entries.size, operation(it)) }
    fun push(page: Any) = settings { it.push(page) }
    fun help(section: SettingsSection): () -> Unit = { push(GuidePageRoute(section.guidePage.id)) }
    val back: () -> Unit = { if (stack().isInSettings) settings { it.back() } else navController.popBackStack() }
    val toSection: (SettingsSection) -> Unit = { section -> settings { it.section(section) } }
    val toPairing: () -> Unit = { push(PairingRoute()) }
    val repair: (String) -> Unit = { push(PairingRoute(repairId = it)) }
    val onHost: (String) -> Unit = { id -> push(EngineDetailRoute(id)) }
    val onScreen by graph.visibleSession.ref.collectAsStateWithLifecycle()
    // The topmost chat in the back stack, read again whenever the top changes (every push and pop changes it).
    val chats = remember(top) {
        runCatching { navController.getBackStackEntry<ChatRoute>() }.getOrNull()
            ?.toRoute<ChatRoute>()
            ?.let { route -> listOf(SessionRef(route.engineId, route.sessionId)) }
            .orEmpty()
    }
    val marked = PaneLayout.marked(chats, onScreen)
    val routes = remember(top) { navController.routes() }
    val showsSettings = PaneLayout.showsSettings(paneLayout.value, routes)
    SideEffect { graph.lastSettingsSection.run { value = SettingsStack(routes, paneLayout.value).seen(value) } }
    // The list's model belongs to the activity: the same in the list's own screen and in the left pane.
    val activity = checkNotNull(LocalViewModelStoreOwner.current)
    val sessions = sessionsViewModel(graph, activity)
    // An answer can fail after the user has left the list for a chat.
    val sessionProblems = rememberProblemSnackbar(sessions)
    // With no list yet there is nothing to put beside it: the connection screen takes both panes.
    val connecting by sessions.connecting.collectAsStateWithLifecycle()
    val connects = connecting != null && top?.destination?.hasRoute<SessionsRoute>() == true
    val showsList = !connects && PaneLayout.showsList(paneLayout.value, PaneLayout.SESSION_SIDE.firstOrNull { top?.destination?.hasRoute(it) == true })

    // A link to a session, or one of its places, with the side bar of Settings on screen leaves Settings: the session
    // shows beside the list. On a phone it opens on top, and back returns to Settings.
    fun openLink(route: Any) {
        val leaves = PaneLayout.showsSettings(paneLayout.value, navController.routes()) && route::class in PaneLayout.SESSION_SIDE
        when {
            leaves -> settings { it.select(route) }
            route is ChatRoute && navController.currentDestination?.hasRoute<ChatRoute>() == true -> {
                // SingleTop reuses the previous chat's saved pager position, which can select
                // the old session again. Replace just that entry, keeping the stack below it.
                if (graph.visibleSession.ref.value != SessionRef(route.engineId, route.sessionId)) {
                    navController.navigate(route) { popUpTo<ChatRoute> { inclusive = true } }
                }
            }
            else -> open(route)
        }
    }
    LaunchedEffect(navController, links) {
        links.collect { link ->
            link.follow(
                backToList = { navController.popBackStack<SessionsRoute>(inclusive = false) },
                open = ::openLink,
                openEscalation = sessions::openEscalation,
                openWaiting = sessions::openWaiting,
            )
        }
    }
    // Let the launch link settle before deciding whether the app opened on a session.
    val context = LocalContext.current
    LaunchedEffect(top) {
        val entry = top ?: return@LaunchedEffect
        val launch = graph.voice.launchVoice
        if (!launch.pending) return@LaunchedEffect
        entry.lifecycle.currentStateFlow.first { it == Lifecycle.State.RESUMED }
        if (navController.currentBackStackEntry != entry) return@LaunchedEffect
        val ref = if (entry.destination.hasRoute<ChatRoute>()) chats.firstOrNull() else null
        launch.start(ref, graph.settings.voice, graph.visibleSession.ref, graph.client.state, graph.voice.ui,
            allowed = { entry.lifecycle.currentState == Lifecycle.State.RESUMED && context.hasMicPermission() },
            activate = { graph.voice.mode.activate(it) },
        )
    }

    // A session from the list: its chat on top of the list (with two panes, in place of the one open, or back
    // to it when it is the one marked).
    val openSession: (SessionRef, String?, Boolean) -> Unit = { ref, projectId, fromInbox ->
        when (PaneOpen.of(ref, marked, chatInStack = chats.isNotEmpty())) {
            PaneOpen.BackToChat -> navController.popBackStack<ChatRoute>(inclusive = false)
            PaneOpen.Replace -> navController.navigate(ChatRoute(ref.engineId, ref.sessionId, projectId, fromInbox)) {
                popUpTo<SessionsRoute>()
                launchSingleTop = true
            }
        }
    }
    @Composable
    fun sessionList(selected: SessionRef?, backClosesProject: Boolean = true) = SessionsScreen(
        viewModel = sessions,
        snackbar = sessionProblems,
        onOpen = openSession,
        onPair = toPairing,
        onSettings = { settings { it.open(graph.lastSettingsSection.value) } },
        onRepair = repair,
        onEngineDetails = onHost,
        onProcesses = { engineId, projectId -> open(ProcessesRoute(engineId, projectId)) },
        onKnowledge = { engineId, projectId -> open(KnowledgeRoute(engineId, projectId)) },
        onPlan = { engineId, projectId, planId -> open(PlanRoute(engineId, projectId, planId)) },
        onKoeLog = { engineId -> open(KoeLogRoute(engineId)) },
        onAgentSettings = { engineId -> push(AgentsSettingsRoute(engineId)) },
        selected = selected,
        backClosesProject = backClosesProject,
    )

    @Composable
    fun sessionsRoot() = ConnectingOr(
        connecting = connecting,
        onRetry = sessions::retry,
        onRepair = repair,
        onSettings = { settings { it.open(graph.lastSettingsSection.value) } },
    ) {
        // With two panes the list is on the left already: here, the right pane with no session chosen.
        if (paneLayout.value == PaneLayout.Two) NoSessionPane() else sessionList(null)
    }

    @Composable
    fun phoneSettings() = SettingsScreen(
        hosts = hostsViewModel(graph),
        account = graph.account.account.view,
        onSection = toSection,
        onBack = back,
    )

    val startDestination: Any = when (startStep) {
        OnboardingStep.Welcome -> WelcomeRoute
        OnboardingStep.Pairing -> PairingRoute()
        OnboardingStep.VoiceTest -> VoiceTestRoute(onboarding = true)
        OnboardingStep.Alerts -> OnboardingAlertsRoute
        OnboardingStep.Final -> OnboardingDoneRoute
        OnboardingStep.Done -> SessionsRoute
    }

    Row(modifier = Modifier.fillMaxSize()) {
        if (showsList) {
            Box(modifier = Modifier.width(ListPaneWidth).fillMaxHeight().testTag(PaneTestTags.LIST)) {
                // Back goes through the right pane first; with nothing chosen there, it closes the project.
                sessionList(marked, backClosesProject = top?.destination?.hasRoute<SessionsRoute>() == true)
            }
            VerticalDivider()
        }
        if (showsSettings) {
            Box(modifier = Modifier.width(ListPaneWidth).fillMaxHeight().testTag(PaneTestTags.SETTINGS)) {
                SettingsSideBar(
                    selected = SettingsStack(routes, paneLayout.value).section,
                    account = graph.account.account.view,
                    onSection = toSection,
                )
            }
            VerticalDivider()
        }
        Box(modifier = Modifier.weight(1f).fillMaxHeight().testTag(PaneTestTags.DETAIL)) {
            NavHost(navController = navController, startDestination = startDestination) {
                form<WelcomeRoute> {
                    WelcomeScreen(onStart = {
                        scope.launch { graph.settings.setOnboardingStep(OnboardingStep.Pairing) }
                        open(PairingRoute())
                    })
                }
                form<OnboardingAlertsRoute> {
                    val request = rememberNotificationPermissionRequest(graph.notificationPermission) {
                        reach(OnboardingStep.Final, OnboardingDoneRoute)
                    }
                    val permission by graph.notificationPermission.state.collectAsStateWithLifecycle(initialValue = null)
                    AlertsScreen(permission == NotificationPermissionState.NotAsked,
                        previous = { reach(OnboardingStep.VoiceTest, VoiceTestRoute(onboarding = true)) }, next = request::request)
                }
                form<OnboardingDoneRoute> {
                    val engines by graph.registry.engines.collectAsStateWithLifecycle()
                    val engine = engines.maxByOrNull { it.addedAt } ?: return@form
                    val voice by graph.settings.onboardingVoiceDone.collectAsStateWithLifecycle(initialValue = false)
                    val enabled by graph.notificationPermission.allowed.collectAsStateWithLifecycle()
                    LifecycleResumeEffect(Unit) {
                        graph.notificationPermission.refresh()
                        onPauseOrDispose {}
                    }
                    OnboardingDoneScreen(WelcomeSummary(engine, voice, enabled),
                        previous = { reach(OnboardingStep.Alerts, OnboardingAlertsRoute) },
                        onFinish = { reach(OnboardingStep.Done, SessionsRoute) })
                }
                composable<SessionsRoute> {
                    sessionsRoot()
                }
                form<PairingRoute> { entry ->
                    val engines by graph.registry.engines.collectAsStateWithLifecycle()
                    val shown by graph.registry.shown.collectAsStateWithLifecycle()
                    val pairing = entry.toRoute<PairingRoute>()
                    val link = pairing.link
                    val viewModel = viewModel {
                        PairingViewModel(CoordinatorPairer(graph.pairing), graph.dispatchers.io, graph.connectionLogger, graph.registry::admits)
                    }
                    LaunchedEffect(viewModel, link) { viewModel.openLink(link) }
                    val firstPairing = rememberSaveable { onboarding }
                    LaunchedEffect(firstPairing, link) {
                        if (firstPairing && link == null) engines.maxByOrNull { it.addedAt }?.let { viewModel.showPaired(it.name) }
                    }
                    val account by graph.account.account.view.collectAsStateWithLifecycle()
                    PairingScreen(
                        settings = !firstPairing,
                        limited = engines.isNotEmpty() && pairing.repairId == null && pairing.link == null &&
                            !ai.koecode.account.HiddenEngines.allowsSeveral(account.state),
                        viewModel = viewModel,
                        discovery = graph.discovery,
                        onUnpair = shown.singleOrNull()?.let { engine ->
                            { push(EngineDetailRoute(engine.id, requestUnpair = true)) }
                        },
                        repairName = engines.firstOrNull { it.id == pairing.repairId }?.name,
                        onDone = {
                            if (firstPairing) {
                                reach(OnboardingStep.VoiceTest, VoiceTestRoute(onboarding = true))
                            } else {
                                back()
                            }
                        },
                        onAccount = { push(AccountRoute()) },
                        onBack = if (firstPairing) ({ reach(OnboardingStep.Welcome, WelcomeRoute) }) else back,
                    )
                }
                form<EnginesRoute> {
                    ConnectionScreen(hosts = hostsViewModel(graph), onPair = toPairing, onHost = onHost, onHelp = help(SettingsSection.Connection), onBack = back)
                }
                form<SettingsRoute> {
                    // With two panes the sections are on the left already: here, the first of them.
                    if (paneLayout.value == PaneLayout.Two) {
                        ConnectionScreen(hosts = hostsViewModel(graph), onPair = toPairing, onHost = onHost, onHelp = help(SettingsSection.Connection), onBack = back)
                    } else {
                        phoneSettings()
                    }
                }
                form<GeneralRoute> {
                    val agents = viewModel {
                        AgentSettingsViewModel(graph.client.state, graph.engineCalls, null,
                            graph.settings::settingsEngine, graph.settings::setSettingsEngine)
                    }
                    GeneralScreen(settings = graph.settings, agents = agents, onHelp = help(SettingsSection.General), onBack = back)
                }
                form<AgentsSettingsRoute> { entry ->
                    val engineId = entry.toRoute<AgentsSettingsRoute>().engineId
                    val viewModel = viewModel {
                        AgentSettingsViewModel(graph.client.state, graph.engineCalls, engineId,
                            graph.settings::settingsEngine, graph.settings::setSettingsEngine)
                    }
                    val koe = viewModel { KoeSettingsViewModel(graph.client.state, graph.engineCalls, engineId) }
                    val hidden by graph.registry.hidden.collectAsStateWithLifecycle()
                    AgentsScreen(viewModel, koe, hidden.map { it.name }, onHelp = help(SettingsSection.Agents), onBack = back)
                }
                form<McpSettingsRoute> {
                    val model = viewModel {
                        McpModel(graph.client.state, graph.engineCalls, graph.settings::settingsEngine, graph.settings::setSettingsEngine)
                    }
                    val hidden by graph.registry.hidden.collectAsStateWithLifecycle()
                    McpScreen(model, hidden.map { it.name }, onHelp = help(SettingsSection.Mcp), onBack = back)
                }
                composable<KoeLogRoute> { entry ->
                    val route = entry.toRoute<KoeLogRoute>()
                    val viewModel = viewModel(key = "koe-log:${route.engineId}") { KoeLogViewModel(graph.client.state, graph.engineCalls, route.engineId) }
                    KoeLogScreen(viewModel = viewModel, onSession = { sessionId -> open(ChatRoute(route.engineId, sessionId)) }, onBack = back)
                }
                form<VoiceSettingsRoute> {
                    val viewModel = viewModel {
                        VoiceSettingsViewModel(
                            preferences = graph.voice.preferences,
                            editor = graph.settings,
                            speech = graph.voice.speech,
                            recognizers = graph.voice.recognizerSetup,
                        )
                    }
                    VoiceSettingsScreen(viewModel = viewModel, onVoiceTest = { push(VoiceTestRoute()) }, onHelp = help(SettingsSection.Conversation), onBack = back)
                }
                form<VoiceTestRoute> { entry ->
                    val firstRun = entry.toRoute<VoiceTestRoute>().onboarding
                    val viewModel = viewModel { VoiceTestViewModel(graph.voice.trial(), graph.voice.recognizerSetup) }
                    VoiceTestScreen(
                        viewModel = viewModel,
                        onBack = if (firstRun) ({ reach(OnboardingStep.Pairing, PairingRoute()) }) else back,
                        onboarding = if (firstRun) {
                            { done ->
                                scope.launch {
                                    if (done) graph.settings.setOnboardingVoiceDone(true)
                                    reach(OnboardingStep.Alerts, OnboardingAlertsRoute)
                                }
                            }
                        } else {
                            null
                        },
                    )
                }
                form<NotificationSettingsRoute> {
                    val switches = viewModel { NotificationSwitchesViewModel(graph.client.state, graph.engineCalls) }
                    NotificationSettingsScreen(
                        onHelp = help(SettingsSection.Notifications),
                        permission = graph.notificationPermission,
                        engineSwitches = switches,
                        onBack = back,
                        push = graph.push.tokens.availability,
                        pushPro = graph.account.account.view.collectAsStateWithLifecycle().value.hasPush,
                    )
                }
                form<AccountRoute> {
                    val paired by graph.registry.engines.collectAsStateWithLifecycle()
                    AccountScreen(viewModel = viewModel { AccountViewModel(graph.account.account) }, paired = paired, onHelp = help(SettingsSection.Account), onBack = back)
                }
                form<GuideRoute> {
                    GuideScreen(onPage = { page -> push(GuidePageRoute(page.id)) }, onWhatsNew = { push(WhatsNewRoute()) }, onBack = back)
                }
                form<GuidePageRoute> { entry ->
                    GuidePageScreen(
                        pageId = entry.toRoute<GuidePageRoute>().pageId,
                        onPage = { page -> if (page == GuidePage.WhatsNew) push(WhatsNewRoute()) else push(GuidePageRoute(page.id)) },
                        onBack = back,
                    )
                }
                form<WhatsNewRoute> { entry ->
                    val pending = entry.toRoute<WhatsNewRoute>().versions.split(',').mapNotNull(AppVersion::parse)
                    val versions = pending.ifEmpty { listOfNotNull(currentWhatsNew(assets)) }
                    // After an update, seen once shown: a Back or a closed app does not bring it again.
                    if (pending.isNotEmpty()) {
                        LaunchedEffect(Unit) { AppVersion.parse(BuildConfig.VERSION_NAME)?.let { graph.settings.setWhatsNewLastSeen(it) } }
                    }
                    WhatsNewScreen(versions = versions, afterUpdate = pending.isNotEmpty(), onClose = back)
                }
                form<AboutRoute> {
                    AboutScreen(
                        onHelp = help(SettingsSection.About),
                        onGuide = { push(GuideRoute(settings = true)) },
                        onNews = { push(WhatsNewRoute(settings = true)) },
                        onLicenses = { push(LicensesRoute) },
                        onBack = back,
                    )
                }
                form<LicensesRoute> {
                    LicensesScreen(onLicense = { id -> push(LicenseTextRoute(id)) }, onBack = back)
                }
                form<LicenseTextRoute> { entry ->
                    LicenseTextScreen(componentId = entry.toRoute<LicenseTextRoute>().componentId, onBack = back)
                }
                form<EngineDetailRoute> { entry ->
                    val stores by graph.client.engineStores.collectAsStateWithLifecycle()
                    val detail = entry.toRoute<EngineDetailRoute>()
                    EngineDetailScreen(
                        requestUnpair = detail.requestUnpair,
                        store = stores.firstOrNull { it.engineId == detail.engineId },
                        onPair = { push(PairingRoute(repairId = it)) },
                        engineId = detail.engineId,
                        hosts = hostsViewModel(graph),
                        onBack = back,
                        onSignIn = { push(AccountRoute()) },
                    )
                }
                composable<ChatRoute> { entry ->
                    val route = entry.toRoute<ChatRoute>()
                    val ref = SessionRef(route.engineId, route.sessionId)
                    // Keyed by the session: a link to another chat while one is on top reuses this entry
                    // (launchSingleTop keeps its id and changes only its arguments), and must not get its model.
                    val viewModel = viewModel(key = "chat:${ref.key}") {
                        val scope = ChatScope.of(graph.client.state.value, ref.engineId, route.projectId, route.fromInbox)
                        // The entry's mark outlives the process: a chat brought back when the app starts again was not
                        // opened by the user now.
                        val opened = "opened:${ref.key}"
                        val openedByUser = entry.savedStateHandle.get<Boolean>(opened) == null
                        entry.savedStateHandle[opened] = true
                        ChatViewModel(
                            graph.client.state, ChatActions.of(graph.dispatcher), ref, scope, graph.webPages.offered, graph.agentTerminalTakes,
                            graph.ownSessionView, openedByUser, pictureStore = graph.chatPictures,
                        )
                    }
                    val images by sessions.images.collectAsStateWithLifecycle()
                    androidx.compose.runtime.CompositionLocalProvider(LocalProjectImages provides images) {
                        ChatScreen(
                            viewModel = viewModel,
                            onBack = back,
                            onRetryEngine = sessions::retry,
                            onRepair = repair,
                            onEngineDetails = onHost,
                            visibleSession = graph.visibleSession,
                            voice = voiceViewModel(graph),
                            terminals = viewModel { AgentTerminals(graph.client.state, graph.engineCalls, ::EmulatorScreen, graph.agentTerminalTakes, graph.agentTerminalInputs) },
                            onPlace = { (place, session, projectId) ->
                                when (place) {
                                    ProjectPlace.Tasks -> open(TasksRoute(session.engineId, session.sessionId))
                                    ProjectPlace.Git -> open(GitRoute(session.engineId, session.sessionId))
                                    ProjectPlace.Files -> open(FilesRoute(session.engineId, session.sessionId))
                                    ProjectPlace.Knowledge -> open(KnowledgeRoute(session.engineId, projectId))
                                    ProjectPlace.Processes -> projectId?.let { open(ProcessesRoute(session.engineId, it)) }
                                    ProjectPlace.Web -> open(WebViewRoute(session.engineId, session.sessionId))
                                    ProjectPlace.KoeLog -> open(KoeLogRoute(session.engineId))
                                }
                            },
                            onOpenFile = { route -> open(route) },
                        )
                    }
                }
                composable<TasksRoute> { entry ->
                    val route = entry.toRoute<TasksRoute>()
                    val ref = SessionRef(route.engineId, route.sessionId)
                    val viewModel = viewModel(key = "tasks:${ref.key}") { TasksViewModel(graph.client.state, graph.engineCalls, ref) }
                    TasksScreen(viewModel = viewModel, onBack = back)
                }
                composable<GitRoute> { entry ->
                    val route = entry.toRoute<GitRoute>()
                    val ref = SessionRef(route.engineId, route.sessionId)
                    val viewModel = viewModel(key = "git:${ref.key}") { GitViewModel(graph.client.state, graph.engineCalls, ref, graph.settings) }
                    GitScreen(viewModel = viewModel, onBack = back)
                }
                composable<FilesRoute> { entry ->
                    val route = entry.toRoute<FilesRoute>()
                    val ref = SessionRef(route.engineId, route.sessionId)
                    val viewModel = viewModel(key = "files:${ref.key}:${route.path}") {
                        FilesViewModel(
                            graph.client.state, graph.engineCalls, ref, route.path, route.file,
                            copies = graph.viewerCopies, shownFiles = graph.shownFiles,
                        )
                    }
                    FilesScreen(
                        viewModel = viewModel,
                        initialLine = route.line,
                        // One screen per folder (not single-top: a folder opens on top of its parent, also a FilesRoute).
                        onOpen = { item -> navController.navigate(FilesRoute(route.engineId, route.sessionId, item.path, file = !item.isDir)) },
                        onBack = back,
                    )
                }
                composable<KnowledgeRoute> { entry ->
                    val route = entry.toRoute<KnowledgeRoute>()
                    val viewModel = viewModel(key = "knowledge:${route.engineId}:${route.projectId}") {
                        KnowledgeViewModel(graph.client.state, graph.engineCalls, route.engineId, route.projectId)
                    }
                    KnowledgeScreen(
                        viewModel = viewModel,
                        onOpen = { item -> open(KnowledgeEntryRoute(route.engineId, item.scope.scope.rawValue, item.scope.projectId, item.entry.id)) },
                        onNew = { scope, kind -> open(KnowledgeEditorRoute(route.engineId, scope.scope.rawValue, scope.projectId, kind = kind.rawValue)) },
                        onBack = back,
                        onHelp = { page -> open(GuidePageRoute(page.id)) },
                    )
                }
                composable<KnowledgeEntryRoute> { entry ->
                    val route = entry.toRoute<KnowledgeEntryRoute>()
                    val scope = KnowledgeScopeRef.of(KnowledgeScope.of(route.scope), route.projectId)
                    val viewModel = viewModel(key = "knowledge-entry:${route.engineId}:${route.entryId}") {
                        KnowledgeEntryViewModel(graph.client.state, graph.engineCalls, route.engineId, scope, route.entryId)
                    }
                    KnowledgeEntryScreen(
                        viewModel = viewModel,
                        onEdit = { open(KnowledgeEditorRoute(route.engineId, route.scope, route.projectId, route.entryId)) },
                        onBack = back,
                    )
                }
                composable<KnowledgeEditorRoute> { entry ->
                    val route = entry.toRoute<KnowledgeEditorRoute>()
                    val scope = KnowledgeScopeRef.of(KnowledgeScope.of(route.scope), route.projectId)
                    val viewModel = viewModel(key = "knowledge-editor:${route.engineId}:${route.entryId}") {
                        KnowledgeEditorViewModel(graph.client.state, graph.engineCalls, route.engineId, scope, route.entryId, KnowledgeKind.of(route.kind))
                    }
                    KnowledgeEditorScreen(viewModel = viewModel, onClose = back)
                }
                composable<PlanRoute> { entry ->
                    val route = entry.toRoute<PlanRoute>()
                    val viewModel = viewModel(key = "plan:${route.engineId}:${route.planId}") {
                        PlanViewModel(graph.client.state, graph.engineCalls, route.engineId, route.projectId, route.planId)
                    }
                    PlanScreen(
                        viewModel = viewModel,
                        onBack = back,
                        onHelp = { page -> open(GuidePageRoute(page.id)) },
                        // Another plan of the project takes this one's place: back still goes to the list.
                        onOpenPlan = { planId ->
                            navController.navigate(PlanRoute(route.engineId, route.projectId, planId)) {
                                popUpTo<PlanRoute> { inclusive = true }
                            }
                        },
                    )
                }
                composable<ProcessesRoute> { entry ->
                    val route = entry.toRoute<ProcessesRoute>()
                    ProcessesScreen(
                        viewModel = processesViewModel(graph, route.engineId, route.projectId),
                        onOpen = { process -> open(ProcessRoute(route.engineId, route.projectId, process.id)) },
                        onBack = back,
                    )
                }
                composable<ProcessRoute> { entry ->
                    val route = entry.toRoute<ProcessRoute>()
                    val process = viewModel(key = "process-terminal:${route.engineId}:${route.processId}") {
                        ProcessViewModel(graph.client.state, graph.engineCalls, route.engineId, route.projectId, route.processId, ::EmulatorScreen)
                    }
                    // Once: the process removed and its terminal closed both leave, maybe in the same frame.
                    val leave = dropUnlessResumed { back() }
                    ProcessScreen(
                        viewModel = processesViewModel(graph, route.engineId, route.projectId),
                        processId = route.processId,
                        onBack = leave,
                        onRestart = process::expectRestart,
                        onRestartFailed = process::restartFailed,
                        terminal = { _, modifier -> RemoteTerminal(process.terminal, onLeave = leave, modifier = modifier) },
                    )
                }
                composable<WebViewRoute> { entry ->
                    val route = entry.toRoute<WebViewRoute>()
                    WebViewScreen(
                        ref = SessionRef(route.engineId, route.sessionId),
                        sessions = sessionPreviews,
                        onBack = back,
                    )
                }
            }
            if (!showsList && (connects || top?.destination?.hasRoute<SessionsRoute>() != true)) {
                SnackbarHost(sessionProblems, Modifier.align(Alignment.BottomCenter).navigationBarsPadding().imePadding())
            }
        }
    }

    // The notice of engines out of view, once for each engine hidden.
    HiddenEnginesDialog(notice = graph.hiddenEngines.notice, onDismiss = graph.hiddenEngines::dismiss)

    // What's new after an update, once, on top of the first screen.
    LaunchedEffect(whatsNew) {
        if (whatsNew.isNotEmpty()) open(WhatsNewRoute(whatsNew.joinToString(",")))
    }
}

/**
 * Does [change] to the back stack, of [size] entries: in one step, so nothing between is seen. A guide page opened from
 * another takes its place, as single-top does.
 */
private fun NavHostController.change(size: Int, change: StackChange) {
    val top = entries().getOrNull(change.keep - 1)?.destination?.id ?: return
    val push = change.push
    when {
        push != null -> navigate(push) {
            if (change.keep < size) popUpTo(top)
            launchSingleTop = true
        }
        change.keep == size - 1 -> popBackStack()
        change.keep < size -> popBackStack(top, inclusive = false)
    }
}

/** The screens of the back stack, bottom first. */
// The whole stack is the library's own to read; its public calls only look for one destination.
@SuppressLint("RestrictedApi")
private fun NavHostController.entries(): List<NavBackStackEntry> = currentBackStack.value.filter { it.destination !is NavGraph }

/** [entries] as the routes [SettingsStack] reads: Settings' and the base's whole, any other screen as [OtherScreen]. */
private fun NavHostController.routes(): List<Any> = entries().map { entry ->
    val destination = entry.destination
    when {
        destination.hasRoute<SessionsRoute>() -> SessionsRoute
        destination.hasRoute<ChatRoute>() -> entry.toRoute<ChatRoute>()
        destination.hasRoute<EnginesRoute>() -> EnginesRoute
        destination.hasRoute<SettingsRoute>() -> SettingsRoute
        destination.hasRoute<VoiceSettingsRoute>() -> VoiceSettingsRoute
        destination.hasRoute<NotificationSettingsRoute>() -> NotificationSettingsRoute
        destination.hasRoute<AgentsSettingsRoute>() -> entry.toRoute<AgentsSettingsRoute>()
        destination.hasRoute<McpSettingsRoute>() -> McpSettingsRoute
        destination.hasRoute<AccountRoute>() -> entry.toRoute<AccountRoute>()
        destination.hasRoute<GeneralRoute>() -> GeneralRoute
        destination.hasRoute<AboutRoute>() -> AboutRoute
        destination.hasRoute<LicensesRoute>() -> LicensesRoute
        destination.hasRoute<LicenseTextRoute>() -> entry.toRoute<LicenseTextRoute>()
        destination.hasRoute<EngineDetailRoute>() -> entry.toRoute<EngineDetailRoute>()
        destination.hasRoute<GuideRoute>() -> entry.toRoute<GuideRoute>()
        destination.hasRoute<GuidePageRoute>() -> entry.toRoute<GuidePageRoute>()
        destination.hasRoute<WhatsNewRoute>() -> entry.toRoute<WhatsNewRoute>()
        destination.hasRoute<VoiceTestRoute>() -> entry.toRoute<VoiceTestRoute>()
        destination.hasRoute<PairingRoute>() -> entry.toRoute<PairingRoute>()
        else -> OtherScreen
    }
}

/** A screen [SettingsStack] only needs to know as not Settings': a place of a session, a page of the first run. */
private data object OtherScreen

/** The versions with notes bundled in the app. */
private fun versionsWithNotes(assets: AssetManager): List<AppVersion> =
    WhatsNew.versions(assets.list(WhatsNew.FOLDER)?.toList().orEmpty())

/** The version whose notes Settings › Help and About › What's new shows ([WhatsNew.current]). */
private fun currentWhatsNew(assets: AssetManager): AppVersion? =
    AppVersion.parse(BuildConfig.VERSION_NAME)?.let { WhatsNew.current(it, versionsWithNotes(assets)) }

/**
 * The versions whose notes show after this launch ([WhatsNew.decide]); when there are none, the current version
 * is stored as seen if the rule says so.
 */
private suspend fun whatsNewAtLaunch(settings: AppSettings, assets: AssetManager, freshInstall: Boolean): List<AppVersion> {
    val current = AppVersion.parse(BuildConfig.VERSION_NAME) ?: return emptyList()
    val withNotes = withContext(Dispatchers.IO) { versionsWithNotes(assets) }
    val decision = WhatsNew.decide(settings.whatsNewLastSeen.first(), current, freshInstall, withNotes)
    if (decision.markSeen) settings.setWhatsNewLastSeen(current)
    return decision.show
}

/** A screen that takes the whole window, its content no wider than a form's on a wide one ([FormWidth]). */
private inline fun <reified T : Any> NavGraphBuilder.form(noinline content: @Composable (NavBackStackEntry) -> Unit) {
    composable<T> { entry -> FormWidth { content(entry) } }
}

/** The session list's model, kept by [owner] (the activity: the list's screen and the left pane share it). */
@Composable
private fun sessionsViewModel(graph: AppGraph, owner: ViewModelStoreOwner): SessionsViewModel =
    viewModel(viewModelStoreOwner = owner, key = "sessions") {
        SessionsViewModel(
            graph.client.state,
            SessionActions.of(graph.dispatcher),
            graph.settings,
            graph.projectImages,
            wakeUp = { engineId -> graph.connections.connections.value[engineId]?.wakeUpAndWait() },
            retryEngine = graph.connections::connect,
            network = graph.networkKind,
            hasRoute = { engineId -> graph.registry.get(engineId)?.let { it.routes.snapshot().isNotEmpty() || it.tailcat != null } ?: true },
            unseenFinishes = graph.unseenFinishes.refs,
        )
    }

/** The processes' view model of project [projectId], in the destination it is asked from (the list, or one process). */
@Composable
private fun processesViewModel(graph: AppGraph, engineId: String, projectId: String): ProcessesViewModel =
    viewModel(key = "processes:$engineId:$projectId") { ProcessesViewModel(graph.client.state, graph.engineCalls, engineId, projectId) }

/**
 * Voice's model for the chat bar, in each destination that shows the bar. Voice mode itself is built the first time
 * the bar needs it (the wave button), not by showing the bar.
 */
@Composable
private fun voiceViewModel(graph: AppGraph): VoiceViewModel = viewModel(key = "voice") {
    VoiceViewModel(
        voiceUi = graph.voice.ui,
        controls = { graph.voice.mode },
        micAsked = graph.settings.micAsked,
        setMicAsked = graph.settings::setMicAsked,
        cancelLaunch = graph.voice.launchVoice::cancel,
        showLiveTranscript = graph.settings.voice.map { it.showLiveTranscript },
    )
}

/** Settings' and a host's detail's view model, each in its own destination. */
@Composable
private fun hostsViewModel(graph: AppGraph): EnginesViewModel = viewModel {
    EnginesViewModel(EngineDirectory.of(graph.registry, graph.connections, graph.client.state))
}
