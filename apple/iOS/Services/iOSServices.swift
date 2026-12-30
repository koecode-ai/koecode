// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Container for iOS-specific services.

import Foundation
import ActivityKit
import Combine
import UIKit
import os

struct PhoneSessionOrder {
    var recent: [String] = []

    mutating func record(_ key: String) {
        recent.removeAll { $0 == key }
        recent.append(key)
    }

    func pages(_ active: [UUID], key: (UUID) -> String) -> [UUID] {
        // Until engine ownership arrives, several pages can share a key. Keep their list order.
        var open = Dictionary(grouping: active, by: key)
        let touched = recent.flatMap { open.removeValue(forKey: $0) ?? [] }
        let seen = Set(touched)
        return active.filter { !seen.contains($0) } + touched
    }
}

/// Container of the iOS services.
@MainActor
@Observable
public class iOSServices {

    // MARK: - Dependencies (from SharedServices)

    public let shared: SharedServices

    let storeUpdate = StoreUpdate()

    /// The unsent text of each session's chat bar, kept while the app runs.
    let chatDrafts = ChatDrafts<UUID>()

    /// The panels of each session on the iPad, as this device left them: never in the engine.
    let panelLayouts = PanelLayoutStore()

    // MARK: - State and actions

    /// The app's central state.
    public let appState: AppState

    /// Runs the app's actions.
    public let actionDispatcher: ActionDispatcher

    // MARK: - Network

    /// One connection (KoeWire over TCP + mutual TLS) per paired engine, each with the registries
    /// the tabs read; the views take the focused one from the environment.
    let activeHost: HostConnections
    /// What the agent's device tools do on this device (clipboard, notification, web view).
    private let deviceSinks: IOSDeviceSinks
    var hostConnection: HostConnection? { activeHost.connection }
    /// The engine whose projects and sessions the lists show alone, chosen on the strip above
    /// them; nil shows every engine's together. For this run only: the lists open on all.
    var engineListFilter: UUID?
    /// The device's path and connectivity.
    let network = HostNetworkMonitor()
    private let connectionTrace = EngineConnectionTrace()
    /// Tells the active Mac's engine while the user talks with Koe by voice here.
    @ObservationIgnored private var voiceExchange: VoiceExchangeReporter?

    // MARK: - Paired Macs

    /// Registry of paired Macs and choice of the active one.
    let macRegistry: MacRegistry

    /// The KoeWire pairing flow (onboarding and «add another Mac»). One instance: the two screens
    /// never run at once and each resets it with `cancel()` when it appears.
    let pairingFlow: EnginePairingFlow

    // MARK: - Live Activity

    let liveActivityManager: LiveActivityManager

    // MARK: - Apple Watch

    /// WatchConnectivity bridge to the watch app (remote buttons for voice mode).
    let watchBridge: WatchBridge

    // MARK: - Web Annotation

    public let annotationService: AnnotationService

    // MARK: - Session Video Recording

    /// Records the screen on video during a take. `init` registers it in the shared
    /// hook, so ActionDispatcher and VoiceServicesAdapter start and stop it together
    /// with the take's audio.
    let sessionVideoRecorder = SessionVideoRecorder()

    // MARK: - Live Video Source

    /// Live video box (back or front camera, glasses) during a take. `init`
    /// registers it in the shared hook, so VoiceServicesAdapter turns it off when
    /// recording mode ends.
    public let liveVideoSourceManager = LiveVideoSourceManager()

    // MARK: - Initialization

    public init(shared: SharedServices) {
        self.shared = shared

        self.appState = AppState()
        self.actionDispatcher = ActionDispatcher(state: appState)
        AppStateOverlayHook.appState = appState

        // ChatEventHandler needs the state.
        shared.configure(appState: appState)

        // Paired Macs. A demo scene has a registry of its own and no push channel, and keeps the push
        // secrets of the user's engines, which it does not list.
        let demo = Self.isDemoLaunch
        self.macRegistry = MacRegistry(certificateService: shared.certificateService,
                                       pushRegistrar: demo ? nil : .shared, storage: Self.registryStorage)
        // Without Pro one engine is shown and connected; the others stay paired, out of view.
        macRegistry.follow(ProAccount.shared)
        // Push secrets of engines unpaired while the app was not running go.
        if !demo {
            let pairedEngines = Set(macRegistry.macs.compactMap(\.engineId))
            Task { await PushRegistrar.shared.retain(engineIDs: pairedEngines) }
        }
        self.pairingFlow = Self.makePairingFlow(certificateService: shared.certificateService,
                                                macRegistry: macRegistry)

        // Web preview stores of engines forgotten while still in use, before any preview opens.
        Task { await WebPreviewDataStore.removeLeftovers() }

        // Network
        self.activeHost = HostConnections(appState: appState)
        self.deviceSinks = IOSDeviceSinks(appState: appState) { [weak actionDispatcher] sessionId in
            actionDispatcher?.endVoiceModeByAgent(session: sessionId) ?? false
        }

        // Live Activity
        self.liveActivityManager = LiveActivityManager()

        // Apple Watch
        self.watchBridge = WatchBridge()

        // Web Annotation
        self.annotationService = AnnotationService()

        if UIDevice.current.userInterfaceIdiom == .phone {
            pager.recent = UserDefaults.standard.stringArray(forKey: "recentPhoneSessions") ?? []
            appState.onUserInteraction = { [weak self] id in
                self?.recordInteraction(EngineID.wire(id), engine: self?.appState.sessionEngines[id])
            }
        }

        // Configure cross-references
        configureServices()
        configureHostConnection()
        configureVoiceExchange()
        configureNotificationTaps()
        followPushAccount()
        followBackgroundNeed()
    }

