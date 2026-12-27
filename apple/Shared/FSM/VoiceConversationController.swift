// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Central controller of the conversational voice FSM.
// Processes events, computes transitions and notifies the delegate of side effects.
//
// USAGE:
// ======
// 1. Create an instance: let controller = VoiceConversationController()
// 2. Set the delegate: controller.delegate = adapter
// 3. Send events: controller.send(.userActivatedVoice)
// 4. The delegate receives the transitions and runs the side effects
//
// THREAD SAFETY:
// ==============
// The controller is marked @MainActor to guarantee
// that all operations happen on the main thread.

import Foundation
import Combine
import os

/// Central controller of the voice state machine.
@MainActor
@Observable
public final class VoiceConversationController {

    // MARK: - Observable State

    private(set) var transcriptionID = UUID()

    public private(set) var state: VoiceConversationState = .inactive {
        didSet {
            if state != oldValue {
                if state == .transcribing { transcriptionID = UUID() }
                stateSubject.send(state)
            }
        }
    }

    public private(set) var context: VoiceContext = .initial {
        didSet {
            contextSubject.send(context)
        }
    }

    public private(set) var transitionHistory: [TransitionRecord] = []

    /// Events that produced no transition.
    public private(set) var ignoredEvents: [IgnoredEventRecord] = []

    // MARK: - Delegate

    /// Runs the side effects.
    @ObservationIgnored
    public weak var delegate: VoiceConversationDelegate?

    // MARK: - AppState Reference

    @ObservationIgnored
    public weak var appState: AppState?

    // Suspended machines keep receiving events for their own session.
    @ObservationIgnored
    var sessionId: UUID?

    public var activeSession: SessionSnapshot? {
        if let sessionId { return appState?.sessions[sessionId] }
        return appState?.activeSession
    }

    func reconcilePermission() {
        guard sessionId != nil, context.isWaitingPermission else { return }
        let session = activeSession
        if session?.hasVoicePermission != true ||
            session?.pendingPermissionRequestId != context.pendingPermissionRequestId {
            send(.permissionCleared)
        } else if let question = session?.pendingAskUserQuestion, !question.isComplete,
                  question.currentIndex > context.pendingQuestionPart {
            // Answered by voice, on its card or on another device. An earlier part is a state older than an answer
            // of this device.
            send(.questionPartChanged(part: question.currentIndex))
        }
    }

    /// Voice comes to this session with the audio as it was in the one it leaves, which got its events until now.
    func carryAudioInterruption(_ interrupted: Bool) {
        if context.isAudioInterrupted != interrupted { context = context.withAudioInterrupted(interrupted) }
    }

    /// The answer to a part of the pending question did not go: voice, which had moved on, asks it again.
    func askQuestionPartAgain() {
        guard context.isWaitingPermission, let session = activeSession,
              session.pendingPermissionRequestId == context.pendingPermissionRequestId,
              let part = session.pendingAskUserQuestion?.currentIndex, part < context.pendingQuestionPart else { return }
        send(.questionPartChanged(part: part))
    }

    // MARK: - Configuration

    @ObservationIgnored
    public var maxHistorySize: Int = 100

    /// Logs every transition and ignored event.
    @ObservationIgnored
    public var debugMode: Bool = false

    /// Receives each transition and ignored event as an `FSMDebugEvent`. `VoiceServicesAdapter`
    /// sets it while the debug capture is active.
    @ObservationIgnored
    public var onDebugEvent: ((FSMDebugEvent) -> Void)?

    /// Short session label for debug events.
    @ObservationIgnored
    public var debugSessionLabel: String?

    /// While false, every event is ignored.
    @ObservationIgnored
    public var isEnabled: Bool = false

    // MARK: - Combine Publishers

    @ObservationIgnored
    private let stateSubject = PassthroughSubject<VoiceConversationState, Never>()

    @ObservationIgnored
    private let contextSubject = PassthroughSubject<VoiceContext, Never>()

    public var statePublisher: AnyPublisher<VoiceConversationState, Never> {
        stateSubject.eraseToAnyPublisher()
    }

    public var contextPublisher: AnyPublisher<VoiceContext, Never> {
        contextSubject.eraseToAnyPublisher()
    }

    // MARK: - Initialization

    public init() {
        if debugMode {
            Logger.voiceFSM.info("Initialized")
        }
    }

