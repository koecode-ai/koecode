// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Adapter that connects the FSM to the existing voice services.
// Implements VoiceConversationDelegate to run the side effects.
//
// RESPONSIBILITIES:
// =================
// 1. Run side effects by translating them into service calls
// 2. Receive service callbacks and turn them into FSM events
// 3. Sync the FSM state with AppState

import Foundation
import Combine
import SwiftUI
import os
#if os(iOS)
import AVFoundation
#else
import CoreAudio
import AppKit
#endif

/// Connects the voice FSM to the voice services.
@MainActor
public final class VoiceServicesAdapter: VoiceConversationDelegate {

    // MARK: - Dependencies

    /// One voice controller per session.
    private var controllers: [UUID: VoiceConversationController] = [:]

    // A connection can change underneath an exchange. Its locally dictated prompt
    // identifies the turn even when the next history page contains only the answer.
    private var pendingVoicePrompt: (session: UUID, id: String)?

    func trackVoicePrompt(_ id: String?, in sessionId: UUID) {
        guard sessionId == appState?.activeSessionId else { return }
        pendingVoicePrompt = nil
        guard let id, let ctrl = activeController, ctrl.isEnabled, ctrl.state != .inactive else { return }
        pendingVoicePrompt = (sessionId, id)
    }

    func recoverVoiceReply(in sessionId: UUID, missed: Set<String>) {
        guard let pending = pendingVoicePrompt, pending.session == sessionId,
              let appState, appState.activeSessionId == sessionId,
              let ctrl = activeController, ctrl.isEnabled, !ctrl.context.isSuspended,
              ctrl.state == .waitingForAgent, !ctrl.context.isAwaitingTTSStart else { return }
        let messages = appState.messages(for: sessionId)
        guard let prompt = messages.lastIndex(where: { $0.type == .user && $0.id == pending.id }) else { return }
        let turn = messages.dropFirst(prompt + 1).prefix { $0.type != .user }
        guard let reply = turn.last(where: { $0.type == .assistant && missed.contains($0.id) }),
              reply.id != appState.sessions[sessionId]?.lastHeardAssistantMessageId else { return }
        processAppEvent(AppEvent(sessionId: sessionId, type: .agentResponse(text: reply.text, itemId: reply.id)),
                        isActiveSession: true)
    }

    /// The controller of the active session, the only one whose effects run.
    public var activeController: VoiceConversationController? {
        guard let sessionId = appState?.activeSessionId else { return nil }
        return controllers[sessionId]
    }

    private weak var appState: AppState?

    /// Whether the FSM is enabled at all.
    private var isEnabledFlag: Bool = false

    public var debugMode: Bool = false

    /// Receives the FSMs' debug events. Setting it reaches the existing controllers; later ones
    /// inherit it.
    public var debugEventSink: ((FSMDebugEvent) -> Void)? {
        didSet {
            for controller in controllers.values {
                controller.onDebugEvent = debugEventSink
            }
        }
    }

    private weak var voiceManager: VoiceServicesContainer?

    private weak var ttsService: SharedTTSService?

    /// Takes what the FSM reads aloud instead of `ttsService` when set: a test's TTS mock,
    /// since a test host has no audio (the engine session tests).
    weak var speechOverride: TTSServiceProtocol?

    /// What was to be said while another app has the audio. It is said once it is back, unless its moment passed.
    private var waitingForAudio: [(text: String, sessionId: UUID?)] = []

    /// Feedback sounds
    private weak var feedbackSounds: FeedbackSounds?

    // MARK: - Callbacks

    /// A transcription is ready to go to the agent.
    public var onTranscriptionReady: ((String) -> Void)?

    /// The user changed sessions in the middle of an utterance and its text was rescued. It belongs
    /// to the session it was spoken in, not to the new active one. Parameters: (originSessionId,
    /// transcribedText)
    public var onSpeechInterruptedBySessionSwitch: ((UUID, String) -> Void)?

    /// What the user dictated waits in the session's text field. Parameters: (sessionId, text)
    public var onKeepDictation: ((UUID, String) -> Void)?

    /// The user said their answer to a permission. Parameters: (sessionId, requestId, granted, always)
    public var onRespondPermission: ((UUID, String, Bool, Bool) -> Void)?

    /// Cancels the agent's operation. Parameter: sessionId
    public var onCancelAgentOperation: ((UUID) -> Void)?

    /// The user said their answer to a part of an AskUserQuestion.
    /// Parameters: (sessionId, requestId, questionIndex, optionIndex), both 0-based
    public var onAnswerAskUserQuestion: ((UUID, String, Int, Int) -> Void)?

    /// Updates the Live Activity (iOS).
    public var onLiveActivityUpdate: ((String, String?) -> Void)?

    public var onFSMStateChanged: (() -> Void)?

    /// Voice was turned on, with the handoff setting enabled. Fire-and-forget.
    public var onVoiceActivated: (() -> Void)?

    /// Asks the other device to release voice before turning it on here.
    /// Returns false when there is no one to ask.
    public var onHandoffRequest: (() -> Bool)?

    // MARK: - Private

    private var cancellables = Set<AnyCancellable>()

    /// Waits for the other device's answer to the handoff, up to a limit.
    private var handoffTimeoutTask: Task<Void, Never>? {
        didSet { appState?.isAwaitingVoiceHandoff = handoffTimeoutTask != nil }
    }
    private var ttsObservation: AnyCancellable?

    /// Loads the services; kept to cancel it if voice stops first.
    private var initTask: Task<Void, Never>?

    /// Plays the processing tone when the agent works in silence for long.
    private var processingFeedbackTimer: Timer?

    /// Rescues the FSM from states whose way out is an external callback that never came (a lost
    /// tone, a hung analyzer, an initialization that does not end).
    private var stateWatchdogTimer: Timer?

    /// When the last sound played, to measure the silence.
    private var lastSoundTime: Date = Date()

    // MARK: - Initialization

    public init(appState: AppState) {
        self.appState = appState
        setupStateObservers()
    }

    // MARK: - Controller Management

    /// Gets the controller of a session, creating it if needed.
    public func controller(for sessionId: UUID) -> VoiceConversationController {
        if let existing = controllers[sessionId] {
            return existing
        }

        let controller = VoiceConversationController()
        controller.delegate = self
        controller.debugMode = debugMode
        controller.sessionId = sessionId
        controller.appState = appState
        controller.debugSessionLabel = String(sessionId.uuidString.prefix(8))
        controller.onDebugEvent = debugEventSink
        controllers[sessionId] = controller

        if sessionId == appState?.activeSessionId {
            controller.isEnabled = isEnabledFlag
        }

        Logger.voiceFSM.info("Created controller for session \(sessionId, privacy: .public)")
        return controller
    }

    // A snapshot can settle a request without another event (e.g. after reconnecting).
    func reconcileVoicePermission(for sessionId: UUID) {
        controllers[sessionId]?.reconcilePermission()
    }

    /// The answer to a part of the session's question did not go.
    func questionPartReopened(in sessionId: UUID) {
        controllers[sessionId]?.askQuestionPartAgain()
    }

    /// The answer to the session's permission `requestId` is going out: its voice stops reading it or listening for it.
    func permissionAnswerSent(in sessionId: UUID, requestId: String, granted: Bool) {
        controllers[sessionId]?.send(.permissionAnswerSent(granted: granted, requestId: requestId))
    }

