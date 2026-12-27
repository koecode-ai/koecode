// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Central coordinator that processes actions and updates the state.
//
// ARCHITECTURE:
// =============
// 1. Receives AppEvent from the engine (EngineSessionTranslator)
// 2. Receives AppAction from the UI (user interactions)
// 3. Updates AppState (single source of truth)
// 4. Coordinates services: TTS, ASR, Terminal
//
// Principle: a single point of coordination, no cross callbacks.

import Foundation
import Combine
import os

/// The text-to-speech service the dispatcher uses.
@MainActor
public protocol TTSServiceProtocol: AnyObject {
    var isSpeaking: Bool { get }
    var isSpeakingPublisher: AnyPublisher<Bool, Never> { get }
    func speak(_ text: String)
    func stop()
}

@MainActor
public protocol ASRServiceProtocol: AnyObject {
    func startListening()
    func stopListening()
}

/// The voice capture the dispatcher uses. The voice FSM owns its state.
@MainActor
public protocol VoiceManagerProtocol: ASRServiceProtocol {
    var audioLevel: Float { get }
    var audioLevelPublisher: AnyPublisher<Float, Never> { get }
    var isSpeechDetected: Bool { get }
    var isSpeechDetectedPublisher: AnyPublisher<Bool, Never> { get }
    func stopAll(unloadModels: Bool)
    func startWaitingPermission()
    func stopWaitingPermission()
}

@MainActor
public protocol FeedbackSoundsProtocol: AnyObject {
    func playToolTone()
    func playListeningClosedTone(completion: @escaping () -> Void)
}

/// Writes the session's events into its chat.
@MainActor
public protocol ChatEventHandlerProtocol: AnyObject {
    func markPendingAsDelivered(sessionId: UUID)
    func addAssistantMessage(sessionId: UUID, text: String, id: String?)
    func addInfoMessage(sessionId: UUID, text: String)
    func addPeerMessage(sessionId: UUID, _ peer: PeerMessageInfo)
    func addToolMessage(sessionId: UUID, _ message: ChatMessage)
    func updateToolMessage(sessionId: UUID, id: String, toolName: String, text: String, success: Bool, diffData: AgentDiffData?, toolDetailData: ToolDetailData?, autoApproved: Bool, denialReason: String?, thread: ToolThreadData?, clippedItem: String?)
    func updateRunningToolMessage(sessionId: UUID, _ message: ChatMessage)
    func upsertThreadMessage(sessionId: UUID, _ message: ChatMessage)
    func updateSubagentActivity(sessionId: UUID, _ activity: SubagentActivity)
    func addUserMessage(sessionId: UUID, id: String, text: String, status: MessageStatus)
    func showThinking(sessionId: UUID)
    func hideThinking(sessionId: UUID)
    func clearMessages(sessionId: UUID)
}

// MARK: - ActionDispatcher

/// Central coordinator: takes events and actions, updates `AppState` and drives the services.
@MainActor
@Observable
public final class ActionDispatcher {

    // MARK: - State

    public let state: AppState

    // MARK: - FSM

    /// Connects the voice FSM with the services; it keeps one controller per session.
    public private(set) var voiceFSMAdapter: VoiceServicesAdapter?

    /// The active session's voice controller.
    public var activeVoiceController: VoiceConversationController? {
        voiceFSMAdapter?.activeController
    }

    // MARK: - Services (weak, to avoid retain cycles)

    public weak var ttsService: TTSServiceProtocol? {
        didSet { setupTTSObservers() }
    }

    /// Voice Manager (ASR + state)
    public weak var voiceManager: VoiceManagerProtocol? {
        didSet { setupVoiceManagerObservers() }
    }

    public weak var feedbackSounds: FeedbackSoundsProtocol?

    public weak var chatEventHandler: ChatEventHandlerProtocol?

    // MARK: - Callbacks

    public var onSendPrompt: ((UUID, String, Bool) -> Void)?
    /// A prompt not sent goes again (`.retryPrompt`): the session's engine sends it under its
    /// `message_id`.
    public var onRetryPrompt: ((UUID, String) -> Void)?

    public var onCancelExecution: ((UUID) -> Void)?

    /// A session's agent called SendMessage; the address is the target's name.
    public var onPeerMessageSent: ((_ sessionId: UUID, _ address: String) -> Void)?

    /// A session's turn started: `byUser` when the user's own prompt opened
    /// it, false for `[KoeCode]` messages, peer messages and task notifications.
    public var onTurnOrigin: ((_ sessionId: UUID, _ byUser: Bool) -> Void)?

    /// The app's session for an agent's session id. Only the Mac sets it.
    public var sessionLookup: ((String) -> UUID?)?

    /// A voice transcription is ready to go to the agent.
    public var onTranscriptionReady: ((String, Bool) -> Void)?  // (text, isVoice)

    /// Restore a refused chat prompt only when no newer draft would be lost.
    var promptDrafts: ((UUID) -> ChatDrafts<UUID>?)?
    /// What the user dictated cannot go now: it waits in the session's text field.
    public var onKeepDictation: ((UUID, String) -> Void)?  // (sessionId, text)

    public var onRespondPermission: ((UUID, Bool, Bool) -> Void)?  // (sessionId, granted, always)

