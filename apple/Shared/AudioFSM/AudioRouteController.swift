// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Controller for the audio route FSM: owns the state, context and timers, and delegates
// running the effects to SharedAudioCapture.
//
// TIMER INVARIANT: every armed timer is cancelled when the state changes. This single rule
// keeps a restart armed in one state from firing in another.

import Foundation
import OSLog

/// Runs the FSM's effects and turns its timers into events.
/// Implemented by SharedAudioCapture.
@MainActor
public protocol AudioRouteControllerDelegate: AnyObject {
    /// Run an effect. The timer, cooldown and snapshot effects do not arrive here.
    func audioRouteController(_ controller: AudioRouteController, execute effect: AudioRouteEffect)

    /// A timer fired. The delegate builds the event with its payload (settle has to read
    /// `availableInputs` at this moment) and returns it through `send(_:)`.
    func audioRouteController(_ controller: AudioRouteController, timerFired timer: AudioRouteTimer)

    /// UIDs of the Bluetooth inputs available now, for `.snapshotBluetoothInputs`.
    func audioRouteControllerBluetoothInputUIDs(_ controller: AudioRouteController) -> Set<String>
}

/// Controller of the audio route FSM.
@MainActor
@Observable
public final class AudioRouteController {

    // MARK: - State

    public private(set) var state: AudioRouteState = .idle
    public private(set) var context = AudioRouteContext()

    /// For the debug panel.
    public private(set) var transitionHistory: [AudioTransitionRecord] = []

    /// Events that produced no transition.
    public private(set) var ignoredEvents: [AudioIgnoredEventRecord] = []

    /// Name of the current input device, only for the debug panel. The executor updates it after each
    /// successful start; the FSM does not use it.
    public var currentInputDeviceName: String?

    @ObservationIgnored
    public weak var delegate: AudioRouteControllerDelegate?

    /// Logs every transition and ignored event.
    @ObservationIgnored
    public var debugMode = false

    /// Receives each transition and ignored event as an `FSMDebugEvent`. The Mac's host sets it only
    /// while the debug capture is active.
    @ObservationIgnored
    public var onDebugEvent: ((FSMDebugEvent) -> Void)?

    /// The current audio route (input, output and available devices), attached to each debug event.
    /// `SharedAudioCapture` provides it; it is read only when there is a sink.
    @ObservationIgnored
    public var debugRouteSnapshot: (() -> String?)?

    @ObservationIgnored
    public var maxHistorySize: Int = 100
    @ObservationIgnored
    public var maxIgnoredEventsSize: Int = 50

    /// Live timers, by kind: arming `.retry(2)` replaces `.retry(1)`.
    @ObservationIgnored
    private var pendingTimers: [String: Task<Void, Never>] = [:]

    /// Only for tests and diagnosis.
    public var activeTimerKinds: Set<String> { Set(pendingTimers.keys) }

    public init() {}

    // MARK: - Events

    /// Sends an event to the FSM.
    /// - Returns: true if there was a transition, false if the event was ignored.
    @discardableResult
    public func send(_ event: AudioRouteEvent) -> Bool {
        let oldState = state

        guard let result = AudioRouteTransitionTable.transition(
            from: state,
            on: event,
            context: context,
            now: Date()
        ) else {
            recordIgnoredEvent(state: oldState, event: event)
            if debugMode {
                Logger.audioCapture.debug("AudioRouteFSM: \(event.shortName, privacy: .public) ignored in \(String(describing: oldState), privacy: .public)")
            }
            return false
        }

        let newState = result.newState ?? oldState

        if newState != oldState {
            cancelAllTimers()
        }

        state = newState

        if let contextUpdate = result.contextUpdate {
            context = contextUpdate(context)
        }

        recordTransition(AudioTransitionRecord(
            timestamp: Date(),
            fromState: oldState,
            toState: newState,
            event: event,
            effects: result.effects
        ))

        if debugMode {
            Logger.audioCapture.debug("AudioRouteFSM: \(String(describing: oldState), privacy: .public) --[\(event.shortName, privacy: .public)]--> \(String(describing: newState), privacy: .public)")
            if !result.effects.isEmpty {
                let names = result.effects.map(\.shortName).joined(separator: ", ")
                Logger.audioCapture.debug("AudioRouteFSM: effects: \(names, privacy: .public)")
            }
        }

        for effect in result.effects {
            execute(effect)
        }

        return true
    }

    // MARK: - Internal Effects

