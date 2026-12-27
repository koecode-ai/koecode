// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Immutable context for the voice FSM. Holds additional information needed to make transition
// decisions.
//
// NOTE: The context is immutable and is fully replaced on each transition. This guarantees
// predictability and makes debugging easier.
//
// Microphone and speaker mute do NOT live here: they are global across sessions and are read
// directly from AppState, passed as a parameter to the transition table.

import Foundation

/// Immutable context of the voice conversation FSM.
public struct VoiceContext: Equatable, Sendable {

    // MARK: - Session State

    public private(set) var agentSessionId: String?

    public private(set) var isSessionReady: Bool

    public private(set) var isAgentProcessing: Bool

    public private(set) var isWaitingPermission: Bool

    public private(set) var pendingPermissionTool: String?

    /// Which request it is (`request_id`)
    public private(set) var pendingPermissionRequestId: String?

    /// The tool call that asked for the permission.
    public private(set) var pendingPermissionToolUseId: String?

    /// How far the pending permission's prompt (of a question, the part it asks) was read aloud.
    public private(set) var permissionPrompt: PermissionPrompt

    public nonisolated enum PermissionPrompt: Sendable {
        /// Not read, or cut before its end.
        case unheard
        case reading
        /// Read to its end, or not read because the user silenced it: only then does what they say answer it.
        case heard
    }

    /// The part the pending question asks. It can be ahead of the session's own: the engine tells
    /// an answer later.
    public private(set) var pendingQuestionPart = 0

    /// Whether what the user is saying began as an answer to a prompt they had heard, and not as a
    /// dictation. If another prompt takes that one's place meanwhile, the words are neither its
    /// answer nor a message.
    public private(set) var isAnsweringPrompt = false
    public private(set) var mutedDuringTranscription = false

    public private(set) var isCompacting: Bool

    /// Whether the user is in another session.
    public private(set) var isSuspended: Bool

    /// Another app claimed the microphone, or the engine failed silently.
    public private(set) var isAudioInterrupted: Bool

    /// A `speakResponse` went out and its `ttsStartedSpeaking` has not arrived yet. An
    /// `agentProcessingFinished` in that window must not play the ready tone: the reply is about
    /// to sound.
    public private(set) var isAwaitingTTSStart: Bool

    public private(set) var lastError: String?

    public private(set) var lastTranscription: String?

    public private(set) var lastAgentResponse: String?

    // MARK: - Held replies (the user has the floor)

    /// The agent turn in progress was not opened by the user: it never takes
    /// the mic, and only its final reply is read, later.
    public private(set) var isBackgroundTurn: Bool

    /// Latest reply of the background turn; queued when the turn ends.
    public private(set) var backgroundTurnResponse: String?

    /// Replies waiting for the user to be quiet, oldest first. Read in order
    /// once the FSM has been in listeningReady for a while.
    public private(set) var heldResponses: [String]
    public private(set) var hasUnsentNotice = false

    public func withUnsentNotice(_ pending: Bool) -> VoiceContext {
        updated { $0.hasUnsentNotice = pending }
    }

    /// Safety cap: beyond it the oldest held replies are dropped (the chat
    /// keeps them).
    public static let maxHeldResponses = 30

    // MARK: - Debugging Counters

    public private(set) var lastTransitionTimestamp: Date

    public private(set) var transitionCount: Int

    // MARK: - Initialization