    /// A permission card's option was chosen (sessionId, granted, always, optionId): the
    /// decision of its kind with the option's id (`PermissionCard`). Unset, the answer goes to
    /// `onRespondPermission` without the id.
    public var onRespondPermissionOption: ((UUID, Bool, Bool, String) -> Void)?

    /// One answer to an AskUserQuestion goes to the agent.
    /// Parameters: (sessionId, questionIndex, optionIndex), both 0-based
    public var onAnswerAskUserQuestion: ((UUID, Int, Int) -> Void)?

    /// Ties an agent's session id to the app's session.
    public var onAssociateAgentSession: ((UUID, String) -> Void)?  // (sessionId, agentSessionId)

    /// The Live Activity's new state (iOS).
    public var onLiveActivityUpdate: ((String, String?) -> Void)?  // (state, message)

    /// A session that is not the active one stopped working: its turn ended, or it asks for a
    /// permission. The services play the bell for it.
    public var onBackgroundSessionFinished: ((UUID) -> Void)?

    /// Whether the active session is on screen. The iPhone's list takes the place of the chat and
    /// leaves its session active: one that finishes meanwhile has the bell too.
    public var showsActiveSession: () -> Bool = { true }

    private let turnEnds = TurnEndEdges()

    // MARK: - Publishers

    public let eventPublisher = PassthroughSubject<AppEvent, Never>()

    private var cancellables = Set<AnyCancellable>()

    var launchVoice = LaunchVoice()

    // MARK: - Initialization

    public init(state: AppState) {
        self.state = state

        setupFSM()
    }

    // MARK: - FSM Setup

    private func setupFSM() {
        let adapter = VoiceServicesAdapter(appState: state)
        adapter.debugMode = true

        adapter.onTranscriptionReady = { [weak self] text in
            self?.onTranscriptionReady?(text, true)
        }

        adapter.onKeepDictation = { [weak self] sessionId, text in
            self?.onKeepDictation?(sessionId, text)
        }

        adapter.onRespondPermission = { [weak self] sessionId, requestId, granted, always in
            guard let self else { return }
            if !granted, self.state.sessions[sessionId]?.isQuestionPrompt == true {
                self.dispatch(.cancelAskUserQuestion(sessionId: sessionId, requestId: requestId))
            } else {
                self.dispatch(.respondPermission(sessionId: sessionId, requestId: requestId, granted: granted, always: always))
            }
        }

        adapter.onAnswerAskUserQuestion = { [weak self] sessionId, requestId, questionIndex, optionIndex in
            self?.dispatch(.answerAskUserQuestion(sessionId: sessionId, requestId: requestId,
                                                  questionIndex: questionIndex, optionIndex: optionIndex))
        }

        adapter.onCancelAgentOperation = { [weak self] sessionId in
            guard let self, !self.isBackgroundTurn(sessionId) else { return }
            self.onCancelExecution?(sessionId)
        }

        adapter.onLiveActivityUpdate = { [weak self] state, message in
            self?.onLiveActivityUpdate?(state, message)
        }

        adapter.onFSMStateChanged = { [weak self] in
            self?.notifyLiveActivityState()
        }

        self.voiceFSMAdapter = adapter

        adapter.setEnabled(true)
    }

    /// Gives the voice FSM its services, once `voiceManager`, `ttsService` and `feedbackSounds`
    /// are set.
    public func configureFSMServices(
        voiceManager: VoiceServicesContainer,
        ttsService: SharedTTSService,
        feedbackSounds: FeedbackSounds
    ) {
        voiceFSMAdapter?.configure(
            voiceManager: voiceManager,
            ttsService: ttsService,
            feedbackSounds: feedbackSounds
        )
        Logger.actionDispatcher.info("FSM services configured")
    }

    // MARK: - Event Processing

    public func processEvent(_ event: AppEvent) {
        let wasAwaitingPermission = event.sessionId.flatMap { state.sessions[$0]?.isWaitingPermission } ?? false

        updateState(for: event)

        eventPublisher.send(event)

        if let adapter = voiceFSMAdapter {
            let isActive = isActiveSessionEvent(event)
            adapter.processAppEvent(event, isActiveSession: isActive)
        }

        notifyTurnEnds(for: event, wasAwaitingPermission: wasAwaitingPermission)

        handleAlwaysActions(for: event)
    }

    /// Whether the session's turn in course is the engine's own (`turn_origin: background`).
    public func isBackgroundTurn(_ sessionId: UUID) -> Bool {
        state.sessions[sessionId]?.isBackgroundTurn == true
    }

    /// A prompt this app sends inside a background turn makes it the user's at once, before
    /// the engine says so: «thinking» and the stop button come back.
    public func claimTurnForUser(_ sessionId: UUID) {
        guard isBackgroundTurn(sessionId) else { return }
        state.updateSession(sessionId) { $0.claimTurnForUser() }
        chatEventHandler?.showThinking(sessionId: sessionId)
    }

    /// Sessions whose cancel in flight came from a control of the app (`.cancelExecution`) and
    /// not from the engine's `cancelled` item: the chat's «cancelled» line waits for the engine.
    /// dispatch() and processEvent() run in the same MainActor turn, so the flag never lingers.
    private var uiCancelSessions: Set<UUID> = []