    public func removeController(for sessionId: UUID) {
        if pendingVoicePrompt?.session == sessionId { pendingVoicePrompt = nil }
        if let controller = controllers[sessionId], controller.isEnabled, controller.state != .inactive {
            let othersWithVoice = controllers.values.filter {
                $0 !== controller && $0.isEnabled && $0.state != .inactive
            }
            if sessionId == appState?.activeSessionId {
                // The session voice follows closes. On the Mac it closes before the window
                // moves (`MacOpenPanels.finalizeSessionClose`), so its machine is still the
                // active one: deactivating it stops its reading, its queue and the services.
                // Voice then ends in every session it was carried to too: suspended, they
                // would resume over the services just stopped (or, never there, start while
                // the reading still sounded and stay in initializing).
                controller.send(.userDeactivatedVoice)
                othersWithVoice.forEach { $0.send(.userDeactivatedVoice) }
            } else if othersWithVoice.isEmpty {
                // Closing another session: the shared services (audio, VAD, ASR) stay while
                // voice is on in some other session.
                controller.send(.userDeactivatedVoice)
            }
        }
        controllers.removeValue(forKey: sessionId)
        Logger.voiceFSM.info("Removed controller for session \(sessionId, privacy: .public)")
    }

    /// The session the voice layer last switched to. A single user switch reaches
    /// `handleSessionChanged` twice with the same arguments (AppState's didSet callback and the
    /// deferred `.sessionChanged`), and a second pass would suspend and resume the controllers again
    /// and play the ready tone over itself.
    private var voiceActiveSessionId: UUID?

    public func handleSessionChanged(from oldSessionId: UUID?, to newSessionId: UUID?) {
        if oldSessionId != newSessionId { pendingVoicePrompt = nil }
        guard newSessionId != voiceActiveSessionId else { return }
        voiceActiveSessionId = newSessionId
        handoffTimeoutTask?.cancel()
        handoffTimeoutTask = nil

        stopProcessingFeedbackTimer()
        waitingForAudio = []

        // The user was in the session being left, so its last reply counts as heard.
        if let oldId = oldSessionId,
           let latest = lastAssistantMessageId(sessionId: oldId) {
            appState?.updateSession(oldId) { $0.lastHeardAssistantMessageId = latest }
        }

        // Read whether voice was on before suspending it. If that controller is already gone (its
        // session was closed), any other one with voice on counts.
        let wasVoiceActive: Bool
        if let oldId = oldSessionId, let oldCtrl = controllers[oldId] {
            wasVoiceActive = oldCtrl.state != .inactive
        } else {
            wasVoiceActive = controllers.values.contains { $0.isEnabled && $0.state != .inactive }
        }

        if let oldId = oldSessionId, let oldCtrl = controllers[oldId] {
            // Stop the TTS and the VAD by hand: the effects of the suspension will not run, since
            // this is no longer the activeController.
            if oldCtrl.state == .speaking {
                stopSpeaking()
            }

            // The user was in the middle of a sentence: send what was transcribed so far to the
            // session it was spoken in. The snapshot already stops the analyzer's feed, so the
            // pauseListening below is harmless.
            Logger.voiceFSM.debug("handleSessionChanged: oldCtrl.state=\(String(describing: oldCtrl.state), privacy: .public)")
            if oldCtrl.state == .capturing {
                let snapshot = voiceManager?.audioCapture.snapshotCurrentUtterance()
                Logger.voiceFSM.info("Session switch mid-capture: snapshot=\(snapshot ?? "<nil>", privacy: .public) for origin \(oldId.uuidString.prefix(8), privacy: .public)")
                if let text = snapshot, !text.isEmpty {
                    leave(text, saidIn: oldId, to: oldCtrl.context)
                }
            }

            voiceManager?.pauseListening()

            if oldCtrl.state != .inactive {
                oldCtrl.send(.sessionSuspended)
            }
            // The old controller stays enabled: it must keep following its agent's events.
        }

        let isAudioInterrupted = oldSessionId.flatMap { controllers[$0] }?.context.isAudioInterrupted ?? false
        appState?.isVoiceCarriedIn = false
        appState?.voiceFailure = nil
        if let newId = newSessionId {
            let newCtrl = controller(for: newId)
            newCtrl.isEnabled = isEnabledFlag

            // Voice moves to the new session only if it was on in the previous one.
            if isEnabledFlag && wasVoiceActive {
                if newCtrl.state == .inactive {
                    let servicesUp = voiceManager?.servicesLoaded == true
                    // Voice is already on and its services up: the machine waits in
                    // .initializing only for the ready tone, and the bar keeps voice's
                    // controls rather than the spinner of voice starting from off.
                    appState?.isVoiceCarriedIn = servicesUp
                    newCtrl.send(.userActivatedVoice)
                    newCtrl.carryAudioInterruption(isAudioInterrupted)
                    // With the services loaded, resolve it synchronously to avoid a frame in
                    // .initializing (orange) before .listeningReady (blue).
                    if servicesUp {
                        // The task that .initializeServices created is no longer needed.
                        initTask?.cancel()
                        initTask = nil
                        newCtrl.send(.servicesReady)
                    }
                } else {
                    newCtrl.carryAudioInterruption(isAudioInterrupted)
                    newCtrl.send(.sessionResumed)
                }
            } else if newCtrl.state != .inactive {
                // Voice is off by now, but this controller was left suspended.
                newCtrl.send(.userDeactivatedVoice)
            }

            // The mutes are not touched here: they are global and already live in AppState.
            appState?.voiceFSMState = newCtrl.state

            // Read aloud a reply that arrived while the user was in another session.
            maybeAutoReadLastAssistantMessage(sessionId: newId)
        } else {
            appState?.voiceFSMState = .inactive
            tearDownRecordingMode()
        }
    }

    /// The one way out of recording mode, shared by the two paths that close it: no active session,
    /// and the FSM reaching `.inactive`. The order matters: `wasTake` is read before the reset, and
    /// the audio segment closes before the video. The overlay and the video source live exactly as
    /// long as recording mode.
    private func tearDownRecordingMode() {
        let wasTake = appState?.isVoiceTakeRecording ?? false
        SharedAudioCapture.recordingModeArmed = false
        stopRecordingSegment()
        appState?.isVoiceTakeRecording = false
        appState?.isRecordingModeActive = false
        SessionVideoRecordingHook.recorder?.stopRecording()
        SessionVideoRecordingHook.recorder?.endOverlay()
        LiveVideoSourceHook.manager?.stopForTake()
        if wasTake {
            SessionRecordingProgress.shared.begin()
        }
    }

    /// Opens a new take inside the voice conversation in progress, without restarting the audio
    /// engine (see `SharedAudioCapture.startRecordingSegment`).
    public func startRecordingSegment() {
        voiceManager?.audioCapture.startRecordingSegment()
    }

    /// Closes the take in progress, if any, and exports it without waiting for the voice conversation
    /// to end (see `SharedAudioCapture.stopRecordingSegment`). Idempotent.
    public func stopRecordingSegment() {
        voiceManager?.audioCapture.stopRecordingSegment()
    }

    /// ID of the last complete reply of the assistant in the session, or nil.
    private func lastAssistantMessageId(sessionId: UUID) -> String? {
        guard let msgs = appState?.sessions[sessionId]?.messages else { return nil }
        return msgs.last(where: { $0.type == .assistant && $0.isComplete })?.id
    }

