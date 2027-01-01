// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.account.HiddenEngines
import ai.koecode.android.account.AccountGraph
import ai.koecode.android.feature.account.HiddenEnginesNotice
import ai.koecode.android.connection.AppForeground
import ai.koecode.android.connection.ConnectionLifecycle
import ai.koecode.android.connection.DeviceDescription
import ai.koecode.android.connection.EngineConnectionsHosts
import ai.koecode.android.connection.KeystoreIdentityStore
import ai.koecode.android.connection.KeystoreSecretCipher
import ai.koecode.android.connection.LogcatConnectionLogger
import ai.koecode.android.connection.NetworkMonitor
import ai.koecode.android.connection.NsdDiscovery
import ai.koecode.android.device.ActivityLinks
import ai.koecode.android.device.AndroidBrowser
import ai.koecode.android.device.AndroidClipboard
import ai.koecode.android.device.DeviceRpcs
import ai.koecode.android.feature.chat.AgentTerminalInputs
import ai.koecode.android.feature.chat.AgentTerminalTakes
import ai.koecode.android.feature.chat.SessionView
import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.files.ShownFiles
import ai.koecode.android.feature.files.ViewerCopies
import ai.koecode.android.feature.sessions.ProjectImages
import ai.koecode.android.navigation.LastSettingsSection
import ai.koecode.android.notifications.AlertNotifications
import ai.koecode.android.notifications.EngineAlerts
import ai.koecode.android.notifications.AlertSettingsSync
import ai.koecode.android.notifications.EngineAlertsFeed
import ai.koecode.android.notifications.SeenAlertsFile
import ai.koecode.android.notifications.DeviceNotifications
import ai.koecode.android.notifications.NotificationChannels
import ai.koecode.android.notifications.AlertAnswer
import ai.koecode.android.notifications.AlertAnswerer
import ai.koecode.android.notifications.AlertAnswers
import ai.koecode.android.notifications.VisibleSession
import ai.koecode.android.notifications.NotificationPermission
import ai.koecode.android.push.EnginePushCalls
import ai.koecode.android.push.PushAlertContentBuilder
import ai.koecode.android.push.PushGraph
import ai.koecode.android.text.engineTextRenderer
import ai.koecode.android.push.pushRelayConnections
import ai.koecode.android.settings.AppSettings
import ai.koecode.android.text.engineText
import ai.koecode.android.voice.VoiceGraph
import ai.koecode.android.web.AndroidProxyOverride
import ai.koecode.android.web.EnginePreview
import ai.koecode.android.web.PreviewProfiles
import ai.koecode.android.web.PreviewProxies
import ai.koecode.android.web.WebLinks
import ai.koecode.android.web.WebPages
import ai.koecode.android.web.WebPreview
import ai.koecode.android.web.sessionWebViews
import ai.koecode.connection.ClientDescription
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.engine.NetworkKind
import ai.koecode.connection.engine.EngineConnections
import ai.koecode.connection.engine.EngineReach
import ai.koecode.connection.engine.EngineRegistry
import ai.koecode.connection.engine.JsonFilePairedEngineStore
import ai.koecode.connection.engine.PairingCoordinator
import ai.koecode.connection.engine.TransportDialer
import ai.koecode.connection.identity.ClientIdentityStore
import ai.koecode.connection.log
import ai.koecode.connection.transport.WebSocketTransport
import ai.koecode.koewire.DecisionAnswerParams
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionSetWebViewParams
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientDispatcher
import ai.koecode.state.ClientStore
import ai.koecode.state.SessionRef
import ai.koecode.state.UnseenFinishes
import ai.koecode.state.map
import android.app.UiModeManager
import android.content.Context
import androidx.core.app.NotificationManagerCompat
import androidx.compose.ui.graphics.ImageBitmap
import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import androidx.datastore.preferences.preferencesDataStoreFile
import java.io.File
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.shareIn
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.job
import ai.koecode.android.common.key
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.launch