    /// What every event does, whatever the voice FSM's state.
    private func handleAlwaysActions(for event: AppEvent) {
        switch event.type {
        case .agentResponse(let text, let itemId):
            guard let sessionId = event.sessionId else { return }
            chatEventHandler?.addAssistantMessage(sessionId: sessionId, text: text, id: itemId)

        case .userMessage(let text, let messageId, let source, _):
            if let sessionId = event.sessionId {
                // The iPhone adds its own messages before the event.
                if !state.containsMessage(id: messageId, for: sessionId) {
                    let status: MessageStatus = (source == .ios) ? .sending : .sent
                    chatEventHandler?.addUserMessage(sessionId: sessionId, id: messageId, text: text, status: status)
                }
                // Working at once, without waiting for the engine's state.
                state.updateSession(sessionId) { session in
                    session.isProcessing = true
                }
            }
            notifyLiveActivityState()

        case .processingStarted:
            if let sessionId = event.sessionId {
                chatEventHandler?.showThinking(sessionId: sessionId)
            }

        case .userMessageAck(let messageId, let status):
            if let sessionId = event.sessionId {
                // Sent when the CLI submits the user's prompt, whatever its
                // source: a message queued behind another turn counts from here.
                if status == .processing {
                    onTurnOrigin?(sessionId, true)
                }
                // The chat is rebuilt from this state: without the acknowledgement a sent
                // message would come back with the unsent clock.
                let messageStatus: MessageStatus
                switch status {
                case .processing: messageStatus = .delivered
                case .discarded: messageStatus = .cancelled
                case .received: messageStatus = .sent
                }
                state.updateMessageStatus(messageId: messageId, for: sessionId, status: messageStatus)
            }

        case .processingFinished, .userCancelled, .promptNotSent:
            if let sessionId = event.sessionId {
                let isCompacting = state.sessions[sessionId]?.isCompacting ?? false
                if !isCompacting {
                    chatEventHandler?.hideThinking(sessionId: sessionId)
                }
            }

        case .agentSessionStarted(let info):
            if let sessionId = event.sessionId,
               let line = ChatMessage.agentStartLine(source: info.source, model: info.model.map({
                   state.sessionCatalog(sessionId).modelName($0, agent: state.sessions[sessionId]?.catalogAgentID)
               })) {
                chatEventHandler?.addInfoMessage(sessionId: sessionId, text: line)
            }

        case .peerMessage(let message):
            if let sessionId = event.sessionId {
                chatEventHandler?.addPeerMessage(sessionId: sessionId, message)
                // What another session, the app or a task says inside the
                // user's turn is not the user's: the turn stops counting as theirs.
                if !message.isOutgoing {
                    onTurnOrigin?(sessionId, false)
                }
            }

        case .backgroundTurnStarted:
            if let sessionId = event.sessionId {
                onTurnOrigin?(sessionId, false)
            }

        case .turnOriginChanged(let background):
            if let sessionId = event.sessionId {
                state.updateSession(sessionId) { $0.setEngineTurn(background: background) }
                onTurnOrigin?(sessionId, !background)
            }

        case .compactingStarted:
            if let sessionId = event.sessionId {
                chatEventHandler?.addInfoMessage(sessionId: sessionId, text: L10n.compactingSession)
                chatEventHandler?.showThinking(sessionId: sessionId)
            }

        case .compactingFinished:
            if let sessionId = event.sessionId {
                let isProcessing = state.sessions[sessionId]?.isProcessing ?? false
                if !isProcessing {
                    chatEventHandler?.hideThinking(sessionId: sessionId)
                }
            }

        default:
            break
        }
    }

    /// Events after which a held peer message no longer needs the user: it
    /// was delivered (it shows up in the transcript, or a new turn starts),
    /// the user is at that session, or the session is gone. Tool events and
    /// the end of a turn are left out on purpose: a session that was already
    /// working keeps producing them while the message is still held.
    private static func resolvesHeldPeerMessage(_ type: AppEventType) -> Bool {
        switch type {
        case .peerMessage(let message):
            return !message.isOutgoing
        case .userMessage, .processingStarted, .agentSessionEnded, .sessionClosed:
            return true
        default:
            return false
        }
    }

    private func isActiveSessionEvent(_ event: AppEvent) -> Bool {
        if let sessionId = event.sessionId {
            return isActiveSession(sessionId: sessionId)
        }
        // An event without a session is for the app as a whole.
        return true
    }

    private func notifyTurnEnds(for event: AppEvent, wasAwaitingPermission: Bool) {
        guard let sessionId = event.sessionId else { return }
        let isActive = state.activeSessionId == sessionId
        let edges = turnEnds.edges(for: event, isActiveSession: isActive && showsActiveSession(),
                                   wasAwaitingPermission: wasAwaitingPermission)
        for edge in edges {
            // What it asks is not marked here: the engine says while it waits.
            if edge == .finishedAway { state.updateSession(sessionId) { $0.agentFinishedWhileAway = true } }
            if !isActive { onBackgroundSessionFinished?(sessionId) }
        }
    }