    /// Reads the assistant's last message aloud on entering the session, if the setting is on, voice
    /// is on in this session, the speaker is not muted and that message was not heard yet.
    private func maybeAutoReadLastAssistantMessage(sessionId: UUID) {
        guard CloudSettingsService.shared.autoReadLastMessage else { return }
        guard let ctrl = controllers[sessionId],
              ctrl.isEnabled,
              ctrl.state != .inactive,
              !(appState?.isSpeakerMuted ?? false) else { return }
        guard let snap = appState?.sessions[sessionId] else { return }
        guard let lastMsg = snap.messages.last(where: { $0.type == .assistant && $0.isComplete }) else { return }
        if snap.lastHeardAssistantMessageId == lastMsg.id { return }

        let text = lastMsg.text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }

        // Mark it now, so that quick changes of session do not read it several times.
        appState?.updateSession(sessionId) { $0.lastHeardAssistantMessageId = lastMsg.id }
        Logger.voiceFSM.info("Auto-reading last assistant message on session return: \(sessionId.uuidString.prefix(8), privacy: .public) msg=\(lastMsg.id, privacy: .public)")

        // A short margin for the session's UI to settle. If the user changes sessions again
        // meanwhile, the reading is dropped.
        let msgId = lastMsg.id
        Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: 500_000_000)
            guard let self = self else { return }
            guard self.appState?.activeSessionId == sessionId else { return }
            guard let ctrl = self.controllers[sessionId],
                  ctrl.isEnabled,
                  ctrl.state != .inactive,
                  !(self.appState?.isSpeakerMuted ?? false) else { return }
            // Do not read an old message over the user, who may have started speaking during the
            // margin.
            guard ctrl.state != .capturing, ctrl.state != .transcribing else {
                Logger.voiceFSM.info("Auto-read cancelado: el usuario está hablando (\(String(describing: ctrl.state), privacy: .public))")
                return
            }
            // If a newer message arrived meanwhile, read that one instead, unless the voice
            // machine took it already (`processAppEvent`): it is read, queued or held there.
            let effectiveText: String
            let effectiveId: String
            if let newer = self.appState?.sessions[sessionId]?.messages.last(where: { $0.type == .assistant && $0.isComplete }),
               newer.id != msgId {
                guard self.appState?.sessions[sessionId]?.lastHeardAssistantMessageId != newer.id else { return }
                effectiveText = newer.text.trimmingCharacters(in: .whitespacesAndNewlines)
                effectiveId = newer.id
            } else {
                effectiveText = text
                effectiveId = msgId
            }
            guard !effectiveText.isEmpty else { return }
            self.appState?.updateSession(sessionId) { $0.lastHeardAssistantMessageId = effectiveId }
            self.speakReply(effectiveText, for: sessionId)
        }
    }

    public func configure(
        voiceManager: VoiceServicesContainer,
        ttsService: SharedTTSService,
        feedbackSounds: FeedbackSounds
    ) {
        self.voiceManager = voiceManager
        self.ttsService = ttsService
        self.feedbackSounds = feedbackSounds

        setupServiceCallbacks()
        followActiveVoiceTerms(into: voiceManager.audioCapture)
        startStateWatchdog()
    }

    /// The recognizer is biased toward the vocabulary the engine gives for the session the
    /// voice speaks to: the capture gets the active session's terms now and on every change,
    /// and uses them from its next utterance, without restarting.
    private func followActiveVoiceTerms(into audioCapture: SharedAudioCapture) {
        guard let appState else { return }
        appState.onActiveVoiceTermsChanged = { [weak audioCapture] terms in
            audioCapture?.setSessionTerms(terms)
        }
        audioCapture.setSessionTerms(appState.activeVoiceTerms)
    }

    // MARK: - VoiceConversationDelegate

    public func voiceController(
        _ controller: VoiceConversationController,
        didTransitionFrom oldState: VoiceConversationState,
        to newState: VoiceConversationState,
        on event: VoiceConversationEvent
    ) {
        let talked = oldState == .capturing || oldState == .transcribing
        guard controller === activeController else {
            // The bubble of what was said in a session left meanwhile ends with it, whatever became of it.
            if talked, newState != oldState { LiveTranscript.shared.dropped() }
            return
        }
        // The answer being said was dropped, given by other means; its bubble leaves with it.
        switch event {
        case .permissionCleared, .permissionAnswerSent:
            if talked, newState == .waitingForAgent { LiveTranscript.shared.dropped() }
        default: break
        }

        // Without animations: they would make SwiftUI keep intermediate view trees during quick
        // transitions, where a button gesture in flight can reach a freed closure (EXC_BAD_ACCESS).
        var transaction = Transaction()
        transaction.disablesAnimations = true
        withTransaction(transaction) {
            appState?.voiceFSMState = newState
            if newState == .initializing || newState == .capturing || newState == .inactive { appState?.voiceFailure = nil }
            if newState != .initializing { appState?.isVoiceCarriedIn = false }
            // The mutes are not synced here: `processAppAction` sets them in AppState, and a
            // controller's transition must not overwrite a global value.
        }

        // Recording mode ends with the voice, so that the next conversation does not record unasked.
        if newState == .inactive {
            pendingVoicePrompt = nil
            tearDownRecordingMode()
        }

        onFSMStateChanged?()

        // Tell the other devices only when voice really turns on.
        if oldState == .inactive && newState != .inactive && CloudSettingsService.shared.voiceHandoff {
            onVoiceActivated?()
        }

        scheduleHeldResponsesFlush(for: controller)
    }

    // MARK: - Held replies

    /// Quiet time in listeningReady before the held replies are read.
    private static let heldResponsesQuietDelay: Duration = .seconds(2)
    private var heldResponsesFlushTask: Task<Void, Never>?

    /// Restarted on every transition: any activity of the user or the FSM
    /// postpones the reading, and leaving listeningReady cancels it.
    private func scheduleHeldResponsesFlush(for controller: VoiceConversationController) {
        heldResponsesFlushTask?.cancel()
        heldResponsesFlushTask = nil
        guard controller.state == .listeningReady, controller.context.hasUnsentNotice || !controller.context.heldResponses.isEmpty else { return }
        heldResponsesFlushTask = Task { @MainActor [weak self, weak controller] in
            try? await Task.sleep(for: Self.heldResponsesQuietDelay)
            guard !Task.isCancelled, let self, let controller, controller === self.activeController else { return }
            controller.send(.heldResponsesFlushDue)
        }
    }

    public func voiceController(
        _ controller: VoiceConversationController,
        didEncounterError error: String
    ) {
        Logger.voiceFSM.error("Error: \(error, privacy: .public)")
    }

    public func voiceController(
        _ controller: VoiceConversationController,
        execute effect: VoiceSideEffect
    ) {
        guard controller === activeController else {
            // Other controllers' effects do not run, except for the text of a session that stopped
            // being active in the middle of its transcription: it goes to that session, by the
            // same path as an utterance cut short by the change.
            guard let originId = sessionId(for: controller) else { return }
            switch effect {
            case .sendToAgent(let text):
                Logger.voiceFSM.info("sendToAgent of an inactive controller: to its session \(originId, privacy: .public)")
                onSpeechInterruptedBySessionSwitch?(originId, text)
            case .keepDictation(let text):
                onKeepDictation?(originId, text)
            default:
                break
            }
            return
        }

        switch effect {
        // MARK: - Services
        case .initializeServices:
            // Loading the models starts the capture: with the mic muted it starts muted.
            syncInputMute()
            initTask?.cancel()
            initTask = Task {
                let ok = await voiceManager?.initializeIfNeeded() ?? false
                guard !Task.isCancelled else { return }
                if ok {
                    controller.send(.servicesReady)
                } else {
                    let reason = voiceManager?.lastInitError ?? L10n.voiceInitFailed
                    controller.send(.initializationFailed(error: reason))
                }
            }

        case .stopAllServices:
            waitingForAudio = []
            initTask?.cancel()
            initTask = nil
            voiceManager?.stopAll(unloadModels: true)

        case .pauseAllServices:
            waitingForAudio = []
            initTask?.cancel()
            initTask = nil
            voiceManager?.stopAll(unloadModels: false)

        // MARK: - VAD
        case .startVAD:
            runCaptureStep(for: .start)

        case .pauseVAD:
            runCaptureStep(for: .pause)

        case .resumeVAD:
            runCaptureStep(for: .resume)

        case .configureVADForPermission:
            voiceManager?.startWaitingPermission()

        case .configureVADNormal:
            voiceManager?.stopWaitingPermission()

        // MARK: - ASR
        case .transcribeAudio(let samples):
            let id = controller.transcriptionID
            // Claim the finished phrase before a mute clears the live capture.
            let pending = voiceManager?.audioCapture.pendingTranscription
            voiceManager?.audioCapture.pendingTranscription = nil
            Task {
                guard controller.state == .transcribing, controller.transcriptionID == id else { return }
                // Check pending text from AudioCapture (streaming transcription)
                if let text = pending, !text.isEmpty {
                    controller.send(.transcriptionCompleted(text: text))
                } else if !samples.isEmpty {
                    // Fallback: batch transcription (e.g., from VoiceTestView)
                    let addPadding = voiceManager?.useShortWordPadding ?? false
                    let text = await voiceManager?.asrService.transcribe(samples, addPadding: addPadding)
                    guard controller.state == .transcribing, controller.transcriptionID == id else { return }
                    if let text {
                        controller.send(.transcriptionCompleted(text: text))
                    } else {
                        appState?.voiceFailure = voiceManager?.asrService.errorMessage
                        controller.send(.transcriptionFailed(error: "No transcription"))
                    }
                } else {
                    controller.send(.transcriptionFailed(error: "No transcription"))
                }
            }

        // MARK: - TTS
        case .speakResponse(let text):
            speakReply(text, for: sessionId(for: controller))

        case .speakPermissionPrompt(let tool, let allowAlways):
            let message: String
            if let part = askedPart(controller) {
                message = Self.questionPrompt(part.question)
            } else {
                let lang = ttsService?.selectedLanguage ?? "en"
                message = VoiceLocalization.permissionMessage(tool: tool, detail: nil, language: lang, allowAlways: allowAlways)
            }
            let messagePreview = String(message.prefix(80))
            let ttsStatus = ttsService != nil ? "available" : "nil"
            Logger.voiceFSM.debug("speakPermissionPrompt: message=\(messagePreview), ttsService=\(ttsStatus)")
            speak(message, for: sessionId(for: controller))

        case .stopTTS:
            stopSpeaking()

        // MARK: - Feedback
        case .playReadyTone:
            feedbackSounds?.playReadyTone(completion: { [weak self, weak controller] in
                // Wait for the output latency (25 ms at least) plus a margin, to avoid the speaker's echo.
                // getOutputLatency asks CoreAudio's HAL and can block during a Bluetooth transition, so it
                // never runs on the main thread.
                DispatchQueue.global(qos: .userInitiated).async {
                    let outputLatency = max(Self.getOutputLatency(), 0.025)
                    let totalDelay = outputLatency + 0.150
                    DispatchQueue.main.asyncAfter(deadline: .now() + totalDelay) {
                        // If another TTS started meanwhile (a further chunk, a late reply), this
                        // readyToneCompleted is stale: it would open the VAD with the TTS sounding and
                        // the mic would transcribe it. That chunk's ttsFinishedSpeaking plays its own
                        // tone.
                        guard let self else { return }
                        let ttsActive = (self.ttsService?.isSpeaking ?? false)
                            || (self.voiceManager?.audioCapture.isTTSPlaying ?? false)
                        if ttsActive {
                            Logger.voiceFSM.info("readyToneCompleted descartado: TTS activo (chunk nuevo en la ventana del tono)")
                            return
                        }
                        controller?.send(.readyToneCompleted)
                    }
                }
            })

        case .playSentTone:
            feedbackSounds?.playSentTone()

        case .playToolTone:
            feedbackSounds?.playToolTone()

        case .playErrorTone:
            // There is no error tone.
            break

        case .playProcessingTone:
            if !(appState?.isSpeakerMuted ?? false) && !(ttsService?.isSpeaking ?? false) {
                feedbackSounds?.playProcessingTone()
                lastSoundTime = Date()
            }

        case .startProcessingFeedback:
            startProcessingFeedbackTimer()

        case .stopProcessingFeedback:
            stopProcessingFeedbackTimer()

        case .markProcessingStarted:
            lastSoundTime = Date()

        case .markMessageSent:
            break

        case .speakUnsentNotice:
            speak(Spoken.messageNotSent(language: ttsService?.selectedLanguage ?? "en"), for: sessionId(for: controller))

        case .speakCompactingMessage:
            let lang = ttsService?.selectedLanguage ?? "en"
            speak(VoiceLocalization.compactingSession(language: lang), for: sessionId(for: controller))

        // MARK: - Agent
        case .sendToAgent(let text):
            LiveTranscript.shared.sent()
            onTranscriptionReady?(text)

        case .keepDictation(let text):
            LiveTranscript.shared.dropped()
            if let sessionId = sessionId(for: controller) { onKeepDictation?(sessionId, text) }

        case .sendPermissionResponse(let granted, let always, let requestId):
            guard let sessionId = controller.sessionId, let requestId,
                  controller.activeSession?.waitsForVoice(on: requestId) == true else {
                Logger.voiceFSM.warning("sendPermissionResponse: its permission is no longer pending")
                break
            }
            Logger.voiceFSM.debug("sendPermissionResponse: sessionId=\(sessionId), granted=\(granted), always=\(always)")

            // Highlight the chosen button and give the user time to see it before sending.
            let selection: PermissionResponseSelection = !granted ? .deny : (always ? .always : .allow)
            appState?.updateSession(sessionId) { $0.voiceSelectedPermissionResponse = selection }
            Task { @MainActor [weak self] in
                try? await Task.sleep(nanoseconds: 600_000_000)
                guard self?.appState?.sessions[sessionId]?.waitsForVoice(on: requestId) == true else { return }
                self?.onRespondPermission?(sessionId, requestId, granted, always)
            }

        case .processPermissionTranscription(let text):
            // Only the permission the user heard: another one may wait by now.
            guard let requestId = controller.context.pendingPermissionRequestId, let session = controller.activeSession,
                  session.waitsForVoice(on: requestId) else {
                controller.reconcilePermission()
                break
            }
            let response = VoiceLocalization.detectPermissionResponse(text, language: ttsService?.selectedLanguage)
            let responseDesc = "affirmative=\(response.affirmative), negative=\(response.negative), always=\(response.always)"

            // The part the user heard, whatever part the session shows.
            if let part = askedPart(controller) {
                Logger.voiceFSM.debug("processPermissionTranscription (question part \(part.index + 1)): text='\(text)', response=\(responseDesc)")
                // Match the options before cancel/allow: a label may contain a word that means one of
                // them. «Allow» with no option named is the first one.
                if let index = Self.matchOptionLabel(text, options: part.question.options) {
                    onAnswerAskUserQuestion?(session.id, requestId, part.index, index)
                } else if response.negative && part.index == 0 {
                    // Cancelled before any answer was sent.
                    controller.send(.userRespondedPermission(granted: false, always: false, requestId: requestId))
                } else if response.affirmative {
                    onAnswerAskUserQuestion?(session.id, requestId, part.index, 0)
                } else {
                    Logger.voiceFSM.debug("AskUserQuestion response not understood, repeating")
                    speak(Self.questionPrompt(part.question), for: session.id)
                }
                break
            }

            let allowAlways = session.pendingPermissionAllowAlways
            Logger.voiceFSM.debug("processPermissionTranscription: text='\(text)', response=\(responseDesc), allowAlways=\(allowAlways)")
            if response.always {
                // «Always» where it is not offered is a plain «allow».
                controller.send(.userRespondedPermission(granted: true, always: allowAlways, requestId: requestId))
            } else if response.negative {
                controller.send(.userRespondedPermission(granted: false, always: false, requestId: requestId))
            } else if response.affirmative {
                controller.send(.userRespondedPermission(granted: true, always: false, requestId: requestId))
            } else {
                Logger.voiceFSM.debug("Permission response not understood, repeating prompt")
                speak(VoiceLocalization.permissionNotUnderstood(language: ttsService?.selectedLanguage ?? "es",
                                                               allowAlways: allowAlways), for: session.id)
            }

        case .cancelAgentOperation:
            if let sessionId = sessionId(for: controller) {
                Logger.voiceFSM.debug("cancelAgentOperation: sessionId=\(sessionId)")
                onCancelAgentOperation?(sessionId)
            } else {
                Logger.voiceFSM.warning("cancelAgentOperation: controller sin sesión conocida")
            }

        // MARK: - UI
        case .notifyLiveActivity(let state, let message):
            onLiveActivityUpdate?(state, message)

        case .showError(let message):
            Logger.voiceFSM.error("Error to show: \(message, privacy: .public)")
            if controller.state == .error { appState?.voiceFailure = message }
        }
    }

    // MARK: - Voice Handoff

    /// Turns voice on after the handoff: asks the other device, waits for its answer or the timeout,
    /// then activates the FSM.
    private func activateVoiceWithHandoff(_ ctrl: VoiceConversationController) {
        guard handoffTimeoutTask == nil else { return } // Already waiting for the handoff

        if CloudSettingsService.shared.voiceHandoff,
           let onHandoffRequest = onHandoffRequest,
           onHandoffRequest() {
            Logger.voiceFSM.debug("Handoff request sent, waiting for response...")
            handoffTimeoutTask = Task { [weak self, weak ctrl] in
                try? await Task.sleep(nanoseconds: 1_500_000_000)
                guard !Task.isCancelled, let self, let ctrl else { return }
                Logger.voiceFSM.debug("Handoff timeout - activating voice anyway")
                ctrl.send(.userActivatedVoice)
                self.handoffTimeoutTask = nil
            }
        } else {
            // No handoff: disabled, no callback, or no connection.
            ctrl.send(.userActivatedVoice)
        }
    }

    /// The other device confirmed that it released the audio.
    public func handoffResponseReceived() {
        guard handoffTimeoutTask != nil else { return }
        handoffTimeoutTask?.cancel()
        Logger.voiceFSM.debug("Handoff response received - activating voice")
        activeController?.send(.userActivatedVoice)
        handoffTimeoutTask = nil
    }

    // MARK: - Service Callbacks

    private func setupServiceCallbacks() {
        guard let voiceManager = voiceManager else { return }

        voiceManager.audioCapture.onSpeechStart = { [weak self] in
            self?.activeController?.send(.speechStarted)
        }

        voiceManager.audioCapture.onAudioReady = { [weak self] samples in
            self?.activeController?.send(.speechEnded(audioSamples: samples))
        }

        voiceManager.audioCapture.onSpeechDiscarded = { [weak self] in
            self?.activeController?.send(.speechDiscarded)
        }

        ttsService?.onSpeakSkipped = { [weak self] in self?.speechSkipped() }

        ttsObservation = ttsService?.isSpeakingPublisher
            .removeDuplicates()
            .sink { [weak self] isSpeaking in
                guard let self = self else { return }
                guard let ctrl = self.activeController, ctrl.isEnabled else { return }

                if isSpeaking {
                    ctrl.send(.ttsStartedSpeaking)
                } else {
                    ctrl.send(self.ttsService?.playedToTheEnd == true ? .ttsFinishedSpeaking : .ttsCut)
                }
            }

        // Audio interruption callbacks
        voiceManager.onAudioInterrupted = { [weak self] in
            self?.activeController?.send(.audioInterrupted)
        }
        voiceManager.onAudioRecovered = { [weak self] in
            guard let self else { return }
            // First what waited: a permission that waits too is read after it, not as part of it.
            let waiting = waitingForAudio
            waitingForAudio = []
            for speech in waiting { say(speech.text, for: speech.sessionId) }
            activeController?.send(.audioRecovered)
        }
        voiceManager.onAudioRecoveryFailed = { [weak self] reason in
            self?.activeController?.send(.audioRecoveryFailed(reason: reason))
        }

        // Persistent silence (mic muted at its source, lid closed) does not go through the voice
        // FSM: it is information, not a change of state. The mic button shows it.
        voiceManager.onHearingSilenceChanged = { [weak self] hearing in
            self?.appState?.isMicHearingSilence = hearing
        }

        // Bluetooth headphones lost without a takeover, with the setting to end voice on disconnect:
        // turn it off in every active controller. The active one also stops the audio.
        voiceManager.onBluetoothHeadphonesLost = { [weak self] in
            guard let self else { return }
            var deactivated: [String] = []
            for (sessionId, ctrl) in self.controllers where ctrl.isEnabled && ctrl.state != .inactive {
                deactivated.append(String(sessionId.uuidString.prefix(8)))
                ctrl.send(.userDeactivatedVoice)
            }
            Logger.voiceFSM.info("Headphones lost: voice deactivated on [\(deactivated.joined(separator: ", "), privacy: .public)]")
        }

    }

    // MARK: - State Observers

    private func setupStateObservers() {
        #if os(macOS)
        setupSleepWakeObservers()
        #endif
    }

    #if os(macOS)
    /// Turns voice off when the Mac goes to sleep and, on wake, in any controller still active: the
    /// audio capture does not start again by itself after a sleep.
    private func setupSleepWakeObservers() {
        // NSWorkspace posts these notifications only in its own notificationCenter, never in
        // NotificationCenter.default.
        //
        // MainActor.assumeIsolated runs the handlers synchronously: willSleepNotification arrives on
        // the main thread and the teardown must finish before the system sleeps. A Task would be
        // queued and might not run in time.
        let workspaceCenter = NSWorkspace.shared.notificationCenter

        workspaceCenter.publisher(for: NSWorkspace.willSleepNotification)
            .sink { [weak self] _ in
                Logger.voiceFSM.info("NSWorkspace.willSleepNotification received")
                MainActor.assumeIsolated {
                    self?.handleSystemWillSleep(reason: "willSleep")
                }
            }
            .store(in: &cancellables)

        // This one also arrives on closing the lid when the system does not fully sleep (clamshell
        // with an external display or a charger). With the lid closed the built-in mic stops working
        // and the AirPods may disconnect, so voice turns off too.
        workspaceCenter.publisher(for: NSWorkspace.screensDidSleepNotification)
            .sink { [weak self] _ in
                Logger.voiceFSM.info("NSWorkspace.screensDidSleepNotification received")
                MainActor.assumeIsolated {
                    self?.handleSystemWillSleep(reason: "screensDidSleep")
                }
            }
            .store(in: &cancellables)

        workspaceCenter.publisher(for: NSWorkspace.didWakeNotification)
            .sink { [weak self] _ in
                Logger.voiceFSM.info("NSWorkspace.didWakeNotification received")
                MainActor.assumeIsolated {
                    self?.handleSystemDidWake()
                }
            }
            .store(in: &cancellables)

        workspaceCenter.publisher(for: NSWorkspace.screensDidWakeNotification)
            .sink { [weak self] _ in
                Logger.voiceFSM.info("NSWorkspace.screensDidWakeNotification received")
                MainActor.assumeIsolated {
                    self?.handleSystemDidWake()
                }
            }
            .store(in: &cancellables)
    }

    private func handleSystemWillSleep(reason: String) {
        // Every controller, not only the active one: after a change of session just before the sleep,
        // another one may still be active, and its UI would come back frozen.
        var deactivated: [String] = []
        for (sessionId, ctrl) in controllers where ctrl.isEnabled && ctrl.state != .inactive {
            deactivated.append("\(sessionId.uuidString.prefix(8))=\(ctrl.state)")
            ctrl.send(.userDeactivatedVoice)
        }

        stopProcessingFeedbackTimer()

        if deactivated.isEmpty {
            Logger.voiceFSM.info("willSleep(\(reason, privacy: .public)): no active voice controllers")
        } else {
            Logger.voiceFSM.info("willSleep(\(reason, privacy: .public)): deactivated voice on [\(deactivated.joined(separator: ", "), privacy: .public)]")
        }
    }

    private func handleSystemDidWake() {
        // Safety net for a sleep that sent no notification (dark wakes, clamshell). It has to run
        // before the user can touch the voice button: a tap in that stale state can crash in
        // SwiftUI's `_ButtonGesture`.
        var rescued: [String] = []
        for (sessionId, ctrl) in controllers where ctrl.isEnabled && ctrl.state != .inactive {
            rescued.append("\(sessionId.uuidString.prefix(8))=\(ctrl.state)")
            ctrl.send(.userDeactivatedVoice)
        }

        if rescued.isEmpty {
            Logger.voiceFSM.info("didWake: voice already inactive (clean)")
        } else {
            Logger.voiceFSM.warning("didWake: rescued stale voice controllers [\(rescued.joined(separator: ", "), privacy: .public)] — willSleep did not run in time")
        }
    }
    #endif

    // MARK: - Event Bridge

    /// Translates an AppEvent into the FSM's event and sends it.
    public func processAppEvent(_ event: AppEvent, isActiveSession: Bool) {
        guard let sessionId = event.sessionId else { return }

        // A late transcription can fail after sessionClosed removed its controller.
        if case .promptNotSent = event.type {
            if pendingVoicePrompt?.session == sessionId { pendingVoicePrompt = nil }
            guard controllers[sessionId] != nil else { return }
        }

        let ctrl = controller(for: sessionId)
        ctrl.reconcilePermission()

        // The agent's events are always processed, also in a suspended session, so that its FSM keeps
        // up. Side effects only run for the activeController (see voiceController(_:execute:)).

        switch event.type {
        case .backgroundTurnStarted:
            ctrl.send(.backgroundTurnStarted)

        case .processingStarted:
            ctrl.send(.agentProcessingStarted)

        case .processingFinished:
            ctrl.send(.agentProcessingFinished)

        case .promptNotSent:
            ctrl.send(.promptNotSent)

        case .permissionRequested(let permission), .permissionRouteChanged(let permission, true):
            guard !ctrl.context.isWaitingPermission, let session = ctrl.activeSession,
                  session.hasVoicePermission, session.pendingPermissionRequestId == permission.requestId else { break }
            ctrl.send(.agentRequestedPermission(
                tool: permission.tool,
                message: permission.message,
                allowAlways: permission.allowAlways
            ))

        case .terminalUserInput:
            // No transition: the engine's events tell what became of a pending permission.
            break

        case .agentResponse(let text, let itemId):
            if pendingVoicePrompt?.session == sessionId { pendingVoicePrompt = nil }
            // `lastHeardAssistantMessageId` is the one mark of what was heard, by the engine's
            // item id: a reply the machine of the session voice follows takes (reads, queues or
            // holds) is marked there, so the auto-read on return does not read it as well.
            if ctrl.send(.agentResponseReceived(text: text)), let itemId,
               ctrl === activeController, !ctrl.context.isSuspended {
                appState?.updateSession(sessionId) { $0.lastHeardAssistantMessageId = itemId }
            }

        case .compactingStarted:
            ctrl.send(.agentCompactingStarted)

        case .compactingFinished:
            ctrl.send(.agentCompactingFinished)

        case .toolStarted(let tool):
            guard tool.agentId == nil else { return }
            ctrl.send(.toolStarted(tool: tool.name))

        case .toolFinished(let tool, _):
            guard tool.agentId == nil else { return }
            ctrl.send(.toolFinished(tool: tool.name, toolUseId: tool.toolUseId))

        case .userPromptSubmitted:
            ctrl.send(.userPromptSubmitted)

        case .userMessage(let text, _, _, _):
            ctrl.send(Self.voiceEvent(forUserMessage: text))

        case .peerMessage(let message):
            if let voiceEvent = Self.voiceEvent(forPeerMessage: message) { ctrl.send(voiceEvent) }

        case .agentSessionStarted:
            ctrl.send(.sessionReady)

        case .agentSessionEnded:
            ctrl.send(.sessionEnded)

        case .sessionClosed:
            removeController(for: sessionId)

        case .userCancelled:
            ctrl.send(.userCancelled)

        default:
            break
        }
    }

    /// Translates a voice AppAction into the FSM's event and sends it.
    public func processAppAction(_ action: AppAction) {
        guard let ctrl = activeController else { return }
        guard ctrl.isEnabled else { return }

        switch action {
        case .startVoiceMode:
            activateVoiceWithHandoff(ctrl)

        case .stopVoiceMode:
            // Waiting for the handoff: cancel it.
            if handoffTimeoutTask != nil {
                handoffTimeoutTask?.cancel()
                handoffTimeoutTask = nil
                return
            }
            ctrl.send(.userDeactivatedVoice)

        case .toggleVoiceMode:
            // Waiting for the handoff: toggling cancels it.
            if handoffTimeoutTask != nil {
                handoffTimeoutTask?.cancel()
                handoffTimeoutTask = nil
                return
            }
            if ctrl.state == .inactive {
                activateVoiceWithHandoff(ctrl)
            } else {
                // From .error it also turns voice off.
                ctrl.send(.userDeactivatedVoice)
            }

        case .toggleMicrophone:
            // The mute is global and lives in AppState. Update it before sending the event: the
            // transition table reads the new value.
            appState?.isMicMuted.toggle()
            syncInputMute()
            ctrl.toggleMute()
            voiceManager?.toggleMute()

        case .toggleSpeaker:
            let newSpeakerMuted = !(appState?.isSpeakerMuted ?? false)
            appState?.isSpeakerMuted = newSpeakerMuted
            ctrl.send(.userToggledSpeakerMute(muted: newSpeakerMuted))

        case .skipTTS:
            ctrl.send(.userSkippedTTS)

        default:
            break
        }
    }

    // MARK: - Processing Feedback Timer

    private func startProcessingFeedbackTimer() {
        stopProcessingFeedbackTimer()

        lastSoundTime = Date()

        // .common: in the default mode the timer freezes while a menu or a drag holds the run loop.
        let timer = Timer(timeInterval: 2.0, repeats: true) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.checkProcessingFeedback()
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        processingFeedbackTimer = timer
        Logger.voiceFSM.debug("Processing feedback timer started")
    }

    private func stopProcessingFeedbackTimer() {
        processingFeedbackTimer?.invalidate()
        processingFeedbackTimer = nil
        Logger.voiceFSM.debug("Processing feedback timer stopped")
    }

    /// Plays the processing tone if the silence has lasted long enough.
    private func checkProcessingFeedback() {
        guard processingFeedbackTimer != nil, activeController?.isEnabled == true else { return }

        guard !(appState?.isSpeakerMuted ?? false) else { return }

        guard !(ttsService?.isSpeaking ?? false) else {
            lastSoundTime = Date()  // The TTS counts as sound
            return
        }

        let silenceTime = Date().timeIntervalSince(lastSoundTime)
        if silenceTime >= FeedbackToneConfig.processingSilenceThreshold {
            let silenceSeconds = Int(silenceTime)
            Logger.voiceFSM.debug("Playing processing tone after \(silenceSeconds)s of silence")
            feedbackSounds?.playProcessingTone()
            lastSoundTime = Date()
        }
    }

    // MARK: - State Watchdog

    /// How long a state may last before the FSM counts as stuck. `initializing` is generous: the first
    /// time it may download models.
    private static let initializingTimeout: TimeInterval = 120
    private static let transcribingTimeout: TimeInterval = 20
    private static let speakingIdleTimeout: TimeInterval = 15
    private static let waitingForAgentIdleTimeout: TimeInterval = 20

    /// Starts the state watchdog. It always runs, and only acts on an enabled active controller in a
    /// watched state.
    private func startStateWatchdog() {
        stateWatchdogTimer?.invalidate()
        let timer = Timer(timeInterval: 5.0, repeats: true) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.checkStateWatchdog()
            }
        }
        // .common: the default mode stops during menus and drags, which would delay the rescue.
        RunLoop.main.add(timer, forMode: .common)
        stateWatchdogTimer = timer
    }

    /// Rescues the FSM from a state with no way out. The age counts from the last transition; a
    /// transition to the same state resets it too, so it only fires when nothing is happening.
    private func checkStateWatchdog() {
        guard let ctrl = activeController, ctrl.isEnabled else { return }

        let age = Date().timeIntervalSince(ctrl.context.lastTransitionTimestamp)

        switch ctrl.state {
        case .initializing where age > Self.initializingTimeout:
            Logger.voiceFSM.warning("State watchdog: stuck in initializing for \(Int(age))s, failing initialization")
            ctrl.send(.initializationFailed(error: L10n.voiceInitFailed))

        case .transcribing where age > Self.transcribingTimeout:
            Logger.voiceFSM.warning("State watchdog: stuck in transcribing for \(Int(age))s, failing transcription")
            ctrl.send(.transcriptionFailed(error: L10n.voiceTranscriptionTimeout))

        case .speaking where age > Self.speakingIdleTimeout:
            // Only stuck if nothing sounds: a long reply can take minutes. With no TTS for so long, a
            // ttsFinishedSpeaking or a readyToneCompleted was lost.
            let ttsActive = (ttsService?.isSpeaking ?? false) || (voiceManager?.audioCapture.isTTSPlaying ?? false)
            guard !ttsActive else { return }
            Logger.voiceFSM.warning("State watchdog: stuck in speaking for \(Int(age))s with no TTS active, forcing readyToneCompleted")
            ctrl.send(.readyToneCompleted)

        case .waitingForAgent where age > Self.waitingForAgentIdleTimeout:
            // Only stuck if the session is no longer working, when waiting is right and can last
            // minutes: the turn ended without a final reply (on a tool, without text). sessionResumed
            // recomputes the state from the session.
            guard let sessionId = appState?.activeSessionId,
                  appState?.sessions[sessionId]?.isProcessing != true else { return }
            Logger.voiceFSM.warning("State watchdog: stuck in waitingForAgent for \(Int(age))s with session idle, forcing sessionResumed re-sync")
            ctrl.send(.sessionResumed)

        default:
            break
        }
    }

    /// The user left the session `id` in the middle of a sentence. It goes there as their message unless a request waits
    /// in it: then a dictation is kept, and an answer half said is dropped.
    func leave(_ text: String, saidIn id: UUID, to context: VoiceContext) {
        if context.isAnsweringPrompt { return }
        if context.mutedDuringTranscription || context.isWaitingPermission || appState?.sessions[id]?.isWaitingPermission == true {
            onKeepDictation?(id, text)
        } else {
            onSpeechInterruptedBySessionSwitch?(id, text)
        }
    }

    private func stopSpeaking() {
        waitingForAudio = []
        if let speechOverride { speechOverride.stop() } else { ttsService?.stop() }
    }
}

