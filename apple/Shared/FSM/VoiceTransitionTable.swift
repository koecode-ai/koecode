// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Transition table for the voice FSM.
// Defines which state results from each (state, event) combination
// and which side effects must run.
//
// DESIGN:
// =======
// - Deterministic transitions: each (state, event) produces exactly one result
// - Context can influence the transition (guards)
// - Side effects are ordered lists of actions to run

import Foundation

/// Result of an FSM transition.
public struct TransitionResult: Equatable, Sendable {
    public let newState: VoiceConversationState

    /// Run in order.
    public let sideEffects: [VoiceSideEffect]

    public let contextUpdate: (@Sendable (VoiceContext) -> VoiceContext)?

    public init(
        _ newState: VoiceConversationState,
        effects: [VoiceSideEffect] = [],
        contextUpdate: (@Sendable (VoiceContext) -> VoiceContext)? = nil
    ) {
        self.newState = newState
        self.sideEffects = effects
        self.contextUpdate = contextUpdate
    }

    /// A transition that keeps the current state.
    public static func stay(effects: [VoiceSideEffect] = []) -> TransitionResult {
        TransitionResult(.inactive, effects: effects) // The controller reads .inactive as "keep the current state"
    }

    public static func == (lhs: TransitionResult, rhs: TransitionResult) -> Bool {
        lhs.newState == rhs.newState && lhs.sideEffects == rhs.sideEffects
    }
}

/// Transition table of the voice FSM.
public struct VoiceTransitionTable {

    // MARK: - Main Transition Function

    /// The transition for an event in a state.
    /// - Parameters:
    ///   - session: The session the FSM belongs to, for its flags (processing, permission…).
    ///   - isMicMuted: The global mute of the microphone (AppState). For `.userToggledMute` it is
    ///     already the new value: the caller updates AppState before sending the event.
    ///   - isSpeakerMuted: The global mute of the speaker (AppState).
    /// - Returns: The new state and its side effects, or nil if the state ignores the event.
    public static func transition(
        from state: VoiceConversationState,
        on event: VoiceConversationEvent,
        context: VoiceContext,
        session: SessionSnapshot?,
        isMicMuted: Bool,
        isSpeakerMuted: Bool
    ) -> TransitionResult? {
        let base = baseTransition(
            from: state, on: event, context: context, session: session,
            isMicMuted: isMicMuted, isSpeakerMuted: isSpeakerMuted
        )
        // Only a refusal or an abandoned outbox entry reaches this event. Keep one
        // notice through dictation or playback until the held replies can sound.
        if case .promptNotSent = event, state != .inactive, !context.isSuspended,
           !isSpeakerMuted, !context.isAudioInterrupted {
            return chaining(base ?? TransitionResult(state)) { $0.withUnsentNotice(true) }
        }
        guard var result = base else { return nil }
        if context.hasUnsentNotice && (event == .audioInterrupted || isSpeakerMuted) {
            result = chaining(result) { $0.withUnsentNotice(false) }
        }

        // Whatever takes voice out of a prompt before its end leaves it unheard.
        if context.permissionPrompt == .reading, result.newState != .speaking {
            result = chaining(result) { $0.permissionPrompt == .reading ? $0.withPermissionPrompt(.unheard) : $0 }
        }

        // Held replies belong to the session and the voice run they were held
        // in: leaving either drops them (the chat keeps them).
        switch event {
        case .sessionEnded, .sessionSuspended, .userDeactivatedVoice:
            return chaining(result) { $0.withHeldStateReset().withUnsentNotice(false) }
        case .agentRequestedPermission:
            // The user has to answer it, so the turn is no longer in the
            // background; its reply so far is superseded by the prompt.
            return chaining(result) { $0.withBackgroundTurnDropped() }
        default:
            // A background turn only lives while the user keeps the floor or hears held replies.
            // Carried into a wait, its stale reply would be queued later and the next user turn
            // taken for a background one.
            guard result.newState == .waitingForAgent || result.newState == .awaitingPermission else {
                return result
            }
            return chaining(result) { $0.withBackgroundTurnDropped() }
        }
    }

    private static func chaining(
        _ result: TransitionResult,
        _ extra: @escaping @Sendable (VoiceContext) -> VoiceContext
    ) -> TransitionResult {
        let update = result.contextUpdate
        return TransitionResult(
            result.newState,
            effects: result.sideEffects,
            contextUpdate: { extra(update?($0) ?? $0) }
        )
    }

    /// States where the user has the floor: replies are held, not spoken,
    /// and background turns leave the mic alone.
    private static func userHasFloor(_ state: VoiceConversationState) -> Bool {
        state == .listeningReady || state == .capturing || state == .transcribing
    }

    /// The permission pending is asked, once the user is not talking: its prompt is read or, with the speaker muted or
    /// the session suspended, its answer is listened for. While another app has the audio it waits, unheard, until
    /// `audioRecovered`. `first` goes before; the pause drops what is left of the utterance when the user
    /// `isTalking`. Nil with no permission pending.
    private static func askPermission(context: VoiceContext, session: SessionSnapshot?, isSpeakerMuted: Bool,
                                      allowAlways: Bool? = nil, isTalking: Bool = true,
                                      first: [VoiceSideEffect] = []) -> TransitionResult? {
        guard context.isWaitingPermission, let tool = context.pendingPermissionTool else { return nil }
        if context.isAudioInterrupted {
            return TransitionResult(.listeningReady, effects: first + [.pauseVAD],
                                    contextUpdate: { $0.withPermission(of: context, prompt: .unheard) })
        }
        if isSpeakerMuted || context.isSuspended {
            return TransitionResult(.awaitingPermission,
                                    effects: first + (isTalking ? [.pauseVAD] : []) + [.configureVADForPermission, .resumeVAD],
                                    contextUpdate: { $0.withPermission(of: context, prompt: context.isSuspended ? .unheard : .heard) })
        }
        let allowAlways = allowAlways ?? session?.pendingPermissionAllowAlways ?? true
        return TransitionResult(.speaking,
                                effects: first + [.pauseVAD, .configureVADForPermission,
                                                  .speakPermissionPrompt(tool: tool, allowAlways: allowAlways)],
                                contextUpdate: { $0.withPermission(of: context, prompt: .reading) })
    }

    /// `askPermission` for the session's one, for `tool`, which voice did not have yet.
    private static func askNewPermission(tool: String, allowAlways: Bool? = nil, context: VoiceContext,
                                         session: SessionSnapshot?, isSpeakerMuted: Bool,
                                         first: [VoiceSideEffect] = []) -> TransitionResult? {
        let pending = context.withPermission(isWaiting: true, tool: tool, requestId: session?.pendingPermissionRequestId,
                                             toolUseId: session?.pendingPermissionToolUseId)
        return askPermission(context: pending, session: session, isSpeakerMuted: isSpeakerMuted, allowAlways: allowAlways,
                             isTalking: false, first: first)
    }