    private var pager = PhoneSessionOrder()

    // A session's local alias can depend on which engine connected first.
    private func pagerKey(_ session: String, engine: UUID?) -> String {
        (engine?.uuidString ?? "") + "/" + session.lowercased()
    }

    private func recordInteraction(_ session: String, engine: UUID?) {
        guard UIDevice.current.userInterfaceIdiom == .phone else { return }
        let key = pagerKey(session, engine: engine)
        guard pager.recent.last != key else { return }
        pager.record(key)
        UserDefaults.standard.set(pager.recent, forKey: "recentPhoneSessions")
    }

    var pagerSessionIds: [UUID] {
        var ids = appState.runningSessionIds
        // Keep the open chat on screen while its agent starts.
        if let id = appState.activeSessionId, !ids.contains(id) { ids.append(id) }
        return pager.pages(appState.idsInActiveListOrder(ids)) {
            pagerKey(EngineID.wire($0), engine: appState.sessionEngines[$0])
        }
    }

    /// Times a notification opened a session: the iPhone shows its chat with nothing pushed over
    /// it, even when that session was the one already open.
    private(set) var sessionRevealCount = 0

    /// Answering from the engines' alerts, and opening what they name, on their engine.
    private func configureNotificationTaps() {
        // An answer does not bring the app to the foreground, where its connections are down
        // with no voice: the answer brings its engine's up and closes it again when through.
        let wake = AlertReplyWake(AlertReplyWake.Operations(
            bringUp: { [weak self] engineID in self?.bringUpForAnswer(engineID: engineID) },
            letGo: { [weak self] in self?.finishReplies() },
            beginBackgroundTask: { [weak self] in
                self?.beginReplies()
                return { [weak self] in self?.releaseTaskIfIdle() }
            }))
        NotificationDelegate.shared.responder = AlertReplyResponder(
            engine: { [weak self] engineID in
                await MainActor.run { wake.begin(engineID: engineID) }
                guard let client = await self?.connection(ofEngine: engineID)?.client else { return nil }
                return await client.untilConnected(timeout: .seconds(20)) ? client : nil
            },
            finished: { _ in await MainActor.run { wake.end() } },
            onAnswer: { [weak self] answer in
                switch answer.call {
                case .permission(let id, _, _), .question(let id, _, _):
                    guard let mac = self?.macRegistry.visibleMacs.first(where: { $0.engineId == answer.engineID }) else { return }
                    self?.recordInteraction(id, engine: mac.id)
                case .decision: break
                }
            })
        NotificationDelegate.shared.open = { [weak self] target in
            guard let self, let target else { return }
            self.openAlertTarget(target)
        }
        // «Lo que te espera»: a row opens what its notification would, and an escalation's
        // detail reads the decisions of its own engine, focused or not.
        let navigation = WaitingNavigation.shared
        navigation.opener = { [weak self] target in self?.openAlertTarget(target) }
        navigation.showList = {
            UserDefaults.standard.set(SharedSessionListFilter.inbox.rawValue, forKey: "sessionListFilter")
        }
        navigation.decision = { [weak self] key in
            guard let self, let id = UUID(uuidString: key.decisionID) else { return nil }
            return self.activeHost.decision(id, engineID: key.engineID)
        }
    }

    /// An answer from a notification needs its engine: the network is watched and that engine's
    /// tunnel and connection come up, as in the foreground. One already up stays as it is.
    private func bringUpForAnswer(engineID: String) {
        guard backgroundRule.replying,
              let mac = macRegistry.visibleMacs.first(where: { $0.engineId == engineID }) else { return }
        network.start()
        syncConnections(request: .notification)
        (activeHost.connections[mac.id]?.configuration.tunnel as? EngineTunnelGate)?.resume()
        refreshEndpoints()
        activeHost.connections[mac.id]?.connectIfNeeded(request: .notification)
    }