// MARK: - Session Helpers

extension VoiceServicesAdapter {
    /// Everything voice says goes through here: nothing sounds with the speaker muted, and while another app has the
    /// audio it waits.
    private func speak(_ text: String, for sessionId: UUID?) {
        if activeController?.context.isAudioInterrupted == true {
            waitingForAudio.append((text, sessionId))
        } else {
            say(text, for: sessionId)
        }
    }

    /// Koe, the orchestrator, speaks with its own voice when the user chose one.
    private func say(_ text: String, for sessionId: UUID?) {
        if appState?.isSpeakerMuted == true {
            // Not at once: the FSM may be running its effects and must not be re-entered.
            Task { [weak self] in self?.speechSkipped() }
            return
        }
        if let speechOverride {
            speechOverride.speak(text)
            return
        }
        ttsService?.speak(text, asKoe: Self.speaksAsKoe(sessionId, in: appState))
    }

    /// A text was dropped without any audio (the speaker is muted, or nothing was left of it once sanitized): no
    /// ttsStarted or ttsFinished will come, and the FSM would wait forever.
    private func speechSkipped() {
        // If something else is being read, its own events guide the FSM.
        let ttsActive = (ttsService?.isSpeaking ?? false) || (voiceManager?.audioCapture.isTTSPlaying ?? false)
        guard !ttsActive else { return }
        activeController?.send(.ttsFailed(error: "speak skipped (muted or empty text)"))
    }