    /// `askPermission` for one the user has not heard, held while they talked. Nil when none is.
    private static func heldPermission(context: VoiceContext, session: SessionSnapshot?, isSpeakerMuted: Bool,
                                       first: [VoiceSideEffect] = []) -> TransitionResult? {
        guard context.permissionPrompt == .unheard else { return nil }
        return askPermission(context: context, session: session, isSpeakerMuted: isSpeakerMuted, first: first)
    }

    /// What the user was saying is lost: a permission held meanwhile is asked, and one they had heard still waits for
    /// its answer.
    private static func utteranceLost(context: VoiceContext, session: SessionSnapshot?, isSpeakerMuted: Bool,
                                      effects: [VoiceSideEffect] = []) -> TransitionResult {
        heldPermission(context: context, session: session, isSpeakerMuted: isSpeakerMuted)
            ?? TransitionResult(context.isWaitingPermission ? .awaitingPermission : .listeningReady, effects: effects)
    }

    /// The pending question asks its part `part`, not heard yet. What the user is saying began for another part, so it
    /// answers nothing: this one is read once they finish.
    private static func questionMoved(to part: Int, state: VoiceConversationState, context: VoiceContext,
                                      session: SessionSnapshot?, isSpeakerMuted: Bool) -> TransitionResult? {
        guard context.isWaitingPermission else { return nil }
        let moved = context.withQuestionPart(part)
        if state == .awaitingPermission,
           // The stop drops the part before, which may wait to be repeated.
           let asked = askPermission(context: moved, session: session, isSpeakerMuted: isSpeakerMuted, first: [.stopTTS]) {
            return TransitionResult(asked.newState, effects: asked.sideEffects, contextUpdate: { context in
                let next = context.withQuestionPart(part)
                return asked.contextUpdate?(next) ?? next
            })
        }
        // The end of what is being read, cut when it is the part before, reads this one.
        return TransitionResult(state, effects: state == .speaking && context.permissionPrompt != .unheard ? [.stopTTS] : [],
                                contextUpdate: { $0.withQuestionPart(part) })
    }

    /// Cancelling drops what the user was saying, and denies the permission they were answering. One they have not heard
    /// is no part of what they cancel: it is asked then. The pause drops the utterance: without it the capture stays
    /// inside the phrase and never tells the start of the next one. The VAD resumes when the tone ends.
    private static func cancelledWhileTalking(context: VoiceContext, session: SessionSnapshot?,
                                              isSpeakerMuted: Bool) -> TransitionResult {
        if let asked = heldPermission(context: context, session: session, isSpeakerMuted: isSpeakerMuted) { return asked }
        guard context.isWaitingPermission else {
            return TransitionResult(.listeningReady, effects: [.pauseVAD, .playReadyTone])
        }
        return TransitionResult(
            .listeningReady,
            effects: [.pauseVAD, .playReadyTone, .configureVADNormal,
                      .sendPermissionResponse(granted: false, always: false, requestId: context.pendingPermissionRequestId)],
            contextUpdate: { $0.withPermission(isWaiting: false, tool: nil) }
        )
    }

    /// The permission `requestId` got its answer, which `sending` sends when it did not go yet. Ignored when it is
    /// not the one pending: another may have taken its place since the user heard it.
    private static func permissionAnswered(granted: Bool, requestId: String?, context: VoiceContext,
                                           sending answer: VoiceSideEffect? = nil) -> TransitionResult? {
        guard context.isWaitingPermission, context.pendingPermissionRequestId == requestId else { return nil }
        let effects: [VoiceSideEffect?] = [.stopTTS, .playSentTone, .configureVADNormal, granted ? .pauseVAD : nil, answer,
                                           granted ? .startProcessingFeedback : .playReadyTone]
        // Denied, not to waitingForAgent: its userCancelled would send a second cancel to the agent.
        return TransitionResult(granted ? .waitingForAgent : .listeningReady, effects: effects.compactMap { $0 }, contextUpdate: {
            let answered = $0.withPermission(isWaiting: false, tool: nil)
            return granted ? answered.withProcessing(true) : answered
        })
    }