    private func beginReplies() {
        prepareBackgroundTask()
        let background = UIApplication.shared.applicationState == .background
        guard !background || assertion != .invalid else { return }
        backgroundRule.beginReply(backgroundLaunch: background)
    }

    private func finishReplies() {
        apply(backgroundRule.endReply())
    }

    @ObservationIgnored private var assertion: UIBackgroundTaskIdentifier = .invalid
    @ObservationIgnored private var timer: Task<Void, Never>?
    @ObservationIgnored private var closing: [Task<Void, Never>] = []
    // SwiftUI can defer view updates until after suspension. Unload the document
    // synchronously before taking its listeners down.
    let previewAvailability = CurrentValueSubject<Bool, Never>(true)

    func prepareBackgroundTask() {
        guard assertion == .invalid else { return }
        assertion = UIApplication.shared.beginBackgroundTask(withName: "EngineConnections") { [weak self] in
            guard let self else { return }
            self.timer?.cancel()
            self.timer = nil
            self.apply(self.backgroundRule.expire())
            self.logBackgroundVoice("task expired")
            self.endAssertion()
        }
    }

    private func endAssertion() {
        guard assertion != .invalid else { return }
        closing = []
        let id = assertion
        assertion = .invalid
        UIApplication.shared.endBackgroundTask(id)
    }

    private func releaseTaskIfIdle() {
        guard !backgroundRule.needsTask, assertion != .invalid else { return }
        guard !closing.isEmpty else { return endAssertion() }
        let id = assertion
        Task { [weak self, closing] in
            for request in closing { await request.value }
            guard let self, self.assertion == id, !self.backgroundRule.needsTask else { return }
            self.endAssertion()
        }
    }

    /// The connection of a paired engine by its `engine_id`.
    private func connection(ofEngine engineID: String) -> HostConnection? {
        guard let mac = macRegistry.visibleMacs.first(where: { $0.engineId == engineID }) else { return nil }
        return activeHost.connections[mac.id]
    }

    /// The session's chat on its engine (Koe's chat for a message of Koe's), the plan in its
    /// project's main session, or the escalation's detail in «Lo que te espera».
    private func openAlertTarget(_ target: AlertTarget) {
        switch target {
        case .session(let engineID, let sessionID):
            guard let connection = connection(ofEngine: engineID),
                  let id = EngineSessionAliases.shared.local(sessionID, engine: connection.engineId) else { return }
            reveal(id, on: connection)
        case .plan(let engineID, let planID, let projectID):
            guard let connection = connection(ofEngine: engineID), let planId = UUID(uuidString: planID),
                  let projectId = projectID.flatMap(EngineID.app),
                  let main = appState.projects.first(where: { $0.id == projectId })?.mainSessionId else { return }
            connection.projectData.planSelection.selectedPlanIds[projectId] = planId
            reveal(main, on: connection)
        case .decision:
            // Its detail in «Lo que te espera».
            WaitingNavigation.shared.open(target)
        case .engine:
            break
        }
    }

    private func reveal(_ sessionId: UUID, on connection: HostConnection) {
        (activeHost.connection(forSession: sessionId) ?? connection).selectSession(sessionId)
        sessionRevealCount += 1
    }

    /// While this device's voice is in an exchange with Koe, the active Mac's engine holds
    /// Koe's notices (`VoiceExchangeReporter`); the report goes to whichever Mac is active.
    private func configureVoiceExchange() {
        let exchange = VoiceExchangeReporter { [weak self] report in
            let client = await MainActor.run { [weak self] in self?.hostConnection?.client }
            await VoiceExchangeReporter.send(report, on: client)
        }
        exchange.follow(appState)
        voiceExchange = exchange
    }

    // MARK: - Configuration