    /// Updates the state for the event. The session's turn state (working, compacting, the
    /// pending permission) is the engine's (`SessionSnapshot.applyTurnState`); this keeps what
    /// only the app holds and the immediate answer to the user's own actions.
    private func updateState(for event: AppEvent) {
        let sessionId = event.sessionId

        if let sessionId, state.sessions[sessionId]?.isHoldingPeerMessage == true,
           Self.resolvesHeldPeerMessage(event.type) {
            state.updateSession(sessionId) { $0.isHoldingPeerMessage = false }
        }

        switch event.type {
        case .processingStarted:
            guard let sessionId else { break }
            Logger.actionDispatcher.debug("processingStarted: sessionId=\(sessionId)")
            state.updateSession(sessionId) { session in
                session.voiceSelectedPermissionResponse = .none
                session.pendingAskUserQuestion = nil
                session.queuedPermissions.removeAll()
            }

        case .processingFinished:
            guard let sessionId else { break }
            Logger.actionDispatcher.debug("processingFinished: sessionId=\(sessionId)")
            state.updateSession(sessionId) { session in
                session.voiceSelectedPermissionResponse = .none
                session.pendingAskUserQuestion = nil
                session.queuedPermissions.removeAll()
            }

        case .userCancelled:
            guard let sessionId else { break }
            // Always consumed, so a later cancel from elsewhere does not inherit it.
            let isUICancel = uiCancelSessions.remove(sessionId) != nil
            Logger.actionDispatcher.debug("userCancelled: sessionId=\(sessionId)")
            state.updateSession(sessionId) { session in
                session.voiceSelectedPermissionResponse = .none
                session.pendingAskUserQuestion = nil
                session.queuedPermissions.removeAll()
            }
            // The line comes with the engine's word on the cancel (its `cancelled` item), not with
            // the app's own `cancelExecution`. Nothing leaves the chat: the engine marks the
            // prompt it dropped as discarded and empties the agent's input box.
            if !isUICancel {
                state.appendStatusLineOnce(L10n.chatStatusCancelled, for: sessionId)
            }

        case .userPromptSubmitted(let prompt):
            guard let sessionId else { break }
            let promptPreview = String(prompt.prefix(30))
            Logger.actionDispatcher.debug("userPromptSubmitted: sessionId=\(sessionId), prompt=\(promptPreview)...")

        case .toolStarted(let tool):
            guard let sessionId else { break }
            Logger.actionDispatcher.debug("toolStarted: sessionId=\(sessionId), tool=\(tool.name)")
            if state.sessions[sessionId]?.isWaitingPermission == true {
                state.updateSession(sessionId) { $0.voiceSelectedPermissionResponse = .none }
            }
            // Subagent tools are noise in the main chat.
            if tool.agentId != nil { break }
            let toolUseId = tool.toolUseId ?? UUID().uuidString
            // The row with its spinner; a SendMessage call is the message it sends.
            let message = ChatMessage.toolCall(name: tool.name, inputJSON: tool.input, id: toolUseId,
                                               success: true, isComplete: false, autoApproved: tool.autoApproved,
                                               diffData: tool.diffData, thread: tool.thread,
                                               clippedItem: tool.clippedItem, timestamp: tool.startedAt ?? Date())
            chatEventHandler?.addToolMessage(sessionId: sessionId, message)
            if case .peer(let address?, true) = message.type {
                onPeerMessageSent?(sessionId, address)
            }

        case .toolChanged(let tool):
            // Only the row follows it: no voice, no tone, the permission's voice choice stays.
            guard let sessionId, tool.agentId == nil, let toolUseId = tool.toolUseId else { break }
            chatEventHandler?.updateRunningToolMessage(
                sessionId: sessionId,
                ChatMessage.toolCall(name: tool.name, inputJSON: tool.input, id: toolUseId, success: true,
                                     isComplete: false, autoApproved: tool.autoApproved,
                                     diffData: tool.diffData, thread: tool.thread,
                                     clippedItem: tool.clippedItem, timestamp: tool.startedAt ?? Date()))

        case .chatThreadItem(let item):
            guard let sessionId else { break }
            chatEventHandler?.upsertThreadMessage(sessionId: sessionId, .thread(item))

        case .toolFinished(let tool, let success):
            guard let sessionId else { break }
            Logger.actionDispatcher.debug("toolFinished: sessionId=\(sessionId), tool=\(tool.name), success=\(success)")
            if tool.agentId == nil || tool.denialReason != nil, let toolUseId = tool.toolUseId {
                chatEventHandler?.updateToolMessage(
                    sessionId: sessionId,
                    id: toolUseId,
                    toolName: tool.name,
                    text: ChatMessage.toolText(name: tool.name, inputJSON: tool.input),
                    success: success,
                    diffData: tool.diffData,
                    toolDetailData: tool.toolDetailData,
                    autoApproved: tool.autoApproved,
                    denialReason: tool.denialReason,
                    thread: tool.thread,
                    clippedItem: tool.clippedItem
                )
            }
            // The tool that asked for permission finished: it was answered elsewhere, such as in the
            // terminal.
            if let session = state.sessions[sessionId], let requestId = session.pendingPermissionRequestId,
               session.isPendingPermissionCall(tool: tool.name, toolUseId: tool.toolUseId) {
                Logger.actionDispatcher.debug("toolFinished matches pending permission: \(tool.name) — terminal approval")
                closePermission(requestId, in: sessionId)
            }

        case .permissionRequested(let permission):
            guard let sessionId else { break }
            // One permission at a time: the next ones wait in the queue and reach no FSM.
            if state.sessions[sessionId]?.isWaitingPermission == true {
                Logger.actionDispatcher.debug("permissionRequested enqueued: \(permission.tool) (already waiting)")
                state.updateSession(sessionId) { session in
                    session.queuedPermissions.append(permission)
                }
                return
            }
            state.updateSession(sessionId) { session in
                session.isWaitingPermission = true
                session.pendingPermissionTool = permission.tool
                session.pendingPermissionRequestId = permission.requestId
                session.pendingPermissionToolUseId = permission.toolUseId
                session.pendingPermissionMessage = permission.message
                session.pendingPermissionDetail = permission.detail
                session.pendingPermissionAllowAlways = permission.allowAlways
                session.pendingPermissionOptions = permission.options
                session.pendingAskUserQuestion = permission.askUserQuestion
                session.pendingRequestRouting = PendingRequestRouting(permission)
            }

        case .permissionRouteChanged(let permission, _):
            guard let sessionId else { break }
            state.updateSession(sessionId) { session in
                guard session.isWaitingPermission, session.pendingPermissionRequestId == permission.requestId else { return }
                session.pendingRequestRouting = PendingRequestRouting(permission)
            }

        case .permissionResponded(let requestId, _, _):
            guard let sessionId else { break }
            closePermission(requestId, in: sessionId)

        case .agentSessionStarted(let info):
            guard let sessionId else { break }
            let agentSessionId = info.agentSessionId

            // A compaction restarts the agent's session but it is still the same conversation.
            if info.source == "compact" {
                Logger.actionDispatcher.debug("agentSessionStarted: source=compact")
                return
            }

            Logger.actionDispatcher.info("agentSessionStarted: sessionId=\(sessionId, privacy: .public) <-> agentSessionId=\(agentSessionId, privacy: .public)")

            // Tell the owner of the session before the state changes.
            onAssociateAgentSession?(sessionId, agentSessionId)

            state.updateSession(sessionId) { session in
                session.agentSessionId = agentSessionId
                session.isSessionReady = true
                session.isSessionStarting = false
                // SessionStart comes only after the folder was trusted.
                session.isAwaitingFolderTrust = false
                session.voiceSelectedPermissionResponse = .none
                // A new agent process or conversation: the old subagents are gone.
                session.activeSubagentIds = []
            }

        case .agentSessionEnded:
            guard let sessionId else { break }
            Logger.actionDispatcher.info("agentSessionEnded: sessionId=\(sessionId, privacy: .public)")

            state.updateSession(sessionId) { session in
                session.agentSessionId = nil
                session.isSessionReady = false
                session.voiceSelectedPermissionResponse = .none
                session.activeSubagentIds = []
            }

            chatEventHandler?.clearMessages(sessionId: sessionId)

        case .sessionStarting:
            break

        case .sessionClosed:
            guard let sessionId else { break }
            // Marked as closed, not removed: iOS lists its sessions from appState.sessions.
            state.updateSession(sessionId) { session in
                session.isRunning = false
                session.isSessionReady = false
                session.isProcessing = false
                session.isWaitingPermission = false
                session.isCompacting = false
                session.isClosing = false
                session.isAwaitingFolderTrust = false
                session.currentToolName = nil
                session.pendingPermissionTool = nil
                session.pendingPermissionMessage = nil
                session.pendingPermissionDetail = nil
                session.pendingAskUserQuestion = nil
                session.activeSubagentIds = []
            }

        case .compactingStarted:
            guard let sessionId else { break }
            state.updateSession(sessionId) { session in
                session.isCompacting = true
            }

        case .compactingFinished:
            guard let sessionId else { break }
            state.updateSession(sessionId) { session in
                session.isCompacting = false
            }

        case .subagentFinished(let subagentId):
            guard let sessionId else { break }
            state.updateSession(sessionId) { session in
                session.activeSubagentIds.removeAll { $0 == subagentId }
            }

        case .subagentActivity(let activity):
            guard let sessionId else { break }
            chatEventHandler?.updateSubagentActivity(sessionId: sessionId, activity)

        case .sessionChanged(let previousSessionId):
            guard let sessionId else { break }
            let previousId = previousSessionId ?? state.activeSessionId

            // Stop the TTS before changing the active session, so ttsFinishedSpeaking
            // reaches the outgoing session's controller.
            if voiceFSMAdapter?.activeController?.state == .speaking {
                ttsService?.stop()
            }

            state.activeSessionId = sessionId

            voiceFSMAdapter?.handleSessionChanged(from: previousId, to: sessionId)

        // Typing in the terminal only stops the TTS over a pending permission: the engine
        // clears the permission once the agent takes the answer.
        case .terminalUserInput:
            guard let sessionId else { break }
            if state.sessions[sessionId]?.isWaitingPermission == true {
                Logger.actionDispatcher.debug("terminalUserInput: stopping TTS (permission pending)")
                ttsService?.stop()
            }
            // Typing in the terminal is how a held peer message gets approved
            // or denied. Sent as an event so remote clients clear it too.
            if state.sessions[sessionId]?.isHoldingPeerMessage == true {
                Task { @MainActor [weak self] in
                    self?.processEvent(.peerMessageHeld(sessionId: sessionId, isHeld: false))
                }
            }

        case .peerMessageHeld(let isHeld):
            guard let sessionId else { break }
            Logger.actionDispatcher.info("peerMessageHeld: sessionId=\(sessionId, privacy: .public), held=\(isHeld)")
            state.updateSession(sessionId) { $0.isHoldingPeerMessage = isHeld }

        case .folderTrustPending(let isPending):
            guard let sessionId else { break }
            Logger.actionDispatcher.info("folderTrustPending: sessionId=\(sessionId, privacy: .public), pending=\(isPending)")
            state.updateSession(sessionId) { $0.isAwaitingFolderTrust = isPending }

        case .statusLine(let text, let id):
            guard let sessionId else { break }
            state.appendStatusLineOnce(text, id: id, for: sessionId)

        default:
            break
        }

        notifyLiveActivityState()
    }