    // MARK: - Event Processing

    /// Sends an event to the FSM.
    /// - Returns: true if there was a transition, false if the event was ignored.
    @discardableResult
    public func send(_ event: VoiceConversationEvent) -> Bool {
        guard isEnabled else {
            if debugMode {
                Logger.voiceFSM.debug("Disabled, ignoring event: \(event)")
            }
            return false
        }

        switch event {
        case .permissionCleared, .questionPartChanged: break // What reconciling sends.
        default: reconcilePermission()
        }
        let oldState = state

        // The mutes are global and live in AppState: the table takes them as parameters rather
        // than from a copy in the context.
        guard let result = VoiceTransitionTable.transition(
            from: state,
            on: event,
            context: context,
            session: activeSession,
            isMicMuted: appState?.isMicMuted ?? false,
            isSpeakerMuted: appState?.isSpeakerMuted ?? false
        ) else {
            recordIgnoredEvent(state: state, event: event)
            // With voice off every tool and session event lands here: no line for each.
            if debugMode, state != .inactive {
                Logger.voiceFSM.debug("Event \(event.shortName) ignored in state \(self.state)")
            }
            return false
        }

        // `.inactive` is also the table's sentinel for "stay". It is a real transition only for
        // the events listed here; leaving one out would keep the FSM in its old state.
        let newState = result.newState == .inactive && oldState != .inactive
            && event != .userDeactivatedVoice && event != .sessionEnded && event != .sessionSuspended
            ? oldState
            : result.newState

        state = newState

        if let contextUpdate = result.contextUpdate {
            let updated = contextUpdate(context)
            // Another request: a question may come with its first parts answered on another device.
            context = updated.pendingPermissionRequestId == context.pendingPermissionRequestId ? updated
                : updated.withQuestionPart(activeSession?.pendingAskUserQuestion?.currentIndex ?? 0,
                                           prompt: updated.permissionPrompt)
        } else {
            context = context.incrementTransition()
        }

        let record = TransitionRecord(
            timestamp: Date(),
            fromState: oldState,
            toState: newState,
            event: event,
            sideEffects: result.sideEffects
        )
        recordTransition(record)

        // The only line of a transition, effects included: the delegates log none, since
        // under Xcode each line can block the main thread.
        if debugMode {
            let effectNames = result.sideEffects.map { $0.shortName }.joined(separator: ", ")
            Logger.voiceFSM.debug("\(oldState) --[\(event.shortName)]--> \(newState) effects: [\(effectNames)]")
        }

        delegate?.voiceController(
            self,
            didTransitionFrom: oldState,
            to: newState,
            on: event
        )

        if !result.sideEffects.isEmpty {
            delegate?.voiceController(self, executeEffects: result.sideEffects)
        }

        return true
    }

    /// Sends several events in sequence.
    /// - Returns: The number of events that caused a transition.
    @discardableResult
    public func send(_ events: [VoiceConversationEvent]) -> Int {
        var transitionCount = 0
        for event in events {
            if send(event) {
                transitionCount += 1
            }
        }
        return transitionCount
    }

    // MARK: - Ignored Events Tracking

    @ObservationIgnored
    public var maxIgnoredEventsSize: Int = 50

    private func recordIgnoredEvent(state: VoiceConversationState, event: VoiceConversationEvent) {
        let record = IgnoredEventRecord(
            timestamp: Date(),
            state: state,
            event: event
        )
        ignoredEvents.append(record)

        if ignoredEvents.count > maxIgnoredEventsSize {
            ignoredEvents.removeFirst()
        }
        onDebugEvent?(record.asDebugEvent(session: debugSessionLabel))
    }

    public func clearIgnoredEvents() {
        ignoredEvents.removeAll()
    }

    public func exportIgnoredEvents() -> String {
        let formatter = DateFormatter()
        formatter.dateFormat = "HH:mm:ss.SSS"

        return ignoredEvents
            .map { record in
                "[\(formatter.string(from: record.timestamp))] state=\(record.state.rawValue) event=\(record.event.shortName)"
            }
            .joined(separator: "\n")
    }

    // MARK: - Context Updates

    /// Changes the context without an event, to match outside state.
    public func updateContext(_ update: (VoiceContext) -> VoiceContext) {
        context = update(context)
    }

    // MARK: - State Queries