    private func configureServices() {
        // Configure ActionDispatcher with chat and voice services
        actionDispatcher.chatEventHandler = shared.chatEventHandler
        actionDispatcher.ttsService = shared.ttsService
        actionDispatcher.voiceManager = shared.voiceManager
        // The closing tone of a voice mode the agent turns off.
        actionDispatcher.feedbackSounds = shared.feedbackSounds

        // Configure Voice FSM with services (same as macOS)
        // This enables the FSM to control voice state transitions
        actionDispatcher.configureFSMServices(
            voiceManager: shared.voiceManager,
            ttsService: shared.ttsService,
            feedbackSounds: shared.feedbackSounds
        )

        // The prompt, the permission and question answers and the cancel go out by the
        // active host's connection, which wires them when it is prepared
        // (`configureHostConnection`).

        // Wire ActionDispatcher Live Activity updates
        actionDispatcher.onLiveActivityUpdate = { [weak self] stateString, message in
            guard let self = self else { return }
            guard let state = VoiceActivityAttributes.VoiceState(rawValue: stateString),
                  let id = self.appState.activeSessionId,
                  self.liveActivityManager.currentActivity?.attributes.sessionId == id.uuidString else { return }
            self.liveActivityManager.update(
                state: state, message: message, micMuted: self.appState.isMicMuted,
                permissionRequestId: state == .permission ? self.appState.activeSession?.pendingPermissionRequestId : nil)
        }

        // A hardware keyboard's Escape, as on the Mac (VoiceEscapeKey): skips the reading, cancels
        // the capture or cancels the user's turn. The view with the keyboard gets the key too, and
        // a permission waiting is the terminal's to deny with it.
        HardwareKeyboard.shared.onEscape = { [weak self] in
            _ = self?.actionDispatcher.handleVoiceEscapeKey(keyReachesAgent: false)
        }

        // Wire Live Activity intent actions (Dynamic Island buttons)
        LiveActivityActions.onControl = { [weak self] control, sessionId in
            self?.actionDispatcher.handleLiveActivityControl(control, sessionId: sessionId)
        }

        // Same mapping as the Dynamic Island's intents.
        watchBridge.appState = appState
        watchBridge.activeHost = activeHost
        watchBridge.macRegistry = macRegistry
        watchBridge.commands = WatchCommandRelay(
            appState: appState,
            dispatcher: actionDispatcher,
            connection: { [weak self] in self?.hostConnection },
            connectIfNeeded: { [weak self] in self?.connectIfNeeded(request: .watch) },
            isAppActive: { UIApplication.shared.applicationState == .active }
        )
        watchBridge.start()

        // Voice handoff between devices over the active host (`voice.handoff`).
        // Voice turned on with no host yet (right after launch) is announced by the next
        // host's connection once it authenticates, so the other device with voice on still
        // stops even if the sequential handoff could not happen.
        actionDispatcher.voiceFSMAdapter?.onVoiceActivated = { [weak self] in
            guard let self else { return }
            if let connection = self.hostConnection {
                connection.voice.announceActive()
            } else {
                self.pendingVoiceActiveAnnounce = true
            }
        }

        // Sequential handoff: the other devices release the audio before voice turns on here.
        actionDispatcher.voiceFSMAdapter?.onHandoffRequest = { [weak self] in
            self?.hostConnection?.voice.requestHandoff() ?? false
        }

        SessionVideoRecordingHook.recorder = sessionVideoRecorder

        LiveVideoSourceHook.manager = liveVideoSourceManager

        // Configure FeedbackSounds with weak references
        shared.feedbackSounds.voiceManager = shared.voiceManager
        shared.feedbackSounds.ttsService = shared.ttsService
        shared.feedbackSounds.appState = appState

        // Voice follows the active session.
        appState.onActiveSessionChanged = { [weak self] oldSessionId, newSessionId in
            guard let self = self else { return }
            if let adapter = self.actionDispatcher.voiceFSMAdapter {
                adapter.handleSessionChanged(from: oldSessionId, to: newSessionId)
                let oldId = oldSessionId?.uuidString.prefix(8) ?? "nil"
                let newId = newSessionId?.uuidString.prefix(8) ?? "nil"
                Logger.iOSServices.info("Session changed: \(oldId, privacy: .public) -> \(newId, privacy: .public)")
            }
        }

        // Tone when a background session finishes processing.
        actionDispatcher.onBackgroundSessionFinished = { [weak self] _ in
            self?.playBackgroundSessionReadyToneIfEnabled()
        }
        if UIDevice.current.userInterfaceIdiom == .phone {
            actionDispatcher.showsActiveSession = { [weak self] in self?.hostConnection?.userWantsSessionList != true }
        }
    }

    /// Voice turned on with no host: the next host's connection announces it once it
    /// authenticates (see the wiring of `onVoiceActivated`).
    private var pendingVoiceActiveAnnounce = false

    // MARK: - Background feedback

    /// Plays a chime when a session other than the active one finishes processing,
    /// if the setting is on and voice is active.
    private func playBackgroundSessionReadyToneIfEnabled() {
        guard CloudSettingsService.shared.backgroundSessionReadyTone else { return }
        guard appState.voiceFSMState != .inactive else { return }
        guard !appState.isSpeakerMuted else { return }
        // Same guard as the Mac: this tone bypasses the FSM's tone sequencing,
        // so with the mic open it lands inside the user's utterance.
        switch appState.voiceFSMState {
        case .capturing, .transcribing:
            Logger.iOSServices.debug("Background session chime suppressed: user speaking")
            return
        default:
            break
        }
        guard !shared.ttsService.isSpeaking else {
            Logger.iOSServices.debug("Background session chime suppressed: TTS playing")
            return
        }
        shared.feedbackSounds.playSessionDoneTone()
    }