    /// Closes the session's permission and opens the one queued behind it, if any.
    private func closePermission(_ requestId: String, in sessionId: UUID) {
        var next: PermissionInfo?
        state.updateSession(sessionId) { next = $0.closePermission(requestId) }
        guard let next else { return }
        Logger.actionDispatcher.debug("Dequeuing next permission: \(next.tool)")
        // Async so as not to re-enter updateState.
        Task { @MainActor [weak self] in
            self?.processEvent(.permissionRequested(sessionId: sessionId, permission: next))
        }
    }

    private func isActiveSession(sessionId: UUID) -> Bool {
        return sessionId == state.activeSessionId
    }

    // MARK: - Action Processing

    public func dispatch(_ action: AppAction) {
        #if os(iOS)
        var action = action

        // A long press on the voice button turns on voice and arms recording mode for the whole
        // session: the toolbar offers the video source and the record button. The take itself
        // starts with that button (.startRecordingTake).
        if action == .startVoiceModeRecording {
            LiveVideoSourceHook.manager?.prepareForTake()
            SharedAudioCapture.recordingModeArmed = true
            state.isRecordingModeActive = true
            // Subscribe to the overlay's terminal now, so the take has content from its first frame.
            SessionVideoRecordingHook.recorder?.prepareOverlay(sessionId: state.activeSessionId)
            action = .startVoiceMode
        }
        #endif

        switch action {
        case .stopVoiceMode, .startVoiceMode, .toggleVoiceMode:
            launchVoice.cancel()
        default:
            break
        }

        if let adapter = voiceFSMAdapter {
            adapter.processAppAction(action)
            // The mute changes no voice state where the FSM ignores it (the agent working, a reading): the Live
            // Activity shows it apart, so it is told here in every state.
            if action == .toggleMicrophone { notifyLiveActivityState() }
            // The FSM handles voice actions on its own.
            if isVoiceAction(action) {
                return
            }
        }

        switch action {
        // Handled by the voice FSM above. (.startVoiceModeRecording becomes .startVoiceMode on
        // entry.)
        case .startVoiceMode, .stopVoiceMode, .toggleVoiceMode,
             .toggleMicrophone, .toggleSpeaker, .skipTTS:
            break

        #if os(iOS)
        case .startVoiceModeRecording:
            break
        // Starts the take with the source chosen in the toolbar. The video goes first: its recorder
        // sets SessionVideoRecordingHook.appendMic/appendKoe synchronously, and SharedAudioCapture
        // reads them when it opens the audio segment to choose between feeding the video and
        // writing a file of its own.
        case .startRecordingTake:
            state.isVoiceTakeRecording = true
            SessionVideoRecordingHook.recorder?.startRecording(
                stamp: SessionVideoRecordingHook.makeStamp(),
                sessionId: state.activeSessionId
            )
            voiceFSMAdapter?.startRecordingSegment()

        // Ends the take and leaves the voice conversation on, unlike .stopVoiceMode.
        case .stopRecordingTake:
            state.isVoiceTakeRecording = false
            voiceFSMAdapter?.stopRecordingSegment()
            SessionVideoRecordingHook.recorder?.stopRecording()
            // The live source stays on: recording mode is still active and more takes may follow.
            // VoiceServicesAdapter turns it off when recording mode ends.
            SessionRecordingProgress.shared.begin()
        #endif

        case .respondPermission(let sessionId, let requestId, let granted, let always, let optionId):
            guard isPending(requestId, in: sessionId), state.sessions[sessionId]?.isQuestionPrompt == false else { return }
            finishRequest(sessionId, requestId, granted: granted, always: always, optionId: optionId)

        case .cancelAskUserQuestion(let sessionId, let requestId):
            guard isPending(requestId, in: sessionId), state.sessions[sessionId]?.isQuestionPrompt == true else { return }
            finishRequest(sessionId, requestId, granted: false)

        case .answerAskUserQuestion(let sessionId, let requestId, let questionIndex, let optionIndex):
            // An earlier part was already answered: the user saw or heard it before the question moved on.
            guard isPending(requestId, in: sessionId), var question = state.sessions[sessionId]?.pendingAskUserQuestion,
                  questionIndex >= question.currentIndex else { return }
            question.answer(part: questionIndex, option: optionIndex)
            state.updateSession(sessionId) { $0.pendingAskUserQuestion = question }
            onAnswerAskUserQuestion?(sessionId, questionIndex, optionIndex)
            if question.isComplete {
                // The last answer confirms the request, unless it was refused by then and its part asks again.
                Task { @MainActor [weak self] in
                    guard let self, self.isPending(requestId, in: sessionId),
                          self.state.sessions[sessionId]?.pendingAskUserQuestion?.isComplete == true else { return }
                    self.finishRequest(sessionId, requestId, granted: true)
                }
            } else {
                voiceFSMAdapter?.reconcileVoicePermission(for: sessionId)
            }

        case .sendPrompt(let sessionId, let text, let isVoice):
            claimTurnForUser(sessionId)
            onSendPrompt?(sessionId, text, isVoice)

        case .retryPrompt(let sessionId, let messageId):
            // Only a prompt the chat shows as not sent.
            guard state.messages(for: sessionId).contains(where: {
                $0.id == messageId && $0.type == .user && $0.status == .failed
            }) else { return }
            claimTurnForUser(sessionId)
            onRetryPrompt?(sessionId, messageId)

        case .cancelExecution(let sessionId):
            // A turn the engine opened is not the user's to stop: cancelling it only brings
            // another one. Nothing is sent and the chat gets no «cancelled» line.
            guard !isBackgroundTurn(sessionId) else {
                Logger.actionDispatcher.debug("cancelExecution ignored: background turn in \(sessionId)")
                return
            }
            onCancelExecution?(sessionId)
            // The cancel shows at once (the voice and the queued permissions let go); the turn
            // itself ends when the engine says so.
            uiCancelSessions.insert(sessionId)
            processEvent(.userCancelled(sessionId: sessionId))
        }
    }