    public var isActive: Bool {
        state.isActive
    }

    public var canReceiveVoiceInput: Bool {
        state.canReceiveUserInput
    }

    public var isProcessing: Bool {
        state.isProcessing
    }

    // MARK: - Reset

    public func reset() {
        let oldState = state
        state = .inactive
        context = .initial
        transitionHistory.removeAll()

        if debugMode {
            Logger.voiceFSM.debug("Reset from \(oldState) to \(self.state)")
        }

        delegate?.voiceController(
            self,
            didTransitionFrom: oldState,
            to: .inactive,
            on: .userDeactivatedVoice
        )
    }

    // MARK: - History Management

    private func recordTransition(_ record: TransitionRecord) {
        transitionHistory.append(record)

        if transitionHistory.count > maxHistorySize {
            transitionHistory.removeFirst(transitionHistory.count - maxHistorySize)
        }
        onDebugEvent?(record.asDebugEvent(session: debugSessionLabel))
    }

    public func clearHistory() {
        transitionHistory.removeAll()
    }

    public func exportHistory() -> String {
        transitionHistory.map { record in
            let effects = record.sideEffects.isEmpty
                ? ""
                : " [effects: \(record.sideEffects.map { $0.shortName }.joined(separator: ", "))]"
            return "[\(record.timestamp)] \(record.fromState) --[\(record.event.shortName)]--> \(record.toState)\(effects)"
        }.joined(separator: "\n")
    }
}

// MARK: - Transition Record

public struct TransitionRecord: Identifiable, Sendable {
    public let id = UUID()
    public let timestamp: Date
    public let fromState: VoiceConversationState
    public let toState: VoiceConversationState
    public let event: VoiceConversationEvent
    public let sideEffects: [VoiceSideEffect]

    public init(
        timestamp: Date,
        fromState: VoiceConversationState,
        toState: VoiceConversationState,
        event: VoiceConversationEvent,
        sideEffects: [VoiceSideEffect]
    ) {
        self.timestamp = timestamp
        self.fromState = fromState
        self.toState = toState
        self.event = event
        self.sideEffects = sideEffects
    }
}

extension TransitionRecord: CustomStringConvertible {
    public var description: String {
        "\(fromState) --[\(event.shortName)]--> \(toState)"
    }
}

// MARK: - Conversion to FSMDebugEvent

extension TransitionRecord {
    func asDebugEvent(session: String?) -> FSMDebugEvent {
        FSMDebugEvent(
            timestamp: timestamp,
            fsm: "voice",
            kind: "transition",
            fromState: String(describing: fromState),
            event: event.shortName,
            toState: String(describing: toState),
            effects: sideEffects.map(\.shortName),
            session: session
        )
    }
}

extension IgnoredEventRecord {
    func asDebugEvent(session: String?) -> FSMDebugEvent {
        FSMDebugEvent(
            timestamp: timestamp,
            fsm: "voice",
            kind: "ignored",
            fromState: String(describing: state),
            event: event.shortName,
            session: session
        )
    }
}

// MARK: - Ignored Event Record

public struct IgnoredEventRecord: Identifiable, Sendable {
    public let id = UUID()
    public let timestamp: Date
    public let state: VoiceConversationState
    public let event: VoiceConversationEvent

    public init(
        timestamp: Date,
        state: VoiceConversationState,
        event: VoiceConversationEvent
    ) {
        self.timestamp = timestamp
        self.state = state
        self.event = event
    }
}

extension IgnoredEventRecord: CustomStringConvertible {
    public var description: String {
        "[\(state)] \(event.shortName)"
    }
}

// MARK: - Convenience Extensions

extension VoiceConversationController {

    public func activate() {
        send(.userActivatedVoice)
    }

    public func deactivate() {
        send(.userDeactivatedVoice)
    }

    public func toggleMute() {
        send(.userToggledMute)
    }

    public func skipTTS() {
        send(.userSkippedTTS)
    }

    public func cancel() {
        send(.userCancelled)
    }
}

extension SessionSnapshot {
    var hasVoicePermission: Bool {
        isWaitingPermission && !pendingRequestRouting.isHeldForKoe
    }

    /// Whether voice may still answer the permission `requestId`.
    func waitsForVoice(on requestId: String) -> Bool {
        hasVoicePermission && pendingPermissionRequestId == requestId
    }
}
