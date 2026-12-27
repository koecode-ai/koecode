// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Container for macOS-specific services.
// Centralizes creating and injecting dependencies for the macOS platform.

import Foundation
import Combine
import AppKit
import os
import KoeWire

@MainActor
@Observable
class MacOSServices {

    // MARK: - Dependencies (from SharedServices)

    let shared: SharedServices

    let appState: AppState

    let actionDispatcher: ActionDispatcher

    // MARK: - Agent Support

    let agentDetector: AgentDetector

    /// What the device tools do on the Mac when the engine sends them its
    /// device rpcs.
    @ObservationIgnored private(set) lazy var deviceActions: MacDeviceActions = makeDeviceActions()
    /// The pages agents open in the sessions' Web tab.
    let webPages = MacWebPages()

    // MARK: - Session Management

    let openPanels: MacOpenPanels

    // MARK: - Web Annotation

    let annotationService: AnnotationService

    // MARK: - FSM Debug

    /// This Mac's state machine transitions while the capture is on, for the debug panel.
    let fsmDebugAggregator = FSMDebugAggregator()

    // MARK: - Engine

    /// The app's one `EngineService`. Creating it has no effects: the launch asks it for the
    /// engine (`prepareEngineAtLaunch`), and so does the cut-over.
    let engineService: EngineService
    /// The remote engines the Mac paired, one connection each, next to the local engine.
    /// Made on first use: the test host never reads the client identity's keychain item, and a
    /// test can set one on an isolated registry instead.
    @ObservationIgnored var macEngines: MacEngines
    /// Open plan of every project as last sent to iOS (see configureProcessSync).
    @ObservationIgnored var lastBroadcastPlanSummaries: [[ProjectPlanSummary]] = []

    /// Git and files of the sessions, read in the engine like on the iPad.
    @ObservationIgnored lazy var gitFiles = EngineGitFiles { [weak self] in
        guard let self else { throw EngineServiceError.shutDown }
        return try await self.engineService.engine()
    }

    /// The engine sources of each project's data: its tasks,
    /// knowledge, plans, processes and MCP servers. Every view of project data asks it.
    @ObservationIgnored lazy var projectData = EngineProjectData { [weak self] in
        guard let self else { throw EngineServiceError.shutDown }
        return try await self.engineService.engine()
    }
    /// The processes of every project, on the engine.
    @ObservationIgnored lazy var processService = ProjectProcessService(projectData: projectData)

    @ObservationIgnored lazy var mcpServers = MCPServersService(
        openPanels: openPanels,
        isSessionBusy: { [weak self] id in
            guard let self else { return false }
            return busyReason(appState.sessions[id]) != nil
        }
    )

    /// The local engine's alerts, shown by `EngineAlertPresenter`.
    @ObservationIgnored var localAlertFeed: EngineAlertFeed?
    @ObservationIgnored var localAlertSwitchesFeed: EngineAlertSwitchesFeed?
    @ObservationIgnored var localWaitingFeed: EngineWaitingFeed?

    /// The local engine's open escalations, for their detail in «Lo que te espera».
    @ObservationIgnored lazy var localDecisions = EngineDecisionSource { [weak self] in
        guard let self else { throw EngineServiceError.shutDown }
        return try await self.engineService.engine()
    }

    /// What Koe's agent and log views read and do: the engine's.
    @ObservationIgnored lazy var koeSettings = KoeAutonomySettings { [weak self] in
        guard let self else { throw EngineServiceError.shutDown }
        return try await self.engineService.engine()
    }

    /// «Vincular dispositivo» on `.engine`: one for the app, so every pairing
    /// sheet shows the engine's one window.
    @ObservationIgnored lazy var enginePairing = EnginePairingModel { [weak self] in
        guard let self else { throw EngineServiceError.shutDown }
        return try await self.engineService.engine()
    }

    /// The devices paired with the engine on `.engine`: one for the app, so
    /// Ajustes → Dispositivos and the sidebar's indicator share one list and one poll.
    @ObservationIgnored lazy var engineDevices = EngineDevicesModel { [weak self] in
        guard let self else { throw EngineServiceError.shutDown }
        return try await self.engineService.engine()
    }