    /// `voice.end` reached this device: the session's agent turned voice mode off
    /// (`end_voice_mode`). The closing tone, then voice off as if the user had turned it off
    /// (returns false without changing anything when
    /// this device's voice is off in that session). The chat's line is the engine's.
    @discardableResult
    public func endVoiceModeByAgent(session: UUID) -> Bool {
        guard state.isVoiceModeActive, state.activeSessionId == session else { return false }
        Logger.actionDispatcher.info("Voice mode closed by the agent of \(session, privacy: .public)")
        let stop: () -> Void = { [weak self] in self?.dispatch(.stopVoiceMode) }
        if let feedbackSounds { feedbackSounds.playListeningClosedTone(completion: stop) } else { stop() }
        return true
    }

    public func stopVoiceModeForHandoff() {
        voiceFSMAdapter?.processAppAction(.stopVoiceMode)
    }

    private func isVoiceAction(_ action: AppAction) -> Bool {
        switch action {
        case .startVoiceMode, .stopVoiceMode, .toggleVoiceMode,
             .toggleMicrophone, .toggleSpeaker, .skipTTS:
            return true
        default:
            return false
        }
    }

    /// Whether the session still waits on the permission `requestId`: another may have taken its place since the
    /// user saw or heard it.
    private func isPending(_ requestId: String, in sessionId: UUID) -> Bool {
        guard let session = state.sessions[sessionId] else { return false }
        return session.isWaitingPermission && session.pendingPermissionRequestId == requestId
    }