    // MARK: - Host connection

    /// The voice callbacks of a new host's connection. An `active` notice still
    /// pending (no host yet, or the host being left had not authenticated) moves to it.
    private func configureVoiceHandoff(_ voice: HostVoiceHandoff) {
        voice.onStopForHandoff = { [weak self] in self?.actionDispatcher.stopVoiceModeForHandoff() }
        voice.onStopVoice = { [weak self] in self?.actionDispatcher.dispatch(.stopVoiceMode) }
        voice.onResponse = { [weak self] in self?.actionDispatcher.voiceFSMAdapter?.handoffResponseReceived() }
        voice.isVoiceActive = { [weak self] in self?.appState.isVoiceModeActive ?? false }
        if pendingVoiceActiveAnnounce || hostConnection?.voice.hasPendingActive == true {
            pendingVoiceActiveAnnounce = false
            voice.announceActive()
        }
    }

    private func configureHostConnection() {
        activeHost.prepare = { [weak self] connection in
            guard let self else { return }
            EngineAnnouncements.prepare(connection, in: self.activeHost) { [weak self] id in
                guard let self, self.macRegistry.visibleMacs.contains(where: { $0.id == id }) else { return nil }
                return self.engineName(id)
            }
            // Every engine's session events reach the state machines and the notifications.
            connection.attachEvents(to: self.actionDispatcher)
            connection.deviceSinks = self.deviceSinks
            // The engine's alerts, of every paired engine; the subtitle names the engine when
            // there are several.
            let registry = self.macRegistry
            connection.onAlerts = { list in
                let several = await MainActor.run { registry.visibleMacs.count > 1 }
                await EngineAlertPresenter.shared.present(list, namesEngine: several)
            }
            self.configureVoiceHandoff(connection.voice)
            if let macId = connection.engineId {
                connection.remembersWelcomes(in: self.macRegistry, macId: macId)
                // A session its engine removed, wherever, leaves no panels behind. Only an
                // engine shown here has a connection, so one out of view keeps its sessions'.
                let layouts = self.panelLayouts
                connection.onSessionList = { sessions in
                    layouts.forgetSessions(removedBy: macId.uuidString, listing: sessions)
                }
            }
        }
        activeHost.onFocus = { [weak self] connection in
            self?.routeActions(to: connection)
        }
        // Opening a session of another engine makes it the registry's active one, so Settings
        // and the title follow.
        activeHost.onEngineChosen = { [weak self] engineId in
            guard let self, self.macRegistry.activeMacId != engineId else { return }
            self.macRegistry.activeMacId = engineId
        }
        network.visibleConnections = { [weak self] in
            guard let self else { return [] }
            return self.macRegistry.visibleMacs.compactMap { self.activeHost.connections[$0.id] }
        }
        // A paired engine paired again (it presents another certificate now): a connection
        // with the new pin, for the same entry.
        pairingFlow.onSaved = { [weak self] mac in
            guard let self, self.activeHost.connections[mac.id] != nil else { return }
            self.openHost(for: mac.id, request: .pairing)
        }
        followPairedMacs()
    }

    /// The dispatcher's actions: those without a session (a prompt, voice) go to the focused
    /// engine, those about a session to that session's engine.
    private func routeActions(to focused: HostConnection) {
        focused.attach(dispatcher: actionDispatcher)
        TerminalOverlaySourceHook.host = focused
        let engines = activeHost
        let owner: (UUID) -> HostConnection? = { [weak engines, weak focused] sessionId in
            engines?.connection(forSession: sessionId) ?? focused
        }
        appState.sessionCatalog = { owner($0)?.agentCatalog.list ?? .init() }
        actionDispatcher.onRespondPermission = { sessionId, granted, always in
            owner(sessionId)?.respondPermission(sessionId: sessionId, granted: granted, always: always)
        }
        actionDispatcher.onRespondPermissionOption = { sessionId, granted, always, optionId in
            owner(sessionId)?.respondPermission(sessionId: sessionId, granted: granted, always: always, optionId: optionId)
        }
        actionDispatcher.onAnswerAskUserQuestion = { sessionId, questionIndex, optionIndex in
            owner(sessionId)?.answerQuestion(sessionId: sessionId, questionIndex: questionIndex, optionIndex: optionIndex)
        }
        actionDispatcher.onCancelExecution = { sessionId in
            owner(sessionId)?.cancelExecution(sessionId: sessionId)
        }
        actionDispatcher.onRetryPrompt = { sessionId, messageId in
            owner(sessionId)?.retryPrompt(messageId, in: sessionId)
        }
        annotationService.state = appState
        actionDispatcher.promptDrafts = { [weak self] _ in self?.chatDrafts }
        actionDispatcher.onKeepDictation = { [weak self] in self?.chatDrafts.append($1, for: $0) }
        actionDispatcher.onTranscriptionReady = { [weak self, weak focused] text, isVoice in
            guard let self, let focused, let id = self.appState.activeSessionId else { return }
            let session = self.appState.observedSession(for: id)
            if session.imageDraft.handleDictation(text, session: session, isVoice: isVoice, drafts: self.chatDrafts,
                                                   annotation: self.annotationService, dispatcher: self.actionDispatcher) { return }
            if isVoice && self.backgroundRule.inBackground {
                Logger.iOSServices.notice("Background voice prompt connected=\(focused.isConnected)")
            }
            focused.sendPrompt(text, isVoice: isVoice)
        }
    }