    /// The local announcement lets Add Engine exclude this computer.
    @ObservationIgnored lazy var engineLocalNetwork = EngineLocalNetworkModel(engineService.settings)

    /// Tells the engine while the user talks with Koe by voice (`configureVoiceExchange`).
    @ObservationIgnored var voiceExchange: VoiceExchangeReporter?

    // MARK: - Keyboard Monitor

    private var keyboardMonitor: Any?

    /// Set by the first startServices(), so that a second call does nothing.
    private var servicesStarted = false

    // MARK: - Voice Mode Methods

    /// The unsent text of each session's chat input.
    @ObservationIgnored let chatDrafts = ChatDrafts<UUID>()

    /// A prompt typed in the chat's input takes the dictated prompt's path: in the chat at
    /// once with its message id, then `session.send` with the same voice language while voice is on.
    func sendTypedPrompt(_ text: String, to sessionId: UUID, isVoice: Bool) {
        // A remote engine's session: its connection shows the prompt and sends it.
        if macEngines.sendPrompt(text, to: sessionId, isVoice: isVoice) { return }
        openPanels.sendLocalPrompt(text, to: sessionId, isVoice: isVoice)
    }

    // MARK: - Initialization

    init(shared: SharedServices, engineService: EngineService? = nil,
         makeEngines: @MainActor (AppState) -> MacEngines = { MacEngines.forApp(appState: $0) }) {
        self.engineService = engineService ?? EngineService(configuration: .forApp())
        self.shared = shared

        let appState = AppState()
        self.appState = appState
        self.macEngines = makeEngines(appState)
        self.actionDispatcher = ActionDispatcher(state: appState)

        // For ChatEventHandler.
        shared.configure(appState: appState)

        // Agent Support
        self.agentDetector = AgentDetector()

        // Session Management
        self.openPanels = MacOpenPanels()

        // Web Annotation
        self.annotationService = AnnotationService()
        self.annotationService.state = appState

        // Configure cross-references
        configureServices()
    }

    // MARK: - Configuration