/**
 * The composition root: every long-lived object of the app, wired by hand through
 * constructors. No Hilt or Koin. Built once in [KoeCodeApplication.onCreate] (on the main thread); screens
 * get what they need from it as parameters.
 *
 * The connection: one identity in the Keystore for every host, the paired engines in a
 * private JSON file (both out of Auto Backup), and one [ai.koecode.connection.engine.EngineConnection] per
 * host, all connected at once. Hosts older than KoeWire are refused as incompatible.
 */
class AppGraph(
    context: Context,
    val dispatchers: AppDispatchers = AppDispatchers.Default,
) {
    private val appContext: Context = context.applicationContext

    /** Work that outlives any screen (it lives as long as the process). */
    private val appScope: CoroutineScope = CoroutineScope(SupervisorJob() + dispatchers.default)

    internal val storeUpdate = StoreUpdate(appContext, CoroutineScope(appScope.coroutineContext + dispatchers.io))

    /** User settings, in DataStore (app-private storage; Auto Backup carries them). */
    val settings: AppSettings = AppSettings(
        PreferenceDataStoreFactory.create(
            scope = CoroutineScope(SupervisorJob() + dispatchers.io),
            produceFile = { appContext.preferencesDataStoreFile(AppSettings.FILE_NAME) },
        ),
        // Restoring settings on another phone must never turn on its microphone.
        device = PreferenceDataStoreFactory.create(
            scope = CoroutineScope(SupervisorJob() + dispatchers.io),
            produceFile = { File(appContext.noBackupFilesDir, "device.preferences_pb") },
        ),
    )

    // --- Connection ----------------------------------------------------------------------------------

    val connectionLogger: ConnectionLogger = LogcatConnectionLogger

    /** What the app tells every host, read again on each connection (name, locale and size can change). */
    private val clientDescription: () -> ClientDescription = { DeviceDescription.of(appContext) }

    /** The one client identity (EC P-256 in the Keystore), created on first use. */
    val identity: ClientIdentityStore = KeystoreIdentityStore(
        deviceName = { DeviceDescription.deviceName(appContext) },
        logger = connectionLogger,
        mayGenerate = { registry.engines.value.isEmpty() },
    )

    /**
     * The paired engines, in `files/paired_engines.json` (excluded from Auto Backup), written on the I/O
     * dispatcher. Read here, once: what is paired is the first thing the connections and the screens see.
     * Their Tailcat addresses and node keys are sealed by a Keystore key ([KeystoreSecretCipher]).
     */
    val registry: EngineRegistry = EngineRegistry(
        JsonFilePairedEngineStore(
            File(appContext.filesDir, JsonFilePairedEngineStore.FILE_NAME),
            KeystoreSecretCipher(),
            connectionLogger,
        ),
        identity,
        connectionLogger,
        dispatchers.io,
    )

    /** Network changes wake connections without changing the order of their destinations. */
    private val network: NetworkMonitor = NetworkMonitor(appContext, connectionLogger).also { monitor ->
        monitor.start()
        appScope.coroutineContext.job.invokeOnCompletion { monitor.stop() }
    }

    /** The network under the connections, for the screens. */
    val networkKind: StateFlow<NetworkKind> = network.kind

    /** Whether the app is in the foreground. */
    val foreground: AppForeground = AppForeground()

    // --- Account -------------------------------------------------------------------------------------

    /**
     * The KoeCode account: sign-in to an account that exists, and the Pro state every Pro
     * lock reads. It asks the service at start and on each return to the foreground; nothing waits for it.
     */
    val account: AccountGraph = AccountGraph(appContext, appScope, dispatchers.io, LogcatConnectionLogger)

    /** The notice of engines out of view without Pro, kept in [settings]. */
    val hiddenEngines: HiddenEnginesNotice = HiddenEnginesNotice(settings, appScope)

    /** `_koecode._tcp` on the LAN, for the PIN pairing (the screen starts and stops it). */
    val discovery: NsdDiscovery = NsdDiscovery(appContext, connectionLogger)

    /** The engines' Tailcat tunnels, through each engine's advertised relay. */
    val tailcatTunnels = ai.koecode.connection.engine.TailcatClients(io = dispatchers.io)

    private val dialer = TransportDialer(WebSocketTransport(connectionLogger), identity, dispatchers.io, tailcatTunnels, network::directPath)

    private val opener = ProtocolOpener()

    /**
     * The pages of the sessions: what `webview.*` reads and the web view screen shows. Lives as long as the
     * app; follows each session's `web_view` (below) and publishes what this device opens.
     */
    val webPages: WebPages = WebPages(
        // Called only once the dispatcher below exists (a page opens after the connections started).
        publisher = { ref, webView ->
            dispatcher.post(ref.engineId, RpcMethods.SessionSetWebView, SessionSetWebViewParams(sessionId = ref.sessionId, webView = webView))
        },
    )

    /**
     * Where an engine's links open (a process's address, the terminal's and the chat's links, `browser.open_url`): a
     * `localhost` one in the preview, anything else in the system browser.
     */
    val webLinks: WebLinks = WebLinks(
        webPages = webPages,
        screens = ActivityLinks(appContext),
        browser = AndroidBrowser(appContext, connectionLogger),
    )

    /** The file each session's Files viewer shows, for the engine's `editor.state`. */
    val shownFiles: ShownFiles = ShownFiles()

    /**
     * The engine's calls to this device: clipboard, notifications, another
     * session, the browser, the web view, the Files. Every paired engine's connection hands them here.
     */
    private val deviceRpcs: DeviceRpcs = DeviceRpcs(
        clipboard = AndroidClipboard(appContext),
        notices = DeviceNotifications(appContext, connectionLogger),
        links = ActivityLinks(appContext),
        webLinks = webLinks,
        webPages = webPages,
        foreground = foreground.isForeground,
        // Asked only once the stores below exist (a call comes through a connection).
        tunnelSupported = { engineId -> webPreview.engine.tunnelSupported(engineId) },
        sessionName = { ref -> client.state.value.session(ref)?.name },
        sessionFolder = { ref -> client.state.value.session(ref)?.fullPath },
        shownFiles = shownFiles,
        // Voice mode never built is voice off.
        endVoice = { ref -> voice.modeIfBuilt?.endByAgent(ref) ?: false },
        main = dispatchers.main,
    )

    /** One connection per paired engine, following the registry. */
    val connections: EngineConnections = EngineConnections.create(
        registry = registry,
        dialer = dialer,
        opener = opener,
        client = clientDescription,
        network = network.kind,
        scope = appScope,
        logger = connectionLogger,
        deviceRpc = deviceRpcs,
        tunnels = tailcatTunnels,
        networkChanges = network.changes,
        tunnelSockets = dialer,
    ).also { active ->
        network.destinations = {
            registry.shown.value.associate { engine ->
                val connection = active[engine.id]
                val peer = connection?.directPeer
                engine.id to when {
                    peer != null -> listOf(peer)
                    connection?.session?.value != null -> emptyList()
                    else -> engine.routes.snapshot().mapNotNull {
                        runCatching { android.net.InetAddresses.parseNumericAddress(it.host) }.getOrNull()
                    }
                }
            }
        }
    }

    /** Pairs new hosts (QR link or PIN) into [registry]; [connections] picks them up from there. */
    val pairing: PairingCoordinator = PairingCoordinator(
        registry = registry,
        dialer = dialer,
        opener = opener,
        client = clientDescription,
        logger = connectionLogger,
    )

    // --- Sessions ------------------------------------------------------------------------------------

    /**
     * The state of every connected engine: one store per
     * connection of [connections], named as [registry] names its host. The screens read
     * [ClientStore.state]; KoeWire only (a Mac arrives already translated by its adapter).
     */
    val client: ClientStore = ClientStore.following(connections, registry, appScope, connectionLogger)

    /** Every user action on a session, as a KoeWire call to its engine (by [ai.koecode.state.SessionRef]). */
    val dispatcher: ClientDispatcher = ClientDispatcher(client, appScope, connectionLogger, onInteraction = { ref ->
        // Enqueue edits in dispatch order, even when voice and chat share the dispatcher.
        appScope.launch(start = CoroutineStart.UNDISPATCHED) {
            try {
                settings.recordInteraction(ref.key)
            } catch (_: java.io.IOException) {
                connectionLogger.log("recent_sessions_write_failed")
            }
        }
    })

    /** The projects' pictures (`project.image`), kept by hash in the cache: the session list draws them. */
    val projectImages: ProjectImages<ImageBitmap> =
        ProjectImages.of(File(appContext.cacheDir, "project-images"), dispatcher, appScope, dispatchers.io)

    /** The section of Settings a wide window opens it on, kept while the process lives. */
    val lastSettingsSection = LastSettingsSection()

    /** What the project screens ask the engines and hear from them. */
    val engineCalls: EngineCalls = EngineCalls.of(client, dispatcher)

    /** The files' viewer's copies of the project's files, in the cache; an earlier process's are deleted at start. */
    val viewerCopies: ViewerCopies = ViewerCopies(File(appContext.cacheDir, ViewerCopies.FOLDER))

    /**
     * The preview's way to the engines' loopback: the proxy of the preview on screen over its engine's tunnel
     * dialer, each engine's WebView profile, and what it asks the engines.
     */
    val webPreview: WebPreview = PreviewProxies(
        dialer = { engineId -> connections[engineId]?.tunnels },
        override = AndroidProxyOverride(appContext),
        logger = connectionLogger,
    ).let { proxies ->
        WebPreview(
            proxies = proxies,
            profiles = PreviewProfiles(loopbackReady = proxies::loopbackReady, logger = connectionLogger),
            engine = EnginePreview(client.state, engineCalls),
        )
    }

    /** The Terminal buttons whose terminal has not opened yet: the chat's and its terminals'. */
    val agentTerminalTakes: AgentTerminalTakes = AgentTerminalTakes()

    /** What the user types and pastes in the agents' terminals. */
    val agentTerminalInputs: AgentTerminalInputs = AgentTerminalInputs(CoroutineScope(appScope.coroutineContext + dispatchers.main), engineCalls, connectionLogger)

    private val savedView = settings.openingView(DeviceDescription.isTablet(appContext.resources.configuration))
        .shareIn(appScope, SharingStarted.Eagerly, replay = 1)
    val ownSessionView: suspend () -> SessionView = { savedView.first() }

    // --- Voice ---------------------------------------------------------------------------------------

    /** The session whose chat is on screen: the chat screen tells it, it is never notified, and voice mode follows it. */
    val visibleSession: VisibleSession = VisibleSession()

    /** The sessions that finished while their chat was not on screen: their rows have the bell until it is. */
    val unseenFinishes: UnseenFinishes = UnseenFinishes(client.state, visibleSession.ref, appScope)

    /**
     * Voice: its settings, what voice mode shows, the voice screens' services and voice mode,
     * each built the first time it is needed.
     */
    val chatPictures = ai.koecode.android.feature.chat.PictureStore(
        ai.koecode.android.feature.chat.ChatActions.of(dispatcher), CoroutineScope(appScope.coroutineContext + dispatchers.main),
    )
    val voice: VoiceGraph = VoiceGraph(
        pictures = chatPictures,
        context = appContext,
        scope = appScope,
        isForeground = foreground.isForeground,
        isOnline = { network.kind.value.isOnline },
        storedPreferences = settings.voice,
        client = client,
        dispatcher = dispatcher,
        onScreen = visibleSession.ref,
    )

    // --- Background ----------------------------------------------------------------------------------

    /**
     * When the connections are open: all of them in the foreground and while voice mode runs (its own
     * service keeps the process); closed 30 s after the app leaves it, and connected again on return (each
     * resyncs from its last `seq`). In the background the engines reach the phone by push ([push]). Back in
     * the foreground it also wakes every connection waiting to retry, with its backoff reset. Network
     * changes restart running connections even while connected.
     */
    private val lifecycle: ConnectionLifecycle = ConnectionLifecycle(
        foreground = foreground.isForeground,
        voiceOn = voice.ui.map { it.running }.distinctUntilChanged(),
        hosts = EngineConnectionsHosts(connections),
        scope = appScope,
        logger = connectionLogger,
    )

    /**
     * The engines' alerts as notifications: what the engine sends,
     * its text in the app's language and the engine's name as this app knows it.
     */
    internal val alertNotifications: AlertNotifications = AlertNotifications(
        context = appContext,
        content = PushAlertContentBuilder(appContext.resources.engineTextRenderer(), appContext.getString(R.string.push_test_alert_title)),
        engineName = { engineId -> registry.engines.value.firstOrNull { it.id == engineId }?.name },
        inForce = { engineId, alertId -> client.state.value.engine(engineId)?.state?.alerts?.inForce?.get(alertId) },
        logger = connectionLogger,
    )

    /**
     * The one piece that shows and withdraws the engines' alerts, fed by the connection ([alertsFeed]) and by push
     * ([push]) alike, with one memory of the ids shown and withdrawn (`noBackupFilesDir/push/seen.json`).
     */
    val engineAlerts: EngineAlerts = EngineAlerts(
        display = alertNotifications,
        store = SeenAlertsFile(File(File(appContext.noBackupFilesDir, SeenAlertsFile.FOLDER), SeenAlertsFile.FILE_NAME), connectionLogger),
        logger = connectionLogger,
    )

    /** The connection's way into [engineAlerts]: each engine's alerts in force, as the state holds them. */
    private val alertsFeed = EngineAlertsFeed(engineAlerts)

    /** Brings every engine connected the latest value of each alert switch. */
    private val alertSettingsSync = AlertSettingsSync { engineId, params ->
        engineCalls.post(engineId, RpcMethods.AlertUpdateSettings, params)
    }

    /** Whether the user lets the app notify: the screens ask through it, and what depends on it follows it. */
    val notificationPermission: NotificationPermission = NotificationPermission(
        enabled = { NotificationManagerCompat.from(appContext).areNotificationsEnabled() },
        asked = settings.notificationsAsked,
        setAsked = settings::setNotificationsAsked,
    )

    /**
     * Shows again, without sound, every alert in force of the engines connected: the user just allowed notifications,
     * and what came meanwhile could not be posted.
     */
    private fun showAlertsAgain() = client.state.value.engines.forEach { engine ->
        engine.state.alerts.inForce?.let { engineAlerts.showAgain(engine.engineId, it.values) }
    }

    /**
     * The buttons of an alert's notification (permission, question, escalation): answered through the engine's
     * connection without opening the app, opened only for the answer if the app had closed it.
     */
    val alertAnswers: AlertAnswers = AlertAnswers(
        answerer = AlertAnswerer(
            state = client.state,
            reach = connections::reach,
            connection = { engineId, block -> lifecycle.withConnection(engineId, block) },
            send = { engineId, answer -> sendAlertAnswer(engineId, answer) },
            logger = connectionLogger,
        ),
        notifier = alertNotifications,
        scope = CoroutineScope(appScope.coroutineContext + dispatchers.main),
    )

    /** One answer from a notification, by the method its alert's `reply` names. */
    private suspend fun sendAlertAnswer(engineId: String, answer: AlertAnswer): ActionResult<Unit> = when (answer) {
        is AlertAnswer.Permission ->
            dispatcher.answerPermission(SessionRef(engineId, answer.sessionId), answer.requestId, answer.decision)
        // A notification's question is the open one: its first question (`question_index` 0), named by its id.
        is AlertAnswer.Question ->
            dispatcher.answerQuestion(SessionRef(engineId, answer.sessionId), answer.requestId, 0, answer.optionIndex.toLong())
        is AlertAnswer.Decision ->
            dispatcher.request(engineId, RpcMethods.DecisionAnswer, DecisionAnswerParams(answer.decisionId, optionIndex = answer.optionIndex?.toLong()))
                .map { }
    }

    /** Push through FCM: what a data message becomes, and this install's token and keys. */
    val push: PushGraph = PushGraph(
        context = appContext,
        registry = registry,
        alerts = engineAlerts,
        permission = notificationPermission,
        offering = pushRelayConnections(client.engineStores.map { stores -> stores.map { it.link } }),
        account = account,
        calls = EnginePushCalls(engineCalls),
        wake = { engineId, block ->
            // In a process just started, an engine that needs Pro is hidden until the account loads.
            val reach = connections.reach(engineId).first { it != EngineReach.Hidden }
            if (reach == EngineReach.Shown && lifecycle.isAsleep(engineId)) lifecycle.withConnection(engineId, block)
        },
        scope = appScope,
        io = dispatchers.io,
        logger = connectionLogger,
    )

    init {
        connectionLogger.log(
            "connection_ready",
            "hosts" to registry.engines.value.size,
        )
        NotificationChannels.ensure(appContext)
        appScope.launch(dispatchers.io) { viewerCopies.clearLeftovers() }
        appScope.launch(dispatchers.main) {
            registry.engines.collect { engines ->
                val ids = engines.mapTo(HashSet()) { it.id }
                webPages.keepEngines(ids)
                webPreview.profiles.keepEngines(ids)
            }
        }
        appScope.launch(dispatchers.main) { client.state.map(::sessionWebViews).distinctUntilChanged().collect(webPages::follow) }
        // The app's theme is its night mode, the one decision for all: Compose's theme (MainActivity reads the
        // configuration) and the -night drawables follow it. The system keeps it for the app, and a change recreates
        // the activity once, as a change of the system's mode does.
        appScope.launch {
            val uiMode = appContext.getSystemService(UiModeManager::class.java)
            settings.appearance.map { it.nightMode }.distinctUntilChanged().collect { uiMode.setApplicationNightMode(it) }
        }
        // Several engines at once is Pro: the registry shows them all while the account has it, and the first otherwise.
        appScope.launch { account.account.view.map { HiddenEngines.allowsSeveral(it.state) }.distinctUntilChanged().collect(registry::allowSeveral) }
        hiddenEngines.start(account.account.view, registry.engines)
        // The lifecycle first: in a process a push started, no engine is connected until the app is in use.
        lifecycle.start()
        connections.start()
        appScope.launch { foreground.isForeground.drop(1).filter { it }.collect { account.account.foreground() } }
        // Back from Android's settings, perhaps.
        appScope.launch { foreground.isForeground.filter { it }.collect { notificationPermission.refresh() } }
        appScope.launch(dispatchers.io) { notificationPermission.allowed.drop(1).filter { it }.collect { showAlertsAgain() } }
        // One thread follows the state, in order: each change of an engine's alerts in force, once.
        appScope.launch(dispatchers.io) { client.state.collect(alertsFeed::next) }
        // With several engines, the last change of each alert switch wins: each engine connected gets it.
        appScope.launch(dispatchers.io) { client.state.collect(alertSettingsSync::next) }
        // The device's own switches of when to notify, which are the engine's now.
        appScope.launch(dispatchers.io) { settings.dropRetired() }
        // Unpaired (now, or while the app was not running): its notifications go, and what was remembered of it.
        appScope.launch(dispatchers.io) { registry.removed.collect { engineAlerts.forget(it.engine.id) } }
        appScope.launch(dispatchers.main) { registry.removed.collect { chatPictures.forget(it.engine.id) } }
        appScope.launch(dispatchers.io) { registry.engines.collect { engines -> engineAlerts.retain(engines.mapTo(HashSet()) { it.id }) } }
        // The memory of the notifications before the engine decided them, no longer read.
        appScope.launch(dispatchers.io) { File(appContext.noBackupFilesDir, "notified.json").delete() }
    }
}

/** The coroutine dispatchers, injected so tests can swap them for a test dispatcher. */
data class AppDispatchers(
    val main: CoroutineDispatcher,
    val io: CoroutineDispatcher,
    val default: CoroutineDispatcher,
) {
    companion object {
        val Default = AppDispatchers(main = Dispatchers.Main, io = Dispatchers.IO, default = Dispatchers.Default)
    }
}