    /// One connection per paired engine, all at once: a newly paired engine connects, a
    /// forgotten one closes, and the registry's active engine is the focused one.
    private func followPairedMacs() {
        withObservationTracking {
            _ = macRegistry.visibleMacs.map(\.id)
            _ = macRegistry.activeMacId
        } onChange: { [weak self] in
            Task { @MainActor [weak self] in self?.followPairedMacs() }
        }
        syncConnections()
        pushAccountChanged()
    }

    private var pushAccountFollower: AnyCancellable?
    private var lastPushAccount: PushRegistrar.Account?
    private var pushAccountUpdate: Task<Void, Never>?

    /// The push registrar's account side follows the proof and the shown engines: it registers with
    /// the relay only while the account has Pro.
    private func followPushAccount() {
        pushAccountFollower = ProAccount.shared.objectWillChange
            .receive(on: DispatchQueue.main)
            .sink { [weak self] _ in self?.pushAccountChanged() }
        pushAccountChanged()
    }

    private func pushAccountChanged() {
        let certificates = Dictionary(shared.certificateService.trustedDevices.map { ($0.id, $0.certificateDER) },
                                      uniquingKeysWith: { first, _ in first })
        let account = ProEngines.pushAccount(proof: ProAccount.shared.pushProof, shown: macRegistry.visibleMacs,
                                             certificates: certificates)
        guard account != lastPushAccount else { return }
        lastPushAccount = account
        // Chained, so the registrar gets the changes in the order they happened.
        let previous = pushAccountUpdate
        pushAccountUpdate = Task {
            await previous?.value
            await PushRegistrar.shared.account(account)
        }
    }

    /// The connections follow the shown engines (`MacRegistry.visibleMacs`) by difference: only an
    /// engine that leaves the shown set closes and only one that enters it opens, so a change of the
    /// Pro state never touches the earliest-paired engine, which is shown in every state.
    private func syncConnections(request: EngineConnectionTrace.Request = .registry) {
        let activeId = macRegistry.activeMac?.id
        let changes = activeHost.visibilityChanges(in: macRegistry, first: activeId)
        for id in changes.close {
            retireTunnel(of: activeHost.connections[id])
            let leaving = activeHost.remove(id)
            Task { await leaving?.stop() }
        }
        refreshEndpoints()
        for id in changes.open {
            openHost(for: id, request: request)
        }
        if let activeId, activeHost.connections[activeId] != nil, activeHost.focusedId != activeId {
            activeHost.focus(activeId)
        }
        // Nothing paired at all (the last engine forgotten): nothing is left to keep.
        if macRegistry.macs.isEmpty, !activeHost.connections.isEmpty {
            Task { await activeHost.drop() }
        }
    }

    /// A new `HostConnection` for a paired engine, next to the others: this device's identity,
    /// the engine's certificate as the pin, and its hosts in the engine's order. With no host
    /// configured it is still made (the views read it) but does not connect.
    private func openHost(for macId: UUID, request: EngineConnectionTrace.Request) {
        guard let mac = macRegistry.visibleMacs.first(where: { $0.id == macId }) else { return }
        guard let configuration = hostConfiguration(for: mac) else {
            Logger.iOSServices.error("No identity or engine certificate to connect with")
            retireTunnel(of: activeHost.connections[macId])
            Task { await activeHost.close(macId) }
            return
        }
        retireTunnel(of: activeHost.connections[macId])
        activeHost.open(macId, configuration: configuration,
                        connect: backgroundRule.holdsConnections && !isInDemo && hasHosts(mac), request: request)
    }

    private var isInDemo: Bool { Self.isDemoLaunch }

    private static var isDemoLaunch: Bool {
        #if DEBUG
        return ScreenshotDemo.scene != nil
        #else
        return false
        #endif
    }

    /// The app's registry, or the demo scene's (`ScreenshotDemo.prepareStorage`).
    private static var registryStorage: MacRegistryStorage {
        #if DEBUG
        if isDemoLaunch { return .demo }
        #endif
        return .app
    }