    private func configureServices() {
        openPanels.sidebar.onProjectDeleted = { [weak self] project in
            self?.projectData.projectDeleted(project.id)
        }
        projectData.agents = { [weak self] in self?.openPanels.actions.agentCatalogList ?? EngineAgentCatalogList() }
        configureProcessSync()
        configureVoiceExchange()

        // The engines' alerts are shown even with the app in front (MacOSServices+Alerts).
        MacNotificationService.shared.configure()

        // Configure MacOpenPanels with ActionDispatcher and AppState
        openPanels.actionDispatcher = actionDispatcher
        openPanels.appState = appState
        appState.sessionCatalog = { [weak self] id in
            guard let self else { return .init() }
            switch self.macEngines.route(ofSession: id) {
            case .local: return self.openPanels.actions.agentCatalogList
            case .remote(let host): return host.agentCatalog.list
            case .unavailable: return .init()
            }
        }
        openPanels.ttsService = shared.ttsService
        // Started only once a project runs in the engine.
        engineService.onPresentationChange = EngineAnnouncements.observer { [weak self] in
            self?.openPanels.actions.localEngineDisplayName
        }
        macEngines.installLocal(EngineSessionHost(service: engineService))
        openPanels.engineHost = macEngines.localHost
        startEngineAlerts()
        configureAlertActions()
        openPanels.engineGitDiffs = gitFiles.gitDiffs
        // The engine's device rpcs for the Mac.
        let endVoice: @MainActor (UUID) -> Bool = { [weak actionDispatcher] sessionId in
            actionDispatcher?.endVoiceModeByAgent(session: sessionId) ?? false
        }
        engineService.deviceRPCHandler = EngineDeviceRPCHandler(actions: deviceActions, web: makeWebRPCs(),
                                                                endVoice: endVoice) { [weak self] id in
            guard let manager = self?.openPanels else { return false }
            return manager.sidebar.sessions.contains { $0.id == id } || manager.mounted.contains { $0.id == id }
        }
        // Find Claude Code at launch, for its MCP configuration.
        Task { @MainActor [agentDetector] in
            await agentDetector.detect()
        }


        // Configure ActionDispatcher callbacks
        configureActionDispatcher()

        configureFSMDebugCapture()

        // VoiceManager and TTS are observed to update AppState.
        actionDispatcher.ttsService = shared.ttsService
        actionDispatcher.voiceManager = shared.voiceManager
        actionDispatcher.feedbackSounds = shared.feedbackSounds
        actionDispatcher.chatEventHandler = shared.chatEventHandler

        // The FSM sends a transcription through its .sendToAgent effect, the adapter's
        // onTranscriptionReady and the dispatcher's.

        let draftsOf: (UUID) -> ChatDrafts<UUID>? = { [weak self] id in
            guard let self else { return nil }
            return self.appState.sessionEngines[id].flatMap { self.macEngines.remoteDrafts[$0] } ?? self.chatDrafts
        }
        actionDispatcher.promptDrafts = draftsOf
        actionDispatcher.onKeepDictation = { draftsOf($0)?.append($1, for: $0) }
        actionDispatcher.onTranscriptionReady = { [weak self] text, isVoice in
            guard let self = self else { return }

            if let id = self.macEngines.shownSessionId, let drafts = draftsOf(id) {
                let session = self.appState.observedSession(for: id)
                if session.imageDraft.handleDictation(text, session: session, isVoice: isVoice, drafts: drafts,
                                                       annotation: self.annotationService, dispatcher: self.actionDispatcher) { return }
            }

            // The shown session may be a remote engine's (it is not one of `MacOpenPanels`'s):
            // its connection shows the prompt and sends it to that engine. While one is on
            // screen nothing falls back to a local session, even with no active session, and
            // a dictation for an offline engine waits for it in the session feed.
            switch self.macEngines.sendDictation(text, isVoice: isVoice) {
            case .remote, .waiting:
                return
            case .local:
                break
            }
            // A removed pairing leaves no active id. Never use the first running local session.
            guard let sessionId = self.openPanels.selection.activeSessionId else { return }
            self.openPanels.sendLocalPrompt(text, to: sessionId, isVoice: isVoice)
        }

        // The user switched session mid-sentence: the text goes to the session it was said in.
        // Not through onTranscriptionReady, which uses the active one.
        actionDispatcher.voiceFSMAdapter?.onSpeechInterruptedBySessionSwitch = { [weak self] originSessionId, text in
            guard let self = self else { return }
            if self.macEngines.sendPrompt(text, to: originSessionId, isVoice: true) { return }
            self.openPanels.sendLocalPrompt(text, to: originSessionId, isVoice: true)
        }

        // A permission answer goes to the session's engine (`permission.answer`), a card's
        // option with its id.
        let answerPermission: (UUID, Bool, Bool, String?) -> Void = { [weak self] sessionId, granted, always, optionId in
            guard let self = self else { return }
            if self.macEngines.respondPermission(sessionId: sessionId, granted: granted, always: always,
                                                 optionId: optionId) { return }
            self.openPanels.engineHost?.list?.actionFeed(for: sessionId)?.respondPermission(sessionId: sessionId, granted: granted, always: always, optionId: optionId)
        }
        actionDispatcher.onRespondPermission = { answerPermission($0, $1, $2, nil) }
        actionDispatcher.onRespondPermissionOption = { answerPermission($0, $1, $2, $3) }

        // AskUserQuestion: each answer goes to the engine (`question.answer`).
        actionDispatcher.onAnswerAskUserQuestion = { [weak self] sessionId, questionIndex, optionIndex in
            guard let self = self else { return }
            if self.macEngines.answerQuestion(sessionId: sessionId, questionIndex: questionIndex, optionIndex: optionIndex) { return }
            self.openPanels.engineHost?.list?.actionFeed(for: sessionId)?
                .answerQuestion(sessionId: sessionId, questionIndex: questionIndex, optionIndex: optionIndex)
        }

        // Configure FeedbackSounds with weak references
        shared.feedbackSounds.voiceManager = shared.voiceManager
        shared.feedbackSounds.ttsService = shared.ttsService
        shared.feedbackSounds.appState = appState

        actionDispatcher.configureFSMServices(
            voiceManager: shared.voiceManager,
            ttsService: shared.ttsService,
            feedbackSounds: shared.feedbackSounds
        )

        // Voice mode between this Mac and the engine's devices (`voice.handoff`). Its adapter
        // exists by now; the engine's connection is given to it when it is made.
        engineService.voiceHandoff = MacVoiceHandoff(dispatcher: actionDispatcher, appState: appState)

        // The FSM adapter reads the session's last message aloud, among other things.
        appState.onActiveSessionChanged = { [weak self] oldSessionId, newSessionId in
            guard let self = self else { return }
            self.actionDispatcher.voiceFSMAdapter?.handleSessionChanged(from: oldSessionId, to: newSessionId)
        }

        actionDispatcher.onBackgroundSessionFinished = { [weak self] _ in
            self?.playBackgroundSessionReadyToneIfEnabled()
        }

        // Configure keyboard monitor for Escape key to skip TTS
        configureKeyboardMonitor()
    }