    private func finishRequest(_ sessionId: UUID, _ requestId: String, granted: Bool,
                               always: Bool = false, optionId: String? = nil) {
        // Voice moves on first, while the permission is still pending.
        voiceFSMAdapter?.permissionAnswerSent(in: sessionId, requestId: requestId, granted: granted)
        sendPermissionAnswer(sessionId, granted: granted, always: always, optionId: optionId)
        processEvent(.permissionResponded(sessionId: sessionId, requestId: requestId, granted: granted, always: always))
    }

    /// The one way an answer to a permission leaves the dispatcher: with a card's option, to
    /// `onRespondPermissionOption` when it is set; otherwise by its decision alone.
    private func sendPermissionAnswer(_ sessionId: UUID, granted: Bool, always: Bool, optionId: String?) {
        if let optionId, let onRespondPermissionOption {
            onRespondPermissionOption(sessionId, granted, always, optionId)
        } else {
            onRespondPermission?(sessionId, granted, always)
        }
    }

    // MARK: - Service Observers

    /// Observes only what the UI draws, the audio level and the speech detection: the FSM owns
    /// the voice state.
    private func setupVoiceManagerObservers() {
        guard let voiceManager = voiceManager else { return }

        // The level lives apart from AppState, so its 10 updates a second re-render little.
        voiceManager.audioLevelPublisher
            .throttle(for: .milliseconds(100), scheduler: DispatchQueue.main, latest: true)
            .sink { level in
                AudioLevelState.shared.level = level
            }
            .store(in: &cancellables)

        voiceManager.isSpeechDetectedPublisher
            .removeDuplicates()
            .sink { [weak self] detected in
                self?.state.isSpeechDetected = detected
            }
            .store(in: &cancellables)
    }