    /// The agent's words, read without their markdown; the app's own phrases go through `speak` as written.
    private func speakReply(_ text: String, for sessionId: UUID?) {
        speak(MarkdownSanitizer.plainText(text), for: sessionId)
    }

    /// A question of the agent as read aloud: its text and its options' labels without
    /// their markdown, and the option numbers, which are the app's, kept.
    static func questionPrompt(_ question: AskUserQuestionItem) -> String {
        let numberedOptions = question.options.enumerated()
            .map { "\($0.offset + 1). \(MarkdownSanitizer.plainText($0.element.label))" }
            .joined(separator: ".\n\n")
        return "\(MarkdownSanitizer.plainText(question.question))\n\n\(numberedOptions)."
    }

    /// The VAD's effects (`startVAD`, `pauseVAD`, `resumeVAD`).
    enum VADEffect: Equatable {
        case start
        case pause
        case resume
    }

    /// What a VAD effect does to the capture (`VoiceServicesContainer`).
    enum CaptureStep: Equatable {
        /// Start the capture with its VAD paused; nothing when it already runs.
        case startPaused
        case pause
        case resume
        /// Nothing: the VAD stays paused.
        case keepPaused
    }

    /// The capture runs whenever voice is on, muted or not; the mute keeps its VAD paused and,
    /// on the iPhone, its input muted, so nothing is recorded and the orange dot goes off
    /// (`syncInputMute`). Turning voice on starts it in `initializeIfNeeded` when the models load; when
    /// they are already loaded (voice turned on again from the error a terminal audio failure
    /// leaves, whose `pauseAllServices` stops the capture and keeps them), `startVAD` is what
    /// starts it, muted or not. With the capture running, iOS keeps the app alive in the
    /// background, and with it the engine's connection and the Live Activity's buttons; unmuting
    /// only resumes the VAD, never starts recording in the background.
    nonisolated static func captureStep(for effect: VADEffect, micMuted: Bool) -> CaptureStep {
        switch effect {
        case .start: return .startPaused
        case .pause: return .pause
        case .resume: return micMuted ? .keepPaused : .resume
        }
    }