    // MARK: - Keyboard Monitor

    /// Plays a chime when a session other than the active one finishes, if the setting is on and
    /// voice mode too.
    private func playBackgroundSessionReadyToneIfEnabled() {
        guard CloudSettingsService.shared.backgroundSessionReadyTone else { return }
        guard appState.voiceFSMState != .inactive else { return }
        guard !appState.isSpeakerMuted else { return }
        // Not while the user speaks or over the TTS: with the mic open the chime would get into the
        // utterance or trigger the VAD, since this callback skips the FSM's sequencing of tones.
        switch appState.voiceFSMState {
        case .capturing, .transcribing:
            Logger.macServices.debug("Campanita de sesión de fondo suprimida: usuario hablando")
            return
        default:
            break
        }
        guard !shared.ttsService.isSpeaking else {
            Logger.macServices.debug("Campanita de sesión de fondo suprimida: TTS activo")
            return
        }
        shared.feedbackSounds.playSessionDoneTone()
    }

    /// The engine's wake holds Koe's digests while the user talks with Koe by voice here.
    private func configureVoiceExchange() {
        let exchange = VoiceExchangeReporter { [weak self] report in
            let client = await MainActor.run { [weak self] in self?.openPanels.engineHost?.client }
            await VoiceExchangeReporter.send(report, on: client)
        }
        exchange.follow(appState)
        voiceExchange = exchange
    }