    private func setupTTSObservers() {
        // VoiceServicesAdapter tells the FSM when the TTS starts and finishes, and the Live Activity
        // follows the FSM through onFSMStateChanged. Observing the TTS here too would race with them.
    }

    // MARK: - Live Activity

    func handleLiveActivityControl(_ control: LiveActivityActions.Control, sessionId: String) {
        // Authentication can delay a tap until another session is active.
        guard let id = state.activeSession?.id, id.uuidString == sessionId else { return }
        switch control {
        case .toggleMicrophone: dispatch(.toggleMicrophone)
        case .skipTTS: dispatch(.skipTTS)
        case .cancelExecution: dispatch(.cancelExecution(sessionId: id))
        case .permission(let requestId, let granted): answerPermission(requestId, granted: granted)
        }
    }

    /// Answers the active session's permission request `requestId`, the one the Live Activity showed with its button.
    public func answerPermission(_ requestId: String, granted: Bool) {
        guard let session = state.activeSession else { return }
        dispatch(.respondPermission(sessionId: session.id, requestId: requestId, granted: granted, always: false))
    }

    /// Tells the Live Activity what the voice and the session are doing, from their own flags.
    /// The mic's mute is not a state: the Live Activity reads it apart (`AppState.isMicMuted`) and
    /// says it beside this one.
    func notifyLiveActivityState() {
        guard state.isVoiceModeActive else { return }
        guard let session = state.activeSession else { return }
        let activity = Self.liveActivityState(
            speaking: state.isVoiceSpeaking,
            waitingPermission: session.isWaitingPermission,
            question: session.isQuestionPrompt,
            working: session.isProcessing || session.isCompacting
        )
        let message: String? = switch activity {
        case "permission": session.pendingPermissionDetail?.cardText ?? session.pendingPermissionTool
        case "waitingForAgent": session.currentToolName
        default: nil
        }
        onLiveActivityUpdate?(activity, message)
    }

    /// The Live Activity's state (`VoiceActivityAttributes.VoiceState`'s raw value), muted or not: a reading, a
    /// permission waiting, the agent at work, or the session ready and listening.
    nonisolated static func liveActivityState(speaking: Bool, waitingPermission: Bool, question: Bool = false, working: Bool) -> String {
        if speaking { return "speaking" }
        if waitingPermission { return question ? "question" : "permission" }
        if working { return "waitingForAgent" }
        return "listening"
    }
}

// MARK: - Voice Transcription Handling

extension ActionDispatcher {

    /// Sends the user's words to the agent.
    /// - Parameters:
    ///   - text: What the user said or wrote.
    ///   - isVoice: Whether it comes from speech recognition.
    public func handleTranscription(_ text: String, isVoice: Bool) {
        guard !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }

        guard state.isVoiceModeActive else {
            Logger.actionDispatcher.debug("Voice mode inactive, ignoring transcription")
            return
        }

        // Get active session for event
        guard let sessionId = state.activeSessionId else {
            Logger.actionDispatcher.debug("handleTranscription: no active session")
            return
        }
        let messageId = UUID().uuidString

        // The local event first: it pauses the voice detection at once.
        let userMessageEvent = AppEvent.userMessage(text: text, sessionId: sessionId, messageId: messageId, source: .ios, isVoice: isVoice)
        processEvent(userMessageEvent)

        onTranscriptionReady?(text, isVoice)

        let textPreview = String(text.prefix(50))
        Logger.actionDispatcher.debug("Transcription handled: \(textPreview)...")
    }

}

/// The end of a session's turn the app reacts to, read from the events of the engine's state:
/// `EngineSessionTranslator` compares each state with the last one and gives
/// `processingStarted` / `processingFinished` when the session starts or stops being busy.
/// Whether the user should be alerted is the engine's decision; this only rings the bell and
/// marks the session the user is not looking at.
struct TurnEndEdges {
    enum Edge: Equatable {
        /// The turn of a session the user is not looking at ended.
        case finishedAway
        /// A session the user is not looking at asks them for a permission or an answer.
        case asksAway
    }

    /// `wasAwaitingPermission`: the session already showed a pending permission before the
    /// event, so a second one is not a new stop.
    func edges(for event: AppEvent, isActiveSession: Bool, wasAwaitingPermission: Bool = false) -> [Edge] {
        guard event.sessionId != nil else { return [] }
        switch event.type {
        case .permissionRequested(let permission):
            // A request the engine gives Koe first (a session with Koe's footprint) is not the
            // user's yet: no cue until the engine routes it to the user.
            if PendingRequestRouting(permission).isHeldForKoe { return [] }
            return isActiveSession || wasAwaitingPermission ? [] : [.asksAway]
        case .permissionRouteChanged(let permission, let wasHeldForKoe):
            // Koe handed the request on: the session now waits for the user. Only that change
            // cues; a note added to a request already the user's does not cue again.
            guard wasHeldForKoe, !PendingRequestRouting(permission).isHeldForKoe else { return [] }
            return isActiveSession ? [] : [.asksAway]
        case .processingFinished:
            return isActiveSession ? [] : [.finishedAway]
        default:
            return []
        }
    }
}