    /// The pairing flow with this device's identity (made the first time, one for every Mac),
    /// its name and its `ClientInfo`, saving into the app's registry and pin store.
    static func makePairingFlow(certificateService: CertificateService, macRegistry: MacRegistry) -> EnginePairingFlow {
        var environment = EnginePairingFlow.Environment(
            identity: {
                EngineDeviceIdentity(try certificateService.identityCreatingIfAbsent(
                    commonName: "KoeCode-\(UIDevice.current.name)", hasPairings: macRegistry.hasPairings))
            },
            deviceName: UIDevice.current.name,
            client: HostConnection.deviceClientInfo())
        environment.replaceIdentity = {
            _ = try certificateService.identityCreatingIfAbsent(commonName: "KoeCode-\(UIDevice.current.name)",
                                                                hasPairings: false)
        }
        environment.makeTunnel = { address, key in
            TailcatEngineTunnel(address: address, privateKey: key)
        }
        return EnginePairingFlow(environment: environment, macRegistry: macRegistry, pins: certificateService)
    }

    private func hostConfiguration(for mac: PairedMac) -> HostConnection.Configuration? {
        #if DEBUG
        // The demo's own pin store (`ScreenshotDemo.makeCertificateService`) starts with neither an
        // identity nor the demo Mac's pin, and without them the demo scenes would fall back to
        // onboarding. It never connects, so its own certificate stands in for the Mac's.
        if ScreenshotDemo.scene != nil {
            let certificates = shared.certificateService
            if certificates.getIdentity() == nil {
                _ = try? certificates.generateIdentity(commonName: "KoeCode-Demo")
            }
            if certificates.pinnedCertificate(for: mac.id) == nil, let own = certificates.getOwnCertificateDER() {
                try? certificates.addTrustedDevice(id: mac.id, name: mac.name, certificateDER: own)
            }
        }
        #endif
        guard let identity = shared.certificateService.getIdentity() else { return nil }
        guard var configuration = HostConnection.Configuration(pairedMac: mac, pins: shared.certificateService,
                                                               identity: EngineDeviceIdentity(identity),
                                                               client: HostConnection.deviceClientInfo(),
                                                               pushRegistrar: .shared) else { return nil }
        let credentials = macRegistry.tailcatCredentials
        let id = mac.id
        configuration.connectionTrace = connectionTrace
        configuration.remoteAccess = HostRemoteAccess(nodeKey: { credentials.nodePublicKeyText(for: id) }) { address in
            credentials.setAddress(address, for: id)
        }
        configuration.hasTunnelAddress = { credentials.address(for: id) != nil }
        configuration.tunnel = EngineTunnelGate {
            guard let address = credentials.address(for: id),
                  let key = credentials.nodePrivateKey(for: id) else { return nil }
            return (address, { TailcatEngineTunnel(address: address, privateKey: key) })
        }
        configuration.forgetRemoteRoute = { credentials.removeAll(for: id) }
        return configuration
    }

    /// A host to dial: a local or remote one, or the engine's Tailcat address.
    func hasHosts(_ mac: PairedMac) -> Bool {
        !mac.routes.snapshot.isEmpty
            || macRegistry.tailcatCredentials.address(for: mac.id) != nil
    }

    private func refreshEndpoints() {
        for mac in macRegistry.visibleMacs {
            guard let connection = activeHost.connections[mac.id] else { continue }
            connection.setEndpoints(mac.routes.snapshot, reconnect: false)
        }
    }

    // MARK: - Engines

    /// Works with this engine from now on (Settings): the focus moves to it; the others stay
    /// connected. An engine without connection tries again with its hosts of now.
    public func switchToMac(_ macId: UUID) {
        guard macRegistry.visibleMacs.contains(where: { $0.id == macId }) else { return }
        macRegistry.activeMacId = macId
        syncConnections(request: .user)
        if let connection = activeHost.connections[macId] {
            refreshEndpoints()
            connection.connectIfNeeded(request: .user)
        }
    }

    /// Tries an engine without connection again at once (the list's strip, Settings), with
    /// its hosts of now, without moving the focus: the other engines stay as they are.
    public func connectEngine(_ macId: UUID) {
        guard macRegistry.visibleMacs.contains(where: { $0.id == macId }) else { return }
        syncConnections(request: .user)
        guard let connection = activeHost.connections[macId] else { return }
        refreshEndpoints()
        connection.connectIfNeeded(manual: true)
    }

    /// Forgets an engine from Settings: it gets `device.unpair` and its connection stops for
    /// good; then the pairing goes. The other engines stay connected.
    public func forgetMac(_ macId: UUID) async {
        let gate = activeHost.connections[macId]?.configuration.tunnel as? EngineTunnelGate
        await activeHost.forget(macId)
        await gate?.retire()
        await macRegistry.remove(id: macId)
        syncConnections()
    }