    private static func baseTransition(
        from state: VoiceConversationState,
        on event: VoiceConversationEvent,
        context: VoiceContext,
        session: SessionSnapshot?,
        isMicMuted: Bool,
        isSpeakerMuted: Bool
    ) -> TransitionResult? {

        switch (state, event) {
        case (_, .permissionCleared):
            // An external resolution never sends an answer. A dictation in flight goes on; the answer being said has
            // nothing left to answer, and the pause drops it.
            let processing = session?.isProcessing == true
            let answering = (state == .capturing || state == .transcribing) && context.isAnsweringPrompt
            let prompting = answering || state == .awaitingPermission || state == .speaking
            let next: VoiceConversationState = processing ? .waitingForAgent : .listeningReady
            let effects: [VoiceSideEffect] = processing
                ? [.stopTTS, .configureVADNormal, .pauseVAD, .startProcessingFeedback]
                : [.stopTTS, .configureVADNormal, .pauseVAD, .playReadyTone]
            return TransitionResult(
                prompting ? next : state, effects: prompting ? effects : [.configureVADNormal],
                contextUpdate: { $0.withPermission(isWaiting: false, tool: nil).withProcessing(processing) }
            )

        case (.speaking, .userRespondedPermission(let granted, let always, let requestId)),
             (.awaitingPermission, .userRespondedPermission(let granted, let always, let requestId)):
            return permissionAnswered(granted: granted, requestId: requestId, context: context, sending:
                .sendPermissionResponse(granted: granted, always: granted && always, requestId: requestId))

        case (.speaking, .permissionAnswerSent(let granted, let requestId)),
             (.awaitingPermission, .permissionAnswerSent(let granted, let requestId)):
            return permissionAnswered(granted: granted, requestId: requestId, context: context)

        case (_, .questionPartChanged(let part)):
            return questionMoved(to: part, state: state, context: context, session: session, isSpeakerMuted: isSpeakerMuted)

        case (.capturing, .permissionAnswerSent(let granted, let requestId)) where context.isAnsweringPrompt,
             (.transcribing, .permissionAnswerSent(let granted, let requestId)) where context.isAnsweringPrompt:
            // What the user was saying was their answer, given now by other means: the pause drops it.
            guard let answered = permissionAnswered(granted: granted, requestId: requestId, context: context) else { return nil }
            return TransitionResult(answered.newState, effects: [.pauseVAD] + answered.sideEffects,
                                    contextUpdate: answered.contextUpdate)

        case (_, .permissionAnswerSent(_, let requestId)):
            // Not heard yet: the user is dictating, and goes on.
            guard context.isWaitingPermission, context.pendingPermissionRequestId == requestId else { return nil }
            return TransitionResult(state, effects: [.configureVADNormal],
                                    contextUpdate: { $0.withPermission(isWaiting: false, tool: nil) })

        // ============================================================
        // MARK: - HELD REPLIES (the user has the floor)
        // ============================================================

        case (_, .backgroundTurnStarted) where userHasFloor(state) && !context.isSuspended:
            // A suspended controller holds nothing: its user is in another session, and on return the
            // adapter's auto-read reads the last unheard reply. Holding it too would read it twice.
            return TransitionResult(state, contextUpdate: { $0.withBackgroundTurnStarted() })

        case (.listeningReady, .agentProcessingStarted) where context.isBackgroundTurn,
             (.transcribing, .agentProcessingStarted):
            // A background turn never takes the mic; while transcribing, the
            // user's own message is about to go out.
            return TransitionResult(state, contextUpdate: { $0.withProcessing(true) })

        case (_, .agentResponseReceived(let text)) where userHasFloor(state):
            if context.isSuspended {
                return TransitionResult(state, contextUpdate: { $0.withAgentResponse(text) })
            }
            // Only the final reply of a background turn is read; any other
            // reply waits until the user is quiet.
            if context.isBackgroundTurn {
                return TransitionResult(state, contextUpdate: { $0.withBackgroundTurnResponse(text) })
            }
            return TransitionResult(state, contextUpdate: { $0.withAgentResponse(text).withHeldResponse(text) })

        case (_, .agentProcessingFinished) where userHasFloor(state):
            return TransitionResult(state, contextUpdate: {
                let finished = $0.withProcessing(false)
                return finished.isBackgroundTurn ? finished.withBackgroundTurnEnded() : finished
            })

        case (.listeningReady, .heldResponsesFlushDue):
            guard context.hasUnsentNotice || !context.heldResponses.isEmpty else { return nil }
            if isSpeakerMuted {
                return TransitionResult(.listeningReady, contextUpdate: { $0.withoutHeldResponses() })
            }
            // ttsStartedSpeaking takes the FSM to speaking; the TTS queues
            // the replies and reads them in order.
            return TransitionResult(
                .listeningReady,
                effects: [.pauseVAD] + (context.hasUnsentNotice ? [.speakUnsentNotice] : [])
                    + context.heldResponses.map { .speakResponse(text: $0) },
                contextUpdate: { $0.withoutHeldResponses() }
            )

        case (.listeningReady, .ttsFailed):
            // The held replies' speak failed before sounding: give the mic back.
            return TransitionResult(.listeningReady, effects: [.resumeVAD])

        case (.capturing, .userPromptSubmitted), (.transcribing, .userPromptSubmitted):
            // A prompt that is not this dictation (one typed on the Mac, or
            // the ack of an earlier voice message the CLI took from its
            // queue): the capture goes on.
            return TransitionResult(state, contextUpdate: { $0.withProcessing(true) })

        case (.capturing, .toolStarted), (.transcribing, .toolStarted):
            return nil

        case (.listeningReady, .toolStarted) where context.isBackgroundTurn:
            return nil

        case (.listeningReady, .agentCompactingStarted) where context.isBackgroundTurn:
            return TransitionResult(.listeningReady, contextUpdate: { $0.withCompacting(true) })

        case (.listeningReady, .agentCompactingFinished) where context.isBackgroundTurn:
            return TransitionResult(.listeningReady, contextUpdate: { $0.withCompacting(false) })

        case (.speaking, .agentResponseReceived(let text)) where context.isBackgroundTurn:
            // Reading held replies while another background turn runs.
            return TransitionResult(.speaking, contextUpdate: { $0.withBackgroundTurnResponse(text) })

        case (.speaking, .agentProcessingFinished) where context.isBackgroundTurn:
            return TransitionResult(.speaking, contextUpdate: { $0.withProcessing(false).withBackgroundTurnEnded() })

        // ============================================================
        // MARK: - INACTIVE
        // ============================================================

        case (.inactive, .userActivatedVoice):
            // A suspension during the initialization leaves inactive with isSuspended set, and voice may have been
            // turned off with the audio interrupted.
            return TransitionResult(
                .initializing,
                effects: [.initializeServices],
                contextUpdate: { $0.withSuspended(false).withAudioInterrupted(false) }
            )

        case (.inactive, .sessionReady):
            return TransitionResult(
                .inactive,
                effects: []
            )

        case (.inactive, .userToggledMute),
             (.inactive, .userToggledSpeakerMute):
            return nil

        // ============================================================
        // MARK: - INITIALIZING
        // ============================================================

        case (.initializing, .servicesReady):
            // Stay in initializing while the tone plays; the VAD starts at readyToneCompleted.
            return TransitionResult(
                .initializing,
                effects: [.playReadyTone]
            )

        case (.initializing, .readyToneCompleted):
            // Catch up with the session's current state.
            if session?.hasVoicePermission == true, let tool = session?.pendingPermissionTool {
                return askNewPermission(tool: tool, context: context, session: session, isSpeakerMuted: isSpeakerMuted,
                                        first: [.startVAD])
            } else if session?.isProcessing ?? false {
                // The agent is working: the user does not get the floor.
                return TransitionResult(
                    .waitingForAgent,
                    effects: [.startVAD, .pauseVAD, .startProcessingFeedback],
                    contextUpdate: { $0.withProcessing(true) }
                )
            }
            return TransitionResult(
                .listeningReady,
                effects: [.startVAD, .resumeVAD]
            )

        case (.initializing, .initializationFailed(let error)):
            return TransitionResult(
                .error,
                effects: [.showError(message: error)],
                contextUpdate: { $0.withError(error) }
            )

        case (.initializing, .userDeactivatedVoice):
            return TransitionResult(
                .inactive,
                effects: [.stopAllServices]
            )

        case (.initializing, .userToggledMute):
            // The VAD is not active yet, so there is nothing to pause or resume.
            return TransitionResult(.initializing, effects: [])

        case (.initializing, .sessionSuspended):
            // Go to inactive so that the ready tone, which ends later, does not move the state.
            // handleSessionChanged reads whether voice was on before suspending, so voice still moves
            // to the other session.
            return TransitionResult(
                .inactive,
                effects: [],
                contextUpdate: { $0.withSuspended(true) }
            )

        case (.initializing, .sessionResumed):
            return TransitionResult(
                .initializing,
                effects: [],
                contextUpdate: { $0.withSuspended(false) }
            )

        // ============================================================
        // MARK: - LISTENING READY
        // ============================================================

        case (.listeningReady, .readyToneCompleted):
            // For the paths that reach listeningReady with the tone still to play.
            return TransitionResult(
                .listeningReady,
                effects: [.startVAD, .resumeVAD]
            )

        case (.listeningReady, .speechStarted):
            return TransitionResult(.capturing, contextUpdate: { $0.withUtterance(isAnswer: false) })

        case (.listeningReady, .userToggledMute):
            if isMicMuted {
                return TransitionResult(.listeningReady, effects: [.pauseVAD])
            } else {
                // The capture already runs unless it stopped on an audio failure; startVAD does nothing
                // when it runs.
                return TransitionResult(.listeningReady, effects: [.startVAD, .resumeVAD])
            }

        case (.listeningReady, .userDeactivatedVoice):
            return TransitionResult(
                .inactive,
                effects: [.stopAllServices]
            )

        case (.listeningReady, .agentProcessingStarted):
            return TransitionResult(
                .waitingForAgent,
                effects: [.pauseVAD, .markProcessingStarted, .startProcessingFeedback],
                contextUpdate: { $0.withNewTurn() }
            )

        case (.listeningReady, .ttsStartedSpeaking):
            // The TTS started without going through waitingForAgent (the auto-read on returning to a
            // session with an unheard message). The mic must close, or it would capture the reading.
            return TransitionResult(
                .speaking,
                effects: [.pauseVAD]
            )

        case (.capturing, .ttsStartedSpeaking):
            // A TTS started outside the FSM while the user speaks (e.g. the
            // auto-read timer firing just as the user starts). The user has
            // the floor: silence the TTS and keep the capture; the text stays
            // in the chat. Letting it play would also feed it to the VAD.
            return TransitionResult(
                .capturing,
                effects: [.stopTTS]
            )

        case (.listeningReady, .agentRequestedPermission(let tool, _, let allowAlways)):
            // Another permission is pending: ActionDispatcher queues the new one.
            if context.isWaitingPermission {
                return TransitionResult(.listeningReady, effects: [])
            }
            return askNewPermission(tool: tool, allowAlways: allowAlways, context: context, session: session,
                                    isSpeakerMuted: isSpeakerMuted)

        case (.listeningReady, .agentCompactingStarted):
            return TransitionResult(
                .waitingForAgent,
                effects: [
                    .pauseVAD,
                    isSpeakerMuted ? nil : .speakCompactingMessage
                ].compactMap { $0 },
                contextUpdate: { $0.withCompacting(true) }
            )

        case (.listeningReady, .sessionEnded):
            // Keep voice on: a new session may start at once (`/clear`).
            return TransitionResult(
                .listeningReady,
                effects: [],
                contextUpdate: { $0.withProcessing(false).withAgentResponse(nil) }
            )

        case (.listeningReady, .sessionSuspended):
            return TransitionResult(
                .listeningReady,
                effects: [.pauseVAD],
                contextUpdate: { $0.withSuspended(true) }
            )

        case (.listeningReady, .sessionResumed):
            // Catch up with the session's state.
            if session?.hasVoicePermission == true, let tool = session?.pendingPermissionTool {
                return askNewPermission(tool: tool, context: context.withSuspended(false), session: session,
                                        isSpeakerMuted: isSpeakerMuted).map { asked in chaining(asked) { $0.withSuspended(false) } }
            } else if session?.isProcessing ?? false {
                return TransitionResult(
                    .waitingForAgent,
                    effects: [.pauseVAD, .startProcessingFeedback],
                    contextUpdate: { $0.withSuspended(false).withProcessing(true) }
                )
            }
            return TransitionResult(
                .listeningReady,
                effects: [.playReadyTone, .resumeVAD],
                contextUpdate: { $0.withSuspended(false) }
            )

        // ============================================================
        // MARK: - CAPTURING
        // ============================================================

        case (.capturing, .speechEnded(let audioSamples)):
            return TransitionResult(
                .transcribing,
                effects: [.pauseVAD, .transcribeAudio(samples: audioSamples)]
            )

        case (.capturing, .speechDiscarded):
            // Listen again, silently, with the VAD still open: for the answer when its prompt was read.
            return utteranceLost(context: context, session: session, isSpeakerMuted: isSpeakerMuted)

        case (.transcribing, .userToggledMute):
            // The VAD is already paused. Unmuting cannot authorize sending this utterance.
            return TransitionResult(.transcribing, contextUpdate: { $0.withMutedTranscription() })

        case (.capturing, .userToggledMute):
            return utteranceLost(context: context, session: session, isSpeakerMuted: isSpeakerMuted, effects: [.pauseVAD])

        case (.capturing, .userDeactivatedVoice):
            return TransitionResult(
                .inactive,
                effects: [.stopAllServices]
            )

        case (.capturing, .userCancelled), (.transcribing, .userCancelled):
            return cancelledWhileTalking(context: context, session: session, isSpeakerMuted: isSpeakerMuted)

        case (.capturing, .agentRequestedPermission(let tool, _, _)):
            // Keep the permission in the context without cutting the capture: its prompt is read when the
            // utterance ends. What the user was saying is no answer to something they had not heard, and stays in
            // the text field.
            if context.isWaitingPermission {
                return TransitionResult(.capturing, effects: [])
            }
            let capturingPermToolUseId = session?.pendingPermissionToolUseId
            let capturingPermRequestId = session?.pendingPermissionRequestId
            return TransitionResult(
                .capturing,
                effects: [],
                contextUpdate: { $0.withPermission(isWaiting: true, tool: tool, requestId: capturingPermRequestId, toolUseId: capturingPermToolUseId) }
            )

        case (.capturing, .sessionSuspended):
            // Pausing the VAD loses the utterance, so there is nothing left to capture.
            return TransitionResult(
                .listeningReady,
                effects: [.pauseVAD],
                contextUpdate: { $0.withSuspended(true) }
            )

        case (.capturing, .sessionEnded):
            // `/clear` in the middle of a dictation: the agent's session ends and another starts. Drop
            // the utterance, or its transcription would land in the new one.
            return TransitionResult(
                .listeningReady,
                effects: [.pauseVAD]
            )

        case (.capturing, .agentProcessingStarted):
            // The agent started on a prompt typed in the terminal while the user dictates. The capture
            // goes on: the CLI queues the prompt that comes out of it.
            return TransitionResult(
                .capturing,
                effects: [],
                contextUpdate: { $0.withProcessing(true) }
            )

        // ============================================================
        // MARK: - TRANSCRIBING
        // ============================================================

        case (.transcribing, .agentRequestedPermission(let tool, _, _)):
            // Keep the permission in the context without interrupting: its prompt is read when the
            // transcription ends, as while capturing.
            if context.isWaitingPermission {
                return TransitionResult(.transcribing, effects: [])
            }
            let transcribingPermToolUseId = session?.pendingPermissionToolUseId
            let transcribingPermRequestId = session?.pendingPermissionRequestId
            return TransitionResult(
                .transcribing,
                effects: [],
                contextUpdate: { $0.withPermission(isWaiting: true, tool: tool, requestId: transcribingPermRequestId, toolUseId: transcribingPermToolUseId) }
            )

        case (.transcribing, .transcriptionCompleted) where context.mutedDuringTranscription && context.isAnsweringPrompt,
             (.transcribing, .transcriptionFailed) where context.mutedDuringTranscription && context.isAnsweringPrompt:
            return utteranceLost(context: context, session: session, isSpeakerMuted: isSpeakerMuted,
                                 effects: isMicMuted ? [] : [.resumeVAD])

        case (.transcribing, .transcriptionCompleted(let text)):
            // Said before the prompt was heard, so it is no answer to it. A dictation is kept; the answer to a prompt
            // that this one replaced has nothing left to say.
            if let asked = heldPermission(context: context, session: session, isSpeakerMuted: isSpeakerMuted,
                                          first: context.isAnsweringPrompt ? [] : [.keepDictation(text: text)]) {
                return asked
            }
            if context.isWaitingPermission {
                return TransitionResult(
                    .awaitingPermission,
                    effects: [.processPermissionTranscription(text: text)],
                    contextUpdate: { $0.withTranscription(text) }
                )
            }
            // A request voice does not ask, as one held for Koe, waits all the same.
            if context.mutedDuringTranscription || session?.isWaitingPermission == true {
                return TransitionResult(.listeningReady, effects: [.keepDictation(text: text), .playReadyTone],
                                        contextUpdate: { $0.withTranscription(text) })
            }
            // The new message supersedes the held replies: read after its answer they would be stale
            // (the chat keeps them).
            return TransitionResult(
                .waitingForAgent,
                effects: [.playSentTone, .sendToAgent(text: text), .startProcessingFeedback],
                contextUpdate: { $0.withTranscription(text).withNewTurn().withHeldStateReset() }
            )

        case (.transcribing, .transcriptionFailed(let error)):
            if let asked = heldPermission(context: context, session: session, isSpeakerMuted: isSpeakerMuted) {
                return asked
            }
            // With a permission pending, treat it as an answer that was not understood.
            if context.isWaitingPermission {
                return TransitionResult(
                    .awaitingPermission,
                    effects: [.processPermissionTranscription(text: "")],
                    contextUpdate: { $0.withError(error) }
                )
            }
            // The VAD resumes when the tone ends.
            return TransitionResult(
                .listeningReady,
                effects: [.playReadyTone, .showError(message: error)],
                contextUpdate: { $0.withError(error) }
            )

        case (.transcribing, .userDeactivatedVoice):
            return TransitionResult(
                .inactive,
                effects: [.stopAllServices]
            )

        case (.transcribing, .sessionSuspended):
            // The transcription goes on in the background.
            return TransitionResult(
                .transcribing,
                effects: [],
                contextUpdate: { $0.withSuspended(true) }
            )

        case (.transcribing, .sessionResumed):
            return TransitionResult(
                .transcribing,
                effects: [],
                contextUpdate: { $0.withSuspended(false) }
            )

        // ============================================================
        // MARK: - WAITING FOR AGENT
        // ============================================================

        case (.waitingForAgent, .agentResponseReceived(let text)):
            if isSpeakerMuted {
                if !context.isAgentProcessing {
                    return TransitionResult(
                        .listeningReady,
                        effects: [.stopProcessingFeedback, .configureVADNormal, .playReadyTone],
                        contextUpdate: { $0.withAgentResponse(text).withProcessing(false) }
                    )
                }
                return TransitionResult(
                    .waitingForAgent,
                    effects: [],
                    contextUpdate: { $0.withAgentResponse(text) }
                )
            } else {
                // Stay in waitingForAgent until the TTS actually sounds.
                return TransitionResult(
                    .waitingForAgent,
                    effects: [.speakResponse(text: text)],
                    contextUpdate: { $0.withAgentResponse(text).withAwaitingTTSStart(true) }
                )
            }

        case (.waitingForAgent, .ttsStartedSpeaking):
            return TransitionResult(
                .speaking,
                effects: [.stopProcessingFeedback],
                contextUpdate: { $0.withAwaitingTTSStart(false) }
            )

        case (.waitingForAgent, .agentProcessingFinished):
            if context.lastAgentResponse == nil {
                // The end of the turn can arrive before its reply: keep waiting for it.
                return TransitionResult(
                    .waitingForAgent,
                    effects: [.stopProcessingFeedback],
                    contextUpdate: { $0.withProcessing(false) }
                )
            }
            if context.isAwaitingTTSStart {
                // A speakResponse is on its way to sounding. The ready tone would play just before
                // the reply, so the TTS cycle (started, then finished or failed) closes the turn.
                return TransitionResult(
                    .waitingForAgent,
                    effects: [.stopProcessingFeedback],
                    contextUpdate: { $0.withProcessing(false) }
                )
            }
            // The VAD resumes when the tone ends.
            return TransitionResult(
                .listeningReady,
                effects: [.stopProcessingFeedback, .playReadyTone],
                contextUpdate: { $0.withProcessing(false) }
            )

        case (.waitingForAgent, .promptNotSent):
            // The prompt waited on will never reach the agent (refused, or given up by the
            // outbox): no turn and no reply come for it, so the user has the floor again. A
            // reply already being voiced closes the turn through the TTS cycle instead.
            if context.isAwaitingTTSStart { return nil }
            return TransitionResult(
                .listeningReady,
                effects: [.stopProcessingFeedback, .configureVADNormal, .playReadyTone],
                contextUpdate: { $0.withProcessing(false) }
            )

        case (.waitingForAgent, .agentRequestedPermission(let tool, _, let allowAlways)):
            // Another permission is pending: ActionDispatcher queues the new one.
            if context.isWaitingPermission {
                return TransitionResult(.waitingForAgent, effects: [])
            }
            return askNewPermission(tool: tool, allowAlways: allowAlways, context: context, session: session,
                                    isSpeakerMuted: isSpeakerMuted, first: [.stopProcessingFeedback])

        case (.waitingForAgent, .agentCompactingStarted):
            return TransitionResult(
                .waitingForAgent,
                effects: isSpeakerMuted ? [] : [.speakCompactingMessage],
                contextUpdate: { $0.withCompacting(true) }
            )

        case (.waitingForAgent, .agentCompactingFinished):
            return TransitionResult(
                .waitingForAgent,
                effects: [],
                contextUpdate: { $0.withCompacting(false) }
            )

        case (.waitingForAgent, .userDeactivatedVoice):
            return TransitionResult(
                .inactive,
                effects: [.stopProcessingFeedback, .stopAllServices]
            )

        case (.waitingForAgent, .userCancelled):
            // The VAD resumes when the tone ends.
            return TransitionResult(
                .listeningReady,
                effects: [.stopProcessingFeedback, .cancelAgentOperation, .playReadyTone],
                contextUpdate: { $0.withProcessing(false) }
            )

        case (.waitingForAgent, .userToggledMute):
            return TransitionResult(.waitingForAgent, effects: [])

        case (.waitingForAgent, .sessionEnded):
            // The session can end while waiting for the agent ("continue with clear" in plan mode). Go
            // to listeningReady, not inactive: voice stays on for the new session that may follow.
            return TransitionResult(
                .listeningReady,
                effects: [.stopProcessingFeedback, .configureVADNormal, .playReadyTone],
                contextUpdate: { $0.withProcessing(false).withAgentResponse(nil) }
            )

        case (.waitingForAgent, .sessionSuspended):
            // Keep the state for when the user comes back.
            return TransitionResult(
                .waitingForAgent,
                effects: [.stopProcessingFeedback, .pauseVAD],
                contextUpdate: { $0.withSuspended(true) }
            )

        case (.waitingForAgent, .sessionResumed):
            // Catch up with the session's actual state.
            if session?.hasVoicePermission == true, let tool = session?.pendingPermissionTool {
                return askNewPermission(tool: tool, context: context.withSuspended(false), session: session,
                                        isSpeakerMuted: isSpeakerMuted, first: [.stopProcessingFeedback])
                    .map { asked in chaining(asked) { $0.withSuspended(false) } }
            } else if session?.isProcessing ?? false {
                return TransitionResult(
                    .waitingForAgent,
                    effects: [.startProcessingFeedback],
                    contextUpdate: { $0.withSuspended(false).withProcessing(true) }
                )
            }
            return TransitionResult(
                .listeningReady,
                effects: [.stopProcessingFeedback, .configureVADNormal, .playReadyTone],
                contextUpdate: { $0.withSuspended(false).withProcessing(false) }
            )

        // ============================================================
        // MARK: - SPEAKING
        // ============================================================

        case (.speaking, .ttsFinishedSpeaking):
            if context.isWaitingPermission {
                // One that came while a reply was read, or whose reading was cut.
                if let asked = heldPermission(context: context, session: session, isSpeakerMuted: isSpeakerMuted) {
                    return asked
                }
                // The prompt was read: the mic opens when the ready tone ends.
                return TransitionResult(.speaking, effects: [.playReadyTone],
                                        contextUpdate: { $0.withPermissionPrompt(.heard) })
            }
            // While the agent is still working, wait for more replies. A background turn is not
            // waited for: the user gets the floor.
            if (session?.isProcessing ?? false) && !context.isBackgroundTurn {
                return TransitionResult(
                    .waitingForAgent,
                    effects: [.pauseVAD, .startProcessingFeedback]
                )
            } else {
                // Stay in speaking while the ready tone plays; the VAD resumes when it ends.
                return TransitionResult(
                    .speaking,
                    effects: [.playReadyTone]
                )
            }

        case (.speaking, .ttsCut) where context.permissionPrompt == .reading && !isSpeakerMuted,
             (.speaking, .ttsFailed) where context.permissionPrompt == .reading && !isSpeakerMuted:
            // The prompt did not sound whole: what the user says next answers nothing, and has it read again. Not at
            // once: a voice that keeps failing would never give the mic back.
            return TransitionResult(.awaitingPermission, effects: [.playReadyTone])

        case (_, .ttsCut), (.speaking, .ttsFailed):
            // With nothing asked in it, a speech that ends early ends all the same.
            return baseTransition(
                from: state,
                on: .ttsFinishedSpeaking,
                context: context,
                session: session,
                isMicMuted: isMicMuted,
                isSpeakerMuted: isSpeakerMuted
            )

        case (.waitingForAgent, .ttsFailed):
            // speakResponse failed before sounding, so ttsStartedSpeaking will never arrive.
            if context.isAgentProcessing {
                return TransitionResult(
                    .waitingForAgent,
                    effects: [],
                    contextUpdate: { $0.withAwaitingTTSStart(false) }
                )
            }
            return TransitionResult(
                .listeningReady,
                effects: [.stopProcessingFeedback, .playReadyTone],
                contextUpdate: { $0.withAwaitingTTSStart(false) }
            )

        case (.speaking, .ttsStartedSpeaking):
            // Another chunk started while already speaking (a further reply queued during the ready
            // tone). Pause the VAD again, in case something resumed it: the mic must not stay open
            // while the TTS sounds.
            return TransitionResult(
                .speaking,
                effects: [.pauseVAD]
            )

        case (.speaking, .readyToneCompleted):
            // It came, or moved to another part, during the tone.
            if let asked = heldPermission(context: context, session: session, isSpeakerMuted: isSpeakerMuted) {
                return asked
            }
            if context.isWaitingPermission {
                return TransitionResult(
                    .awaitingPermission,
                    effects: [.configureVADForPermission, .resumeVAD]
                )
            }
            return TransitionResult(
                .listeningReady,
                effects: [.configureVADNormal, .resumeVAD]
            )

        case (.speaking, .userSkippedTTS):
            if context.isWaitingPermission {
                // It was a reply: the end of the speech asks the permission.
                if context.permissionPrompt == .unheard { return TransitionResult(.speaking, effects: [.stopTTS]) }
                // The user silences the prompt itself to answer it, as with the speaker's mute.
                return TransitionResult(
                    .awaitingPermission,
                    effects: [.stopTTS, .configureVADForPermission, .playReadyTone],
                    contextUpdate: { $0.withPermissionPrompt(.heard) }
                )
            }
            if (session?.isProcessing ?? false) && !context.isBackgroundTurn {
                return TransitionResult(
                    .waitingForAgent,
                    effects: [.stopTTS, .pauseVAD, .startProcessingFeedback]
                )
            } else {
                // The VAD resumes when the tone ends.
                return TransitionResult(
                    .listeningReady,
                    effects: [.stopTTS, .playReadyTone]
                )
            }

        case (.speaking, .userDeactivatedVoice):
            return TransitionResult(
                .inactive,
                effects: [.stopTTS, .stopAllServices]
            )

        case (.speaking, .userToggledMute):
            return TransitionResult(.speaking, effects: [])

        case (.speaking, .agentRequestedPermission(let tool, _, _)):
            // Another permission is pending: ActionDispatcher queues the new one.
            if context.isWaitingPermission {
                return TransitionResult(.speaking, effects: [])
            }
            let permToolUseId = session?.pendingPermissionToolUseId
            let permRequestId = session?.pendingPermissionRequestId
            // Do not cut the TTS: ttsFinishedSpeaking handles the permission.
            return TransitionResult(
                .speaking,
                effects: [],
                contextUpdate: { $0.withPermission(isWaiting: true, tool: tool, requestId: permRequestId, toolUseId: permToolUseId) }
            )

        case (.speaking, .agentProcessingFinished):
            return TransitionResult(
                .speaking,
                effects: [],
                contextUpdate: { $0.withProcessing(false) }
            )

        case (.speaking, .agentResponseReceived(let text)):
            if isSpeakerMuted {
                return TransitionResult(
                    .speaking,
                    effects: [],
                    contextUpdate: { $0.withAgentResponse(text) }
                )
            } else {
                // The TTS queues it after what it is reading.
                return TransitionResult(
                    .speaking,
                    effects: [.speakResponse(text: text)],
                    contextUpdate: { $0.withAgentResponse(text) }
                )
            }

        case (.speaking, .sessionEnded):
            // The session can end while the TTS speaks ("continue with clear" in plan mode). Go to
            // listeningReady, not inactive: voice stays on for the new session.
            return TransitionResult(
                .listeningReady,
                effects: [.stopTTS, .configureVADNormal, .playReadyTone],
                contextUpdate: { $0.withPermission(isWaiting: false, tool: nil).withProcessing(false).withAgentResponse(nil) }
            )

        case (.speaking, .sessionSuspended):
            // With the TTS stopped there is nothing to speak: go to the state that follows.
            if context.isWaitingPermission {
                return TransitionResult(
                    .awaitingPermission,
                    effects: [.stopTTS, .pauseVAD],
                    contextUpdate: { $0.withSuspended(true) }
                )
            }
            if context.isAgentProcessing {
                return TransitionResult(
                    .waitingForAgent,
                    effects: [.stopTTS, .pauseVAD],
                    contextUpdate: { $0.withSuspended(true) }
                )
            }
            return TransitionResult(
                .listeningReady,
                effects: [.stopTTS, .pauseVAD],
                contextUpdate: { $0.withSuspended(true) }
            )

        case (.speaking, .sessionResumed):
            // Should not happen: sessionSuspended leaves speaking.
            return TransitionResult(
                .listeningReady,
                effects: [.playReadyTone],
                contextUpdate: { $0.withSuspended(false) }
            )

        case (.speaking, .toolFinished(let tool, let toolUseId)),
             (.awaitingPermission, .toolFinished(let tool, let toolUseId)):
            // A parallel tool, or no permission pending.
            guard context.isWaitingPermission, SessionSnapshot.isPermissionCall(
                pendingToolUseId: context.pendingPermissionToolUseId, pendingTool: context.pendingPermissionTool,
                toolUseId: toolUseId, tool: tool) else { return TransitionResult(state) }
            // The tool that asked for permission ran: it was approved in the terminal.
            return TransitionResult(
                .waitingForAgent,
                effects: [.stopTTS, .configureVADNormal, .pauseVAD, .startProcessingFeedback],
                contextUpdate: { $0.withPermission(isWaiting: false, tool: nil).withProcessing(true) }
            )

        // ============================================================
        // MARK: - AWAITING PERMISSION
        // ============================================================

        case (.awaitingPermission, .speechStarted):
            return TransitionResult(
                .capturing,
                effects: [.stopTTS], // In case it was repeating the question
                contextUpdate: { $0.withUtterance(isAnswer: $0.permissionPrompt == .heard) }
            )

        case (.awaitingPermission, .userDeactivatedVoice):
            return TransitionResult(
                .inactive,
                effects: [.stopTTS, .stopAllServices]
            )

        case (.awaitingPermission, .userCancelled):
            // Cancelling denies the permission. The VAD resumes when the tone ends.
            return TransitionResult(
                .listeningReady,
                effects: [
                    .stopTTS,
                    .configureVADNormal,
                    .sendPermissionResponse(granted: false, always: false, requestId: context.pendingPermissionRequestId),
                    .playReadyTone
                ],
                contextUpdate: { $0.withPermission(isWaiting: false, tool: nil) }
            )

        case (.awaitingPermission, .ttsFinishedSpeaking):
            // The VAD resumes only when the ready tone ends, so that it does not take the echo of the
            // TTS for the user's voice.
            return TransitionResult(
                .awaitingPermission,
                effects: [.playReadyTone]
            )

        case (.awaitingPermission, .readyToneCompleted):
            return TransitionResult(
                .awaitingPermission,
                effects: [.resumeVAD]
            )

        case (.awaitingPermission, .ttsFailed):
            // What repeats the prompt was not said: listen for the answer all the same.
            return TransitionResult(.awaitingPermission,
                                    effects: context.isSuspended || context.isAudioInterrupted ? [] : [.resumeVAD])

        case (.awaitingPermission, .ttsStartedSpeaking):
            // The TTS started (the next question of AskUserQuestion, a repeated prompt): go to speaking
            // so that the VAD does not hear it. ttsFinishedSpeaking leads back here after the tone.
            return TransitionResult(
                .speaking,
                effects: [.pauseVAD]
            )

        case (.awaitingPermission, .agentProcessingStarted):
            // The user answered in the terminal and the agent moved on.
            return TransitionResult(
                .waitingForAgent,
                effects: [.stopTTS, .configureVADNormal, .pauseVAD, .startProcessingFeedback],
                contextUpdate: { $0.withPermission(isWaiting: false, tool: nil).withNewTurn() }
            )

        case (.awaitingPermission, .agentProcessingFinished):
            // Denied in the terminal: the agent stopped.
            return TransitionResult(
                .listeningReady,
                effects: [.stopTTS, .configureVADNormal, .playReadyTone],
                contextUpdate: { $0.withPermission(isWaiting: false, tool: nil) }
            )

        case (.awaitingPermission, .userPromptSubmitted):
            // The user sent a prompt from the terminal instead of answering here.
            return TransitionResult(
                .waitingForAgent,
                effects: [.stopTTS, .configureVADNormal, .pauseVAD, .startProcessingFeedback],
                contextUpdate: { $0.withPermission(isWaiting: false, tool: nil).withNewTurn() }
            )

        case (.awaitingPermission, .userToggledMute):
            if isMicMuted {
                // The permission is still pending.
                return TransitionResult(.awaitingPermission, effects: [.pauseVAD])
            } else {
                // Start the capture if it had stopped, and listen for the answer.
                return TransitionResult(.awaitingPermission, effects: [.startVAD, .resumeVAD])
            }

        case (.awaitingPermission, .sessionEnded):
            // The session can end while it waits for a permission ("continue with clear" in plan mode).
            // Go to listeningReady, not inactive: voice stays on for the new session.
            return TransitionResult(
                .listeningReady,
                effects: [.stopTTS, .stopProcessingFeedback, .configureVADNormal, .playReadyTone],
                contextUpdate: { $0.withPermission(isWaiting: false, tool: nil).withProcessing(false).withAgentResponse(nil) }
            )

        case (.awaitingPermission, .sessionSuspended):
            // Keep the state and the pending permission for when the user comes back.
            return TransitionResult(
                .awaitingPermission,
                effects: [.stopTTS, .pauseVAD],
                contextUpdate: { $0.withSuspended(true) }
            )

        case (.awaitingPermission, .sessionResumed):
            // Its prompt is read, also one that came or was cut short while the user was away, so that their first
            // answer counts.
            let asked = askPermission(context: context.withSuspended(false), session: session, isSpeakerMuted: isSpeakerMuted)
                ?? TransitionResult(.awaitingPermission, effects: [.resumeVAD])
            return chaining(asked) { $0.withSuspended(false) }

        // ============================================================
        // MARK: - AUDIO INTERRUPTION (global, any active state)
        // ============================================================

        // Another app claimed the microphone, or the engine failed silently.
        case (.listeningReady, .audioInterrupted):
            return TransitionResult(
                .listeningReady,
                effects: [.pauseVAD],
                contextUpdate: { $0.withAudioInterrupted(true) }
            )

        case (.capturing, .audioInterrupted):
            return chaining(utteranceLost(context: context.withAudioInterrupted(true), session: session, isSpeakerMuted: isSpeakerMuted,
                                          effects: [.pauseVAD])) { $0.withAudioInterrupted(true) }

        case (.speaking, .audioInterrupted) where context.permissionPrompt == .reading:
            // The prompt is cut, and read whole once the audio is back.
            return TransitionResult(.listeningReady, effects: [.stopTTS, .pauseVAD],
                                    contextUpdate: { $0.withAudioInterrupted(true) })

        case (.initializing, .audioInterrupted),
             (.transcribing, .audioInterrupted),
             (.waitingForAgent, .audioInterrupted),
             (.speaking, .audioInterrupted),
             (.awaitingPermission, .audioInterrupted):
            // Only mark the interruption and keep the state.
            return TransitionResult(
                state,
                effects: [],
                contextUpdate: { $0.withAudioInterrupted(true) }
            )

        case (.listeningReady, .audioRecovered), (.awaitingPermission, .audioRecovered):
            let recovered = context.withAudioInterrupted(false)
            if let asked = heldPermission(context: recovered, session: session, isSpeakerMuted: isSpeakerMuted) {
                return chaining(asked) { $0.withAudioInterrupted(false) }
            }
            if state == .awaitingPermission {
                return TransitionResult(.awaitingPermission, effects: [.resumeVAD],
                                        contextUpdate: { $0.withAudioInterrupted(false) })
            }
            return TransitionResult(
                .listeningReady,
                effects: [.playReadyTone, .resumeVAD],
                contextUpdate: { $0.withAudioInterrupted(false) }
            )

        case (.capturing, .audioRecovered):
            // Restarting the audio destroyed the utterance in progress, so its speechEnded will never
            // arrive.
            return chaining(utteranceLost(context: context.withAudioInterrupted(false), session: session,
                                          isSpeakerMuted: isSpeakerMuted, effects: [.playReadyTone, .resumeVAD])) { $0.withAudioInterrupted(false) }

        case (.initializing, .audioRecovered),
             (.transcribing, .audioRecovered),
             (.waitingForAgent, .audioRecovered),
             (.speaking, .audioRecovered):
            // The VAD resumes when the FSM needs it.
            return TransitionResult(
                state,
                effects: [],
                contextUpdate: { $0.withAudioInterrupted(false) }
            )

        // The recovery failed for good (retries exhausted, or another app holds the microphone). Go to
        // .error so that the UI shows it and the user can retry.
        case (_, .audioRecoveryFailed(let reason)):
            if state == .inactive || state == .error {
                return nil
            }
            return TransitionResult(
                .error,
                effects: [.stopProcessingFeedback, .pauseAllServices, .showError(message: reason)],
                contextUpdate: { $0.withError(reason).withAudioInterrupted(true) }
            )

        // ============================================================
        // MARK: - MIC MUTE (global toggle, like the speaker's)
        // ============================================================
        // The mute lives in AppState, not in the context; the caller updates it before sending
        // .userToggledMute. The states where it changes the VAD or the capture are handled above.

        case (_, .userToggledMute):
            return TransitionResult(state, effects: [])

        // ============================================================
        // MARK: - ERROR
        // ============================================================

        case (.error, .userActivatedVoice):
            // One tap on the voice button retries straight from the error.
            return TransitionResult(
                .initializing,
                effects: [.initializeServices],
                contextUpdate: { $0.withError(nil).withAudioInterrupted(false) }
            )

        case (.error, .userDeactivatedVoice):
            // An audio error can arrive with the models loaded and the capture held: free them as from
            // any other state.
            return TransitionResult(
                .inactive,
                effects: [.stopAllServices],
                contextUpdate: { $0.withError(nil) }
            )

        // ============================================================
        // MARK: - SPEAKER MUTE (global, any active state)
        // ============================================================

        // Muting the speaker while the TTS speaks stops it and moves on.
        case (.speaking, .userToggledSpeakerMute(true)):
            if context.isWaitingPermission {
                return TransitionResult(
                    .awaitingPermission,
                    effects: [.stopTTS, .configureVADForPermission, .playReadyTone],
                    contextUpdate: { $0.withPermissionPrompt(.heard) }
                )
            } else if context.isAgentProcessing && !context.isBackgroundTurn {
                return TransitionResult(
                    .waitingForAgent,
                    effects: [.stopTTS, .configureVADNormal, .pauseVAD]
                )
            } else {
                return TransitionResult(
                    .listeningReady,
                    effects: [.stopTTS, .configureVADNormal, .playReadyTone]
                )
            }

        // In the other states nothing has to react: AppState already has the new value.
        case (_, .userToggledSpeakerMute):
            return TransitionResult(state, effects: [])

        // ============================================================
        // MARK: - TOOL STARTED (global, for the sound feedback)
        // ============================================================

        case (.inactive, .toolStarted):
            return nil

        case (.waitingForAgent, .toolStarted):
            // Clear lastAgentResponse: if the turn ends now, there may still be a final reply to come
            // after the tool.
            return TransitionResult(
                .waitingForAgent,
                effects: [.playToolTone],
                contextUpdate: { $0.withAgentResponse(nil) }
            )

        case (.speaking, .toolStarted):
            // What was read is an intermediate reply. Clear lastAgentResponse so that the end of the
            // turn waits for the final one, after the tool.
            return TransitionResult(
                .speaking,
                effects: [.playToolTone],
                contextUpdate: { $0.withAgentResponse(nil) }
            )

        case (_, .toolStarted):
            return TransitionResult(
                state,
                effects: [.playToolTone]
            )

        // ============================================================
        // MARK: - USER PROMPT SUBMITTED (global, except inactive)
        // ============================================================

        case (.inactive, .userPromptSubmitted):
            // Sending text must not turn voice on.
            return nil

        case (_, .userPromptSubmitted):
            let effects: [VoiceSideEffect] = state == .speaking
                ? [.stopTTS, .pauseVAD, .markMessageSent, .startProcessingFeedback]
                : [.pauseVAD, .markMessageSent, .startProcessingFeedback]
            // Like a sent dictation, it supersedes the held replies.
            return TransitionResult(
                .waitingForAgent,
                effects: effects,
                contextUpdate: { $0.withNewTurn().withHeldStateReset() }
            )

        // ============================================================
        // MARK: - Default / Unhandled
        // ============================================================

        default:
            return nil
        }
    }
}