    public init(
        agentSessionId: String? = nil,
        isSessionReady: Bool = false,
        isAgentProcessing: Bool = false,
        isWaitingPermission: Bool = false,
        pendingPermissionTool: String? = nil,
        pendingPermissionRequestId: String? = nil,
        pendingPermissionToolUseId: String? = nil,
        permissionPrompt: PermissionPrompt = .unheard,
        isCompacting: Bool = false,
        isSuspended: Bool = false,
        isAudioInterrupted: Bool = false,
        isAwaitingTTSStart: Bool = false,
        lastError: String? = nil,
        lastTranscription: String? = nil,
        lastAgentResponse: String? = nil,
        isBackgroundTurn: Bool = false,
        backgroundTurnResponse: String? = nil,
        heldResponses: [String] = [],
        lastTransitionTimestamp: Date = Date(),
        transitionCount: Int = 0
    ) {
        self.agentSessionId = agentSessionId
        self.isSessionReady = isSessionReady
        self.isAgentProcessing = isAgentProcessing
        self.isWaitingPermission = isWaitingPermission
        self.pendingPermissionTool = pendingPermissionTool
        self.pendingPermissionRequestId = pendingPermissionRequestId
        self.pendingPermissionToolUseId = pendingPermissionToolUseId
        self.permissionPrompt = permissionPrompt
        self.isCompacting = isCompacting
        self.isSuspended = isSuspended
        self.isAudioInterrupted = isAudioInterrupted
        self.isAwaitingTTSStart = isAwaitingTTSStart
        self.lastError = lastError
        self.lastTranscription = lastTranscription
        self.lastAgentResponse = lastAgentResponse
        self.isBackgroundTurn = isBackgroundTurn
        self.backgroundTurnResponse = backgroundTurnResponse
        self.heldResponses = heldResponses
        self.lastTransitionTimestamp = lastTransitionTimestamp
        self.transitionCount = transitionCount
    }

    // MARK: - Factory Methods

    public static var initial: VoiceContext {
        VoiceContext()
    }

    // MARK: - Builders

    /// Copy with `change` applied and the transition counters advanced.
    private func updated(_ change: (inout VoiceContext) -> Void) -> VoiceContext {
        var copy = self
        change(&copy)
        copy.lastTransitionTimestamp = Date()
        copy.transitionCount = transitionCount + 1
        return copy
    }

    public func withSession(
        agentSessionId: String?,
        isReady: Bool
    ) -> VoiceContext {
        updated {
            $0.agentSessionId = agentSessionId
            $0.isSessionReady = isReady
        }
    }

    public func withSuspended(_ suspended: Bool) -> VoiceContext {
        updated { $0.isSuspended = suspended }
    }

    public func withProcessing(_ isProcessing: Bool) -> VoiceContext {
        updated { $0.isAgentProcessing = isProcessing }
    }

    public func withPermission(
        isWaiting: Bool,
        tool: String? = nil,
        requestId: String? = nil,
        toolUseId: String? = nil,
        prompt: PermissionPrompt = .unheard
    ) -> VoiceContext {
        updated {
            $0.isWaitingPermission = isWaiting
            $0.pendingPermissionTool = tool
            $0.pendingPermissionRequestId = requestId
            $0.pendingPermissionToolUseId = toolUseId
            $0.permissionPrompt = prompt
        }
    }

    /// Waits for the permission `other` waits for, read as far as `prompt`.
    func withPermission(of other: VoiceContext, prompt: PermissionPrompt) -> VoiceContext {
        withPermission(isWaiting: true, tool: other.pendingPermissionTool, requestId: other.pendingPermissionRequestId,
                       toolUseId: other.pendingPermissionToolUseId, prompt: prompt)
    }

    /// The pending permission's prompt was read as far as `prompt`.
    public func withPermissionPrompt(_ prompt: PermissionPrompt) -> VoiceContext {
        updated { $0.permissionPrompt = prompt }
    }

    /// The pending question asks its part `part`, read as far as `prompt`.
    public func withQuestionPart(_ part: Int, prompt: PermissionPrompt = .unheard) -> VoiceContext {
        updated {
            $0.pendingQuestionPart = part
            $0.permissionPrompt = prompt
        }
    }

    /// The user starts to speak: an answer to a prompt they heard, or a dictation.
    public func withUtterance(isAnswer: Bool) -> VoiceContext {
        updated {
            $0.isAnsweringPrompt = isAnswer
            $0.mutedDuringTranscription = false
        }
    }

    public func withMutedTranscription() -> VoiceContext {
        updated { $0.mutedDuringTranscription = true }
    }

    public func withCompacting(_ isCompacting: Bool) -> VoiceContext {
        updated { $0.isCompacting = isCompacting }
    }

    public func withError(_ error: String?) -> VoiceContext {
        updated { $0.lastError = error }
    }

    public func withTranscription(_ text: String?) -> VoiceContext {
        updated { $0.lastTranscription = text }
    }

    public func withAgentResponse(_ text: String?) -> VoiceContext {
        updated { $0.lastAgentResponse = text }
    }

    public func withAudioInterrupted(_ interrupted: Bool) -> VoiceContext {
        updated { $0.isAudioInterrupted = interrupted }
    }