    /// The capture's input follows the mic's mute in every state of the voice, not only where the FSM pauses or
    /// resumes the VAD: muted, the app keeps its capture running but records nothing
    /// (`SharedAudioCapture.inputMuted`).
    private func syncInputMute() {
        voiceManager?.audioCapture.inputMuted = appState?.isMicMuted ?? false
    }

    private func runCaptureStep(for effect: VADEffect) {
        if effect == .start { syncInputMute() }
        switch Self.captureStep(for: effect, micMuted: appState?.isMicMuted ?? false) {
        case .startPaused: voiceManager?.startListening()
        case .pause: voiceManager?.pauseListening()
        case .resume: voiceManager?.resumeListening()
        case .keepPaused: Logger.voiceFSM.debug("resumeVAD leaves the VAD paused (mic muted)")
        }
    }

    static func speaksAsKoe(_ sessionId: UUID?, in appState: AppState?) -> Bool {
        sessionId.flatMap { appState?.sessions[$0]?.isOrchestrator } ?? false
    }

    private func sessionId(for controller: VoiceConversationController) -> UUID? {
        controller.sessionId
    }

    /// Matches transcribed text against AskUserQuestion option labels (as read aloud,
    /// without their markdown) or numbers.
    /// Returns the index of the best matching option, or nil if no match.
    static func matchOptionLabel(_ text: String, options: [AskUserQuestionOption]) -> Int? {
        // Strip punctuation AND whitespace - ASR often adds ".", ",", "?" to transcriptions
        let normalized = text.lowercased().trimmingCharacters(in: .whitespacesAndNewlines.union(.punctuationCharacters))
        guard !normalized.isEmpty else { return nil }

        // Try matching a spoken number (e.g., "1", "one", "uno", "2", "two", "dos", etc.)
        // First try the full text, then try each word individually
        // (ASR may produce "el uno", "number one", "digo 2", etc.)
        if let numberIndex = parseSpokenNumber(normalized), numberIndex >= 1, numberIndex <= options.count {
            return numberIndex - 1 // Convert 1-based to 0-based
        }
        for word in normalized.split(separator: " ") {
            let cleanWord = word.trimmingCharacters(in: .punctuationCharacters)
            guard !cleanWord.isEmpty else { continue }
            if let numberIndex = parseSpokenNumber(cleanWord), numberIndex >= 1, numberIndex <= options.count {
                return numberIndex - 1
            }
        }

        // Try label match: exact, contained in text, or text contained in label
        for (index, option) in options.enumerated() {
            let label = MarkdownSanitizer.plainText(option.label).lowercased().trimmingCharacters(in: .punctuationCharacters)
            if normalized == label || normalized.contains(label) || label.contains(normalized) {
                return index
            }
        }
        return nil
    }

