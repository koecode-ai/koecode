// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Distributed FSM debugging: a unified representation of a transition (or ignored event) of the
// AudioRouteFSM / VoiceFSM of any device. While its debug panel is open, the Mac collects its own in
// `FSMDebugAggregator`, tagged by device. KoeWire has no method to forward the iPhone's.

import Foundation

public struct FSMDebugEvent: Identifiable, Sendable {
    public let id = UUID()
    /// The device the event comes from, set by whoever collects it (`withDevice`).
    public let deviceName: String
    public let timestamp: Date
    /// "audio" (AudioRouteFSM), "voice" (VoiceFSM), or the name a view gives to `ViewDebugRelay`.
    public let fsm: String
    /// "transition" or "ignored" (an event with no transition in that state).
    public let kind: String
    public let fromState: String
    public let event: String
    /// Empty in ignored events.
    public let toState: String
    public let effects: [String]
    /// Prefix of the session's id. Only for the VoiceFSM, which has one instance per session.
    public let session: String?
    /// The audio route when the event happened: the current input and output and the devices
    /// available. Only for the AudioRouteFSM.
    public let route: String?

    public init(
        deviceName: String = "",
        timestamp: Date,
        fsm: String,
        kind: String,
        fromState: String,
        event: String,
        toState: String = "",
        effects: [String] = [],
        session: String? = nil,
        route: String? = nil
    ) {
        self.deviceName = deviceName
        self.timestamp = timestamp
        self.fsm = fsm
        self.kind = kind
        self.fromState = fromState
        self.event = event
        self.toState = toState
        self.effects = effects
        self.session = session
        self.route = route
    }

    /// A copy tagged with the device: the controllers emit their events without one.
    public func withDevice(_ name: String) -> FSMDebugEvent {
        FSMDebugEvent(
            deviceName: name,
            timestamp: timestamp,
            fsm: fsm,
            kind: kind,
            fromState: fromState,
            event: event,
            toState: toState,
            effects: effects,
            session: session,
            route: route
        )
    }
}

// MARK: - Relay for Views

/// Lets code outside the FSMs (the chat's scroll, the TTS queue) add events to the debug capture
/// without passing a dependency around. The Mac sets the sink while its debug panel is open;
/// without it, `emit` does nothing.
@MainActor
public enum ViewDebugRelay {
    public static var sink: ((FSMDebugEvent) -> Void)?

    /// The arguments are autoclosures so that hot paths do not format their strings when there is
    /// no sink.
    public static func emit(
        fsm: String,
        kind: String = "transition",
        from: @autoclosure () -> String,
        event: @autoclosure () -> String,
        to: @autoclosure () -> String = "",
        effects: @autoclosure () -> [String] = []
    ) {
        guard let sink else { return }
        sink(FSMDebugEvent(
            timestamp: Date(),
            fsm: fsm,
            kind: kind,
            fromState: from(),
            event: event(),
            toState: to(),
            effects: effects()
        ))
    }
}

// MARK: - Aggregator (on the Mac)

/// Buffer of FSM events. It captures only while a debug panel is open in the Mac; there is no
/// separate switch.
@MainActor
@Observable
public final class FSMDebugAggregator {
    public private(set) var events: [FSMDebugEvent] = []

    private let maxEvents = 2000

    /// The host connects or disconnects the local sinks here.
    @ObservationIgnored
    public var onCaptureChanged: ((Bool) -> Void)?

    public private(set) var captureEnabled = false {
        didSet {
            guard captureEnabled != oldValue else { return }
            onCaptureChanged?(captureEnabled)
        }
    }

    /// A count, so that the capture lasts until the last open panel closes.
    @ObservationIgnored
    private var visiblePanels = 0

    public func panelDidAppear() {
        visiblePanels += 1
        captureEnabled = visiblePanels > 0
    }

    public func panelDidDisappear() {
        visiblePanels = max(0, visiblePanels - 1)
        captureEnabled = visiblePanels > 0
    }

    public init() {}

    public func append(_ newEvents: [FSMDebugEvent]) {
        guard !newEvents.isEmpty else { return }
        events.append(contentsOf: newEvents)
        events.sort { $0.timestamp < $1.timestamp }
        if events.count > maxEvents {
            events.removeFirst(events.count - maxEvents)
        }
    }

    public func clear() {
        events.removeAll()
    }

    /// The events as plain text, for the panel's Copy button.
    public func exportText() -> String {
        let fmt = DateFormatter()
        fmt.dateFormat = "HH:mm:ss.SSS"
        return events.map { ev in
            var line = "[\(fmt.string(from: ev.timestamp))] [\(ev.deviceName)] [\(ev.fsm)\(ev.session.map { ":\($0)" } ?? "")]"
            if ev.kind == "ignored" {
                line += " (\(ev.fromState)) ignored: \(ev.event)"
            } else {
                line += " \(ev.fromState) --[\(ev.event)]--> \(ev.toState)"
                if !ev.effects.isEmpty {
                    line += " [fx: \(ev.effects.joined(separator: ", "))]"
                }
            }
            if let route = ev.route {
                line += " | \(route)"
            }
            return line
        }.joined(separator: "\n")
    }

}