    public func withAwaitingTTSStart(_ awaiting: Bool) -> VoiceContext {
        updated { $0.isAwaitingTTSStart = awaiting }
    }

    /// Starts a turn of the agent. Also clears `isAwaitingTTSStart`: a turn cancelled (or a session
    /// ended) with a reply about to be read leaves it set, and with the speaker muted the next turn
    /// would wait for a TTS that never starts.
    public func withNewTurn() -> VoiceContext {
        withProcessing(true).withAgentResponse(nil).withAwaitingTTSStart(false)
    }

    /// Marks the start of a turn the user did not open.
    public func withBackgroundTurnStarted() -> VoiceContext {
        updated {
            $0.isBackgroundTurn = true
            $0.backgroundTurnResponse = nil
        }
    }

    /// Keeps the latest reply of the background turn (its final one wins).
    public func withBackgroundTurnResponse(_ text: String) -> VoiceContext {
        updated { $0.backgroundTurnResponse = text }
    }

    /// Ends the background turn, queueing its final reply if it had one.
    public func withBackgroundTurnEnded() -> VoiceContext {
        let final = backgroundTurnResponse
        return updated {
            $0.isBackgroundTurn = false
            $0.backgroundTurnResponse = nil
            if let final { $0.appendHeld(final) }
        }
    }

    /// Queues a reply to read when the user is quiet.
    public func withHeldResponse(_ text: String) -> VoiceContext {
        updated { $0.appendHeld(text) }
    }

    /// Empties the queue after reading it. A background turn in progress
    /// keeps going.
    public func withoutHeldResponses() -> VoiceContext {
        updated {
            $0.heldResponses = []
            $0.hasUnsentNotice = false
        }
    }

    /// Ends the background turn without queueing its reply, which is
    /// superseded (the user took part in the turn, or the FSM now waits for
    /// the agent). Held replies stay.
    public func withBackgroundTurnDropped() -> VoiceContext {
        guard isBackgroundTurn || backgroundTurnResponse != nil else { return self }
        return updated {
            $0.isBackgroundTurn = false
            $0.backgroundTurnResponse = nil
        }
    }

    /// Forgets held replies and the background turn: the session ended or
    /// was left, voice was turned off, or the user sent a new prompt (the
    /// chat keeps the replies).
    public func withHeldStateReset() -> VoiceContext {
        updated {
            $0.heldResponses = []
            $0.isBackgroundTurn = false
            $0.backgroundTurnResponse = nil
        }
    }

    private mutating func appendHeld(_ text: String) {
        heldResponses.append(text)
        if heldResponses.count > Self.maxHeldResponses {
            heldResponses.removeFirst(heldResponses.count - Self.maxHeldResponses)
        }
    }

    /// Advances the transition counters without other changes.
    public func incrementTransition() -> VoiceContext {
        updated { _ in }
    }
}

// MARK: - Debugging

extension VoiceContext: CustomStringConvertible {
    public var description: String {
        var parts: [String] = []
        if let sessionId = agentSessionId {
            parts.append("session:\(sessionId.prefix(8))")
        }
        if isSessionReady { parts.append("ready") }
        if isAgentProcessing { parts.append("processing") }
        if isWaitingPermission { parts.append("permission:\(pendingPermissionTool ?? "?")") }
        if isCompacting { parts.append("compacting") }
        if isAudioInterrupted { parts.append("audioInterrupted") }
        if isAwaitingTTSStart { parts.append("awaitingTTS") }
        if isBackgroundTurn { parts.append("backgroundTurn") }
        if !heldResponses.isEmpty { parts.append("held:\(heldResponses.count)") }
        if let error = lastError { parts.append("error:\(error.prefix(20))") }
        return "Context[\(parts.joined(separator: ", "))]"
    }
}

extension VoiceContext: CustomDebugStringConvertible {
    public var debugDescription: String {
        """
        VoiceContext {
            session: \(agentSessionId ?? "nil") (ready: \(isSessionReady))
            processing: \(isAgentProcessing), permission: \(isWaitingPermission), compacting: \(isCompacting)
            error: \(lastError ?? "nil")
            transitions: \(transitionCount), last: \(lastTransitionTimestamp)
        }
        """
    }
}