    /// Parses a spoken number (digit or word) into an integer. The words of the numbers 1 to 5 of every
    /// language of the voice are the table's (`SpokenTable.numbers`, from the catalog's area `spoken`).
    private static func parseSpokenNumber(_ text: String) -> Int? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)

        // Try parsing as digit
        if let num = Int(trimmed) { return num }

        return SpokenTable.shared.numbers[trimmed]
    }

    /// The part the voice of `controller` asks of its pending question; nil when what is pending is no question.
    private func askedPart(_ controller: VoiceConversationController) -> (index: Int, question: AskUserQuestionItem)? {
        let index = controller.context.pendingQuestionPart
        guard let questions = controller.activeSession?.pendingAskUserQuestion?.questions,
              questions.indices.contains(index) else { return nil }
        return (index, questions[index])
    }
}

// MARK: - Feature Flag Extension

extension VoiceServicesAdapter {
    public func setEnabled(_ enabled: Bool) {
        isEnabledFlag = enabled
        activeController?.isEnabled = enabled
        let enabledStr = enabled ? "enabled" : "disabled"
        Logger.voiceFSM.info("FSM \(enabledStr, privacy: .public)")
    }

    public var isEnabled: Bool {
        isEnabledFlag
    }
}

// MARK: - Audio Latency Helper