    /// Resolves the timer, cooldown and snapshot effects here; the rest go to the delegate in the
    /// table's order.
    private func execute(_ effect: AudioRouteEffect) {
        switch effect {
        case .armTimer(let timer):
            armTimer(timer)

        case .armReclaimCooldown:
            context.reclaimCooldownUntil = Date().addingTimeInterval(AudioRouteTransitionTable.reclaimCooldownDuration)
            Logger.audioCapture.info("AudioRouteFSM: Bluetooth reclaim cooldown armed (\(Int(AudioRouteTransitionTable.reclaimCooldownDuration))s)")

        case .clearReclaimCooldown:
            context.reclaimCooldownUntil = nil

        case .snapshotBluetoothInputs:
            context.knownBluetoothInputUIDs = delegate?.audioRouteControllerBluetoothInputUIDs(self) ?? []

        default:
            delegate?.audioRouteController(self, execute: effect)
        }
    }

    // MARK: - Timers

    private func armTimer(_ timer: AudioRouteTimer) {
        let key = timer.kindKey
        pendingTimers[key]?.cancel()

        pendingTimers[key] = Task { [weak self] in
            try? await Task.sleep(for: .seconds(timer.delay))
            // A sleep that already ended does not throw: a timer cancelled
            // while its wake-up was queued must not fire.
            guard !Task.isCancelled, let self else { return }
            self.pendingTimers[key] = nil
            if self.debugMode {
                Logger.audioCapture.debug("AudioRouteFSM: timer fired: \(key, privacy: .public)")
            }
            self.delegate?.audioRouteController(self, timerFired: timer)
        }
    }

    private func cancelAllTimers() {
        guard !pendingTimers.isEmpty else { return }
        if debugMode {
            let keys = pendingTimers.keys.joined(separator: ", ")
            Logger.audioCapture.debug("AudioRouteFSM: cancelling timers: \(keys, privacy: .public)")
        }
        for task in pendingTimers.values {
            task.cancel()
        }
        pendingTimers.removeAll()
    }

    // MARK: - History (debugging)

    private func recordTransition(_ record: AudioTransitionRecord) {
        transitionHistory.append(record)
        if transitionHistory.count > maxHistorySize {
            transitionHistory.removeFirst()
        }
        if let onDebugEvent {
            onDebugEvent(record.asDebugEvent(route: debugRouteSnapshot?()))
        }
    }

    private func recordIgnoredEvent(state: AudioRouteState, event: AudioRouteEvent) {
        let record = AudioIgnoredEventRecord(timestamp: Date(), state: state, event: event)
        ignoredEvents.append(record)
        if ignoredEvents.count > maxIgnoredEventsSize {
            ignoredEvents.removeFirst()
        }
        if let onDebugEvent {
            onDebugEvent(record.asDebugEvent(route: debugRouteSnapshot?()))
        }
    }

    public func clearHistory() {
        transitionHistory.removeAll()
    }

    public func clearIgnoredEvents() {
        ignoredEvents.removeAll()
    }

    public func exportHistory() -> String {
        transitionHistory.map { record in
            "\(record.fromState) --[\(record.event.shortName)]--> \(record.toState)"
        }.joined(separator: "\n")
    }

    public func exportIgnoredEvents() -> String {
        let formatter = DateFormatter()
        formatter.dateFormat = "HH:mm:ss.SSS"
        return ignoredEvents.map { record in
            "[\(formatter.string(from: record.timestamp))] state=\(record.state) event=\(record.event.shortName)"
        }.joined(separator: "\n")
    }
}

// MARK: - History Records

public struct AudioTransitionRecord: Identifiable, Sendable {
    public let id = UUID()
    public let timestamp: Date
    public let fromState: AudioRouteState
    public let toState: AudioRouteState
    public let event: AudioRouteEvent
    public let effects: [AudioRouteEffect]
}

public struct AudioIgnoredEventRecord: Identifiable, Sendable {
    public let id = UUID()
    public let timestamp: Date
    public let state: AudioRouteState
    public let event: AudioRouteEvent
}

// MARK: - Conversion to FSMDebugEvent

extension AudioTransitionRecord {
    func asDebugEvent(route: String? = nil) -> FSMDebugEvent {
        FSMDebugEvent(
            timestamp: timestamp,
            fsm: "audio",
            kind: "transition",
            fromState: fromState.description,
            event: event.shortName,
            toState: toState.description,
            effects: effects.map(\.shortName),
            route: route
        )
    }
}

extension AudioIgnoredEventRecord {
    func asDebugEvent(route: String? = nil) -> FSMDebugEvent {
        FSMDebugEvent(
            timestamp: timestamp,
            fsm: "audio",
            kind: "ignored",
            fromState: state.description,
            event: event.shortName,
            route: route
        )
    }
}