    /// Discards the state synced from the engines.
    public func resetMacSyncedState() {
        appState.resetForMacSwitch()
    }

    // MARK: - Lifecycle

    /// Connects every paired engine that needs it (start, onAppear, foreground): no attempt in
    /// course is stepped on, and the wait between retries shortens.
    public func connectIfNeeded() { connectIfNeeded(request: .lifecycle) }

    private func connectIfNeeded(request: EngineConnectionTrace.Request) {
        guard backgroundRule.holdsConnections, macRegistry.isPaired else { return }
        syncConnections(request: request)
        #if DEBUG
        guard ScreenshotDemo.scene == nil else { return }
        #endif
        refreshEndpoints()
        for mac in macRegistry.visibleMacs where hasHosts(mac) {
            activeHost.connections[mac.id]?.connectIfNeeded(request: request)
        }
    }

    /// Starts the network services.
    public func startServices() async {
        network.start()
        connectIfNeeded()
    }

    /// When the connections stay up in the background (`BackgroundConnectionRule`).
    private var backgroundRule = BackgroundConnectionRule()

    /// The scene went to the background or became active (`.inactive` is neither): the rule says
    /// whether the connections come up or go. `connects`: whether becoming active may bring them
    /// up (not before the setup is complete).
    public func sceneChanged(inBackground: Bool, connects: Bool = true) {
        connectionTrace.setForeground(!inBackground)
        if inBackground {
            guard !backgroundRule.inBackground else { return }
            prepareBackgroundTask()
            apply(backgroundRule.scene(inBackground: true, start: assertion == .invalid ? nil : .now))
            logBackgroundVoice(assertion == .invalid ? "background denied" : "background")
            if let deadline = backgroundRule.deadline {
                timer = Task { [weak self] in
                    do { try await Task.sleep(until: deadline, clock: .continuous) }
                    catch { return }
                    guard !Task.isCancelled else { return }
                    self?.checkDeadline()
                }
            }
        } else {
            timer?.cancel()
            timer = nil
            apply(backgroundRule.tick(.now))
            if backgroundRule.inBackground { logBackgroundVoice("foreground") }
            let action = backgroundRule.scene(inBackground: false)
            if connects { apply(action) }
        }
        releaseTaskIfIdle()
    }

    private func logBackgroundVoice(_ event: String) {
        guard appState.isVoiceModeActive else { return }
        let status = "\(event) held=\(backgroundRule.holdsConnections) connected=\(hostConnection?.isConnected == true)"
        shared.voiceManager.audioCapture.logCaptureProgress(status)
    }

    private func checkDeadline() {
        apply(backgroundRule.tick(.now))
        logBackgroundVoice("grace ended")
        releaseTaskIfIdle()
    }

    /// Voice mode or reading aloud: what keeps the connections up in the background. Followed for
    /// as long as the app lives, so their end in the background lets the connections go as leaving
    /// the app without voice does: otherwise iOS suspends the app with its sockets open.
    private func followBackgroundNeed() {
        let needed = withObservationTracking {
            appState.isVoiceModeActive || shared.ttsService.isSpeaking
        } onChange: { [weak self] in
            Task { @MainActor [weak self] in self?.followBackgroundNeed() }
        }
        apply(backgroundRule.need(needed))
    }

    private func apply(_ action: BackgroundConnectionRule.Action?) {
        if previewAvailability.value != backgroundRule.keepsPreview {
            previewAvailability.send(backgroundRule.keepsPreview)
        }
        switch action {
        case .wakeRetries?:
            // Monitoring never stopped. Resuming it would signal a network
            // change to every tunnel, including those still carrying traffic.
            for connection in activeHost.connections.values { connection.wake() }
        case .bringUp?:
            enterForeground()
        case .letGo?:
            Logger.iOSServices.info("Background without voice: the connections are let go")
            enterBackground()
        case nil:
            break
        }
    }

    /// Back in the foreground: the network is watched again and a connection that died
    /// meanwhile comes back (the core's keep-alive found it dead).
    public func enterForeground() {
        network.resume(Array(activeHost.connections.values))
        connectIfNeeded(request: backgroundRule.inBackground ? .backgroundVoice : .foreground)
    }

    /// In the background with no voice: the connection, the Tailcat client and its bridge
    /// close until the foreground.
    public func enterBackground() {
        closing = network.suspend(Array(activeHost.connections.values))
    }

    /// The tunnel of a connection being left closes for good.
    private func retireTunnel(of connection: HostConnection?) {
        guard let gate = connection?.configuration.tunnel as? EngineTunnelGate else { return }
        Task { await gate.retire() }
    }

    /// Stops all the services.
    public func stopServices() {
        enterBackground()
        liveActivityManager.endActivity()
    }
}