extension VoiceServicesAdapter {
    /// Output latency of the system, in seconds.
    nonisolated static func getOutputLatency() -> TimeInterval {
        #if os(iOS)
        return AVAudioSession.sharedInstance().outputLatency
        #else
        var deviceID = AudioObjectID(kAudioObjectSystemObject)
        var propertySize = UInt32(MemoryLayout<AudioObjectID>.size)

        var address = AudioObjectPropertyAddress(
            mSelector: kAudioHardwarePropertyDefaultOutputDevice,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain
        )

        let status = AudioObjectGetPropertyData(
            AudioObjectID(kAudioObjectSystemObject),
            &address,
            0,
            nil,
            &propertySize,
            &deviceID
        )

        guard status == noErr else {
            Logger.voiceFSM.error("Error getting default output device: \(status, privacy: .public)")
            return 0.1 // 100 ms by default
        }

        // In frames
        var latencyFrames: UInt32 = 0
        propertySize = UInt32(MemoryLayout<UInt32>.size)
        address.mSelector = kAudioDevicePropertyLatency
        address.mScope = kAudioDevicePropertyScopeOutput

        let latencyStatus = AudioObjectGetPropertyData(
            deviceID,
            &address,
            0,
            nil,
            &propertySize,
            &latencyFrames
        )

        guard latencyStatus == noErr else {
            Logger.voiceFSM.error("Error getting device latency: \(latencyStatus, privacy: .public)")
            return 0.1 // 100 ms by default
        }

        var sampleRate: Float64 = 44100.0
        propertySize = UInt32(MemoryLayout<Float64>.size)
        address.mSelector = kAudioDevicePropertyNominalSampleRate
        address.mScope = kAudioObjectPropertyScopeGlobal

        AudioObjectGetPropertyData(
            deviceID,
            &address,
            0,
            nil,
            &propertySize,
            &sampleRate
        )

        let latencySeconds = Double(latencyFrames) / sampleRate
        return latencySeconds
        #endif
    }
}

extension VoiceServicesAdapter {
    /// What a prompt shown in the chat is for the voice machine. One the user did not write (a
    /// [KoeCode] notice the engine typed into Koe, a cross-session message, a task notification)
    /// opens a background turn: taken as the user's prompt it would stop the reading in progress, and
    /// its answer must wait in the queue instead.
    nonisolated static func voiceEvent(forUserMessage text: String) -> VoiceConversationEvent {
        if CrossSessionMessage.isChannelText(text) || CrossSessionMessage.injectedPrompt(text) != nil {
            return .backgroundTurnStarted
        }
        return .userPromptSubmitted
    }

    /// What a message from someone else (KoeCode, another session, Koe, a background task) is
    /// for the voice machine: never the user's prompt. One that comes in opens a background
    /// turn, so a reading in progress goes on and its answer waits in the queue; one this session
    /// sends is part of its own turn.
    nonisolated static func voiceEvent(forPeerMessage message: PeerMessageInfo) -> VoiceConversationEvent? {
        message.isOutgoing ? nil : .backgroundTurnStarted
    }
}