    /// Escape for the voice conversation (VoiceEscapeKey), seen before any view gets it.
    private func configureKeyboardMonitor() {
        keyboardMonitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
            guard let self = self else { return event }

            // Escape
            guard event.keyCode == 53 else { return event }

            // The same rule as the iPad's and the iPhone's (VoiceEscapeKey): skipping the reading
            // and cancelling the capture keep the key; a denied permission or a cancelled turn let
            // it go on to the terminal, so the CLI sees it too.
            return self.actionDispatcher.handleVoiceEscapeKey(keyReachesAgent: true) ? nil : event
        }
    }

    // MARK: - FSM Control

    public var activeVoiceController: VoiceConversationController? {
        actionDispatcher.activeVoiceController
    }

    public var voiceFSMAdapter: VoiceServicesAdapter? {
        actionDispatcher.voiceFSMAdapter
    }

    // MARK: - FSM Debug

    private func configureFSMDebugCapture() {
        fsmDebugAggregator.onCaptureChanged = { [weak self] enabled in
            self?.installLocalFSMDebugSinks(enabled: enabled)
        }
    }

    /// Connects this Mac's state machines to the aggregator, or disconnects them.
    private func installLocalFSMDebugSinks(enabled: Bool) {
        let audioController = shared.audioCapture.routeController
        guard enabled else {
            audioController.onDebugEvent = nil
            voiceFSMAdapter?.debugEventSink = nil
            ViewDebugRelay.sink = nil
            return
        }

        let deviceName = MacComputerName.current
        let sink: (FSMDebugEvent) -> Void = { [weak self] event in
            self?.fsmDebugAggregator.append([event.withDevice(deviceName)])
        }
        audioController.onDebugEvent = sink
        voiceFSMAdapter?.debugEventSink = sink
        ViewDebugRelay.sink = sink
    }

    // MARK: - Lifecycle

    /// Starts the engines' connections. Only the first call does anything.
    func startServices() async {
        guard !servicesStarted else { return }
        servicesStarted = true
        // Every paired remote engine connects from launch, without waiting for the local one.
        macEngines.ownEngine = { [weak self] in self?.ownEngine() ?? .init() }
        // No remote engine's name reads as this Mac's engine's (its notifications' subtitle).
        macEngines.localEngineName = { [weak self] in
            self?.openPanels.actions.localEngineDisplayName
        }
        macEngines.localEngineColor = { [weak self] in
            self?.openPanels.engineHost?.engineName.color
        }
        macEngines.localEngineMachine = { [weak self] in
            self?.openPanels.engineHost?.engineName.machine
        }
        // Every remote engine's session events reach the one dispatcher; the actions go back
        // by each session's engine (the sinks in `configureActionDispatcher`).
        macEngines.dispatcher = actionDispatcher
        // One set of Web tab pages: a remote session's page lives next to the local ones.
        macEngines.webPages = webPages
        // A remote engine's Tailcat address goes through this Mac's engine (`remote.forward`).
        let engineService = engineService
        macEngines.localPresentation = { engineService.presentation }
        macEngines.localEngine = { try await engineService.engine() }
        macEngines.browser.hidesService = { [weak self] name in self?.engineLocalNetwork.announcedName == name }
        if !TestHost.isActive { macEngines.start() }

        Logger.macServices.info("Services started")
    }

    /// The engine at launch, even without projects, since Koe needs it.
    func prepareEngineAtLaunch() async {
        await engineService.prepareAtLaunch()
        // Koe is the engine's on every launch; a failure stays in the band.
        _ = try? await openPanels.ensureEngineKoe(atLaunch: true)
    }

    func stopServices() {
        servicesStarted = false

        if let monitor = keyboardMonitor {
            NSEvent.removeMonitor(monitor)
            keyboardMonitor = nil
        }
    }

    // MARK: - New Architecture Configuration

    private func configureActionDispatcher() {
        // A prompt goes to the session's engine (`session.send`).
        actionDispatcher.onSendPrompt = { [weak self] sessionId, text, isVoice in
            guard let self else { return }
            // A remote engine's session first: the local path only knows the local engine's.
            if self.macEngines.sendPrompt(text, to: sessionId, isVoice: isVoice) { return }
            self.openPanels.sendLocalPrompt(text, to: sessionId, isVoice: isVoice)
        }

        actionDispatcher.onRetryPrompt = { [weak self] sessionId, messageId in
            guard let self else { return }
            if self.macEngines.retryPrompt(messageId, in: sessionId) { return }
            self.openPanels.engineHost?.list?.actionFeed(for: sessionId, retry: messageId)?.retryPrompt(messageId, in: sessionId)
        }

        actionDispatcher.onCancelExecution = { [weak self] sessionId in
            guard let self else { return }
            if self.macEngines.cancel(sessionId: sessionId) { return }
            self.openPanels.engineHost?.list?.actionFeed(for: sessionId)?.cancel(sessionId: sessionId)
        }

        actionDispatcher.sessionLookup = { [weak self] agentSessionId in
            self?.openPanels.runningSession(forAgentId: agentSessionId)?.id
        }

        actionDispatcher.onAssociateAgentSession = { [weak self] sessionId, agentSessionId in
            self?.openPanels.associateAgentSession(sessionId, agentSessionId: agentSessionId)
        }
    }

    private var cancellables = Set<AnyCancellable>()

}

extension MacOSServices {
    /// Clears the session's web view: the device that opens or navigates next fills it again.
    func clearWebViewEverywhere(_ sessionId: UUID) {
        appState.updateSession(sessionId) { session in
            session.webViewURL = nil
            session.webViewTitle = nil
            session.webViewPresentation = nil
        }
    }

    /// The web preview's device rpcs over the sessions' Web tab, with the same logic as the
    /// iPhone and iPad: the engine keeps the page in the session's `web_view`.
    func makeWebRPCs() -> HostDeviceRPCs {
        let engine = engineService
        let rpcs = HostDeviceRPCs(
            offersLoopbackTunnel: nil,
            setWebView: { sessionId, webView in
                do {
                    _ = try await engine.engine().call(
                        RPCMethods.SessionSetWebView.self,
                        .init(sessionID: EngineID.wire(sessionId), webView: webView), timeout: .seconds(5))
                } catch {
                    Logger.engine.info("session.set_web_view failed: \(String(describing: error), privacy: .public)")
                }
            },
            selectSession: { _ in })
        rpcs.sinks = MacWebSinks(pages: webPages) { [weak self] sessionId, url, title, presentation in
            self?.appState.pendingWebView = AppState.WebViewRequest(url: url, title: title, sessionId: sessionId,
                                                                    presentation: presentation)
        }
        return rpcs
    }

    /// Closes the session's Web tab, and the page on the other devices too.
    func closeWebPage(_ sessionId: UUID) {
        webPages.close(sessionId)
        let engine = engineService
        Task {
            do {
                _ = try await engine.engine().call(RPCMethods.SessionSetWebView.self,
                                                   .init(sessionID: EngineID.wire(sessionId)))
            } catch {
                Logger.engine.info("session.set_web_view failed: \(String(describing: error), privacy: .public)")
            }
        }
    }

    /// The device tools' shared logic, over the app's sinks and sessions.
    func makeDeviceActions() -> MacDeviceActions {
        MacDeviceActions(
            sinks: SystemMacDeviceSinks(),
            sessionDirectory: { [weak self] id in
                self?.openPanels.mounted.first(where: { $0.id == id })?.workingDirectory
            },
            listsSession: { [weak self] id in
                self?.openPanels.sidebar.sessions.contains { $0.id == id } ?? false
            },
            clearWebView: { [weak self] id in self?.clearWebViewEverywhere(id) })
    }
}

extension MacOSServices {
    /// What a running session is in the middle of, or nil when it is idle.
    func busyReason(_ snapshot: SessionSnapshot?) -> String? {
        guard let snapshot else { return nil }
        if snapshot.pendingAskUserQuestion != nil { return "waiting for the user to answer a question" }
        if snapshot.isWaitingPermission { return "waiting for the user to grant a permission" }
        if snapshot.isCompacting { return "compacting its context" }
        if snapshot.isProcessing { return "working on a turn" }
        if snapshot.hasActiveSubagents { return "running subagents" }
        return nil
    }
}

extension MacOSServices {
    /// This Mac's engine, as a pairing must not take it for a remote one: its `engine_id`, and
    /// the SPKI of its certificate (the app's old server identity, which the engine imported,
    /// and the `fp` of an open «Pair device» window).
    func ownEngine() -> EnginePairingFlow.OwnEngine {
        var own = EnginePairingFlow.OwnEngine()
        if case .connected(let info) = engineService.state { own.engineId = info.engineID }
        if let link = enginePairing.window?.link, let parsed = try? PairingLink(parsing: link) {
            own.spkiFingerprints.insert(parsed.fingerprint)
        }
        if case .present(let identity) = CertificateService().lookUpIdentity(),
           let der = EngineDeviceIdentity(identity).certificateDER,
           let fingerprint = PairingLink.spkiFingerprint(ofCertificateDER: der) {
            own.spkiFingerprints.insert(fingerprint)
        }
        return own
    }
}
