// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Debug card of a state machine in the debug panel: current state, context,
// last transition, and a popover with the transition history and the ignored
// events. One view for the voice and audio route FSMs.

import SwiftUI

// MARK: - Source

/// What `FSMDebugView` reads from a state machine controller.
@MainActor
protocol FSMDebugSource: AnyObject {
    var debugStateName: String { get }
    var debugStateColor: Color { get }
    /// Title of the context block ("Context", or "Voice" for the voice FSM).
    var debugContextTitle: String { get }
    var debugContextRows: [FSMDebugContextRow] { get }
    /// Lines of the clipboard dump after the state line.
    var debugDumpDetails: [String] { get }
    var debugTransitionCount: Int { get }
    var debugTransitions: [FSMDebugTransition] { get }
    var debugIgnoredEvents: [FSMDebugIgnoredEvent] { get }
    var debugEffectsStyle: FSMDebugEffectsStyle { get }

    func exportHistory() -> String
    func exportIgnoredEvents() -> String
    func clearHistory()
    func clearIgnoredEvents()
}

struct FSMDebugTransition: Identifiable {
    let id: UUID
    let timestamp: Date
    let fromState: String
    let toState: String
    let event: String
    let effects: [String]
}

struct FSMDebugIgnoredEvent {
    let timestamp: Date
    let state: String
    let event: String
}

enum FSMDebugContextRow {
    /// A dot that is lit when the flag is on.
    case flag(String, Bool)
    case value(String, String)
}

/// How the history popover shows a transition's side effects.
enum FSMDebugEffectsStyle {
    /// "[n effects]" next to the event.
    case count
    /// "fx: a, b" on its own line.
    case list
}

/// Indicator at the right of the card's title.
enum FSMDebugBadge {
    /// Green dot and green text.
    case on(String)
    /// Grey dot and secondary text.
    case off(String)
    /// Secondary text alone.
    case label(String)
}

// MARK: - Card

struct FSMDebugView: View {
    let title: String
    let badge: FSMDebugBadge
    /// Border colour while the FSM is active; nil draws the neutral border.
    let highlight: Color?
    let source: (any FSMDebugSource)?
    /// Shown instead of the content when there is no controller.
    var emptyText: String = ""

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text(title)
                    .font(.caption.bold())

                Spacer()

                badgeView
            }

            Divider().opacity(0.5)

            if let source {
                FSMDebugContentView(title: title, source: source)
            } else {
                Text(emptyText)
                    .font(.caption2)
                    .foregroundColor(.secondary)
                    .frame(maxWidth: .infinity, alignment: .center)
                    .padding(.vertical, 20)
            }
        }
        .padding(14)
        .background {
            RoundedRectangle(cornerRadius: 12)
                .fill(.ultraThinMaterial)
                .shadow(color: .black.opacity(0.15), radius: 8, x: 0, y: 4)
        }
        .overlay {
            RoundedRectangle(cornerRadius: 12)
                .strokeBorder(highlight.map { $0.opacity(0.3) } ?? Color.white.opacity(0.2), lineWidth: 1)
        }
        .frame(width: 220)
    }

    @ViewBuilder
    private var badgeView: some View {
        switch badge {
        case .on(let text), .off(let text):
            let isOn: Bool = if case .on = badge { true } else { false }
            HStack(spacing: 4) {
                Circle()
                    .fill(isOn ? Color.green : Color.gray)
                    .frame(width: 8, height: 8)
                Text(text)
                    .font(.system(.caption2, design: .monospaced))
                    .foregroundColor(isOn ? .green : .secondary)
            }
        case .label(let text):
            Text(text)
                .font(.system(.caption2, design: .monospaced))
                .foregroundColor(.secondary)
        }
    }
}

// MARK: - Cards of the FSMs

extension FSMDebugView {
    static func voice(adapter: VoiceServicesAdapter, sessionId: UUID?) -> FSMDebugView {
        let controller = sessionId.flatMap { adapter.controller(for: $0) }
        let isActive = controller?.state.isActive == true
        return FSMDebugView(
            title: "Voice FSM",
            badge: controller == nil ? .label("NO SESSION") : (isActive ? .on("ON") : .off("OFF")),
            highlight: isActive ? .green : nil,
            source: controller,
            emptyText: "No voice controller"
        )
    }

    /// The audio route controller is global (it lives in SharedAudioCapture),
    /// not one per session.
    static func audioRoute(controller: AudioRouteController) -> FSMDebugView {
        FSMDebugView(
            title: "Audio Route FSM",
            badge: controller.state.isActive ? .on("ACTIVE") : .label("IDLE"),
            highlight: controller.state.isActive ? .teal : nil,
            source: controller
        )
    }
}

// MARK: - Content

/// Reads the source inside its own body so the card follows the
/// controller's @Observable state.
private struct FSMDebugContentView: View {
    let title: String
    let source: any FSMDebugSource
    @State private var showHistory = false
    @State private var showIgnored = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                Circle()
                    .fill(source.debugStateColor)
                    .frame(width: 10, height: 10)
                Text(source.debugStateName)
                    .font(.system(.caption, design: .monospaced).bold())

                Spacer()

                Button(action: { copyDumpToClipboard() }) {
                    Image(systemName: "doc.on.clipboard")
                        .font(.caption)
                }
                .buttonStyle(.plain)
                .foregroundColor(.secondary)
                #if os(macOS)
                .help(L10n.debugCopyFsmDump(name: title))
                #endif
            }

            Divider().opacity(0.5)

            Text(source.debugContextTitle)
                .font(.caption2.bold())
                .foregroundColor(.secondary)

            VStack(alignment: .leading, spacing: 4) {
                ForEach(Array(source.debugContextRows.enumerated()), id: \.offset) { _, row in
                    contextRow(row)
                }
            }

            if let last = source.debugTransitions.last {
                Divider().opacity(0.5)
                VStack(alignment: .leading, spacing: 4) {
                    Text(L10n.debugLastTransition)
                        .font(.caption2)
                        .foregroundColor(.secondary)
                    Text("\(last.fromState) -> \(last.toState)")
                        .font(.system(.caption2, design: .monospaced))
                    Text("on: \(last.event)")
                        .font(.system(.caption2, design: .monospaced))
                        .foregroundColor(.orange)
                }
            }

            HStack {
                Text(L10n.debugTransitionCount(count: source.debugTransitionCount))
                    .font(.caption2)
                    .foregroundColor(.secondary)

                if !source.debugIgnoredEvents.isEmpty {
                    HStack(spacing: 2) {
                        Image(systemName: "exclamationmark.triangle.fill")
                            .font(.caption2)
                            .foregroundColor(.orange)
                        Text("\(source.debugIgnoredEvents.count)")
                            .font(.caption2)
                            .foregroundColor(.orange)
                    }
                    #if os(macOS)
                    .help(L10n.debugIgnoredEventsHelp)
                    #endif
                }

                Spacer()

                Button(action: { showHistory.toggle() }) {
                    Image(systemName: "list.bullet")
                        .font(.caption)
                }
                .buttonStyle(.plain)
                .foregroundColor(.secondary)
                .popover(isPresented: $showHistory) {
                    historyPopover
                }
            }
        }
    }

    @ViewBuilder
    private func contextRow(_ row: FSMDebugContextRow) -> some View {
        switch row {
        case .flag(let name, let active):
            HStack(spacing: 6) {
                Circle()
                    .fill(active ? Color.green : Color.gray.opacity(0.3))
                    .frame(width: 6, height: 6)
                Text(name)
                    .font(.system(.caption2, design: .monospaced))
                    .foregroundColor(active ? .primary : .secondary)
            }
        case .value(let name, let value):
            HStack(spacing: 6) {
                Text(name + ":")
                    .font(.system(.caption2, design: .monospaced))
                    .foregroundColor(.secondary)
                Text(value)
                    .font(.system(.caption2, design: .monospaced))
                    .foregroundColor(.primary)
                    .lineLimit(1)
            }
        }
    }

    // MARK: Dump to clipboard

    private static let timeFormatter: DateFormatter = {
        let f = DateFormatter()
        f.dateFormat = "HH:mm:ss.SSS"
        return f
    }()

    private func copyDumpToClipboard() {
        let fmt = Self.timeFormatter
        var lines = ["## \(title)", "State: \(source.debugStateName)"]
        lines.append(contentsOf: source.debugDumpDetails)

        let transitions = source.debugTransitions
        if !transitions.isEmpty {
            lines.append("")
            lines.append("### Transitions (\(transitions.count))")
            for record in transitions {
                var line = "[\(fmt.string(from: record.timestamp))] \(record.fromState) --[\(record.event)]--> \(record.toState)"
                if !record.effects.isEmpty {
                    line += " [fx: \(record.effects.joined(separator: ", "))]"
                }
                lines.append(line)
            }
        }

        let ignored = source.debugIgnoredEvents
        if !ignored.isEmpty {
            lines.append("")
            lines.append("### Ignored (\(ignored.count))")
            for record in ignored {
                lines.append("[\(fmt.string(from: record.timestamp))] [\(record.state)] \(record.event)")
            }
        }

        copyString(lines.joined(separator: "\n"))
    }

    private func copyString(_ text: String) {
        #if os(macOS)
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
        #else
        UIPasteboard.general.string = text
        #endif
    }

    // MARK: History popover

    @ViewBuilder
    private var historyPopover: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Button(action: { showIgnored = false }) {
                    Text(L10n.debugTransitions)
                        .font(.caption.bold())
                        .foregroundColor(showIgnored ? .secondary : .primary)
                }
                .buttonStyle(.plain)

                Button(action: { showIgnored = true }) {
                    HStack(spacing: 4) {
                        Text(L10n.debugIgnored)
                            .font(.caption.bold())
                        if !source.debugIgnoredEvents.isEmpty {
                            Text("(\(source.debugIgnoredEvents.count))")
                                .font(.caption2)
                                .foregroundColor(.orange)
                        }
                    }
                    .foregroundColor(showIgnored ? .primary : .secondary)
                }
                .buttonStyle(.plain)

                Spacer()

                Button(L10n.copyMessage) {
                    copyString(showIgnored ? source.exportIgnoredEvents() : source.exportHistory())
                }
                .font(.caption)
                .buttonStyle(.plain)
                .foregroundColor(.blue)
                Button(L10n.clearShort) {
                    if showIgnored {
                        source.clearIgnoredEvents()
                    } else {
                        source.clearHistory()
                    }
                }
                .font(.caption)
                .buttonStyle(.plain)
                .foregroundColor(.red)
            }

            Divider()

            if showIgnored {
                ignoredEventsView
            } else {
                transitionsView
            }
        }
        .padding()
        .frame(width: 300)
    }

    @ViewBuilder
    private var transitionsView: some View {
        let style = source.debugEffectsStyle
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 4) {
                ForEach(source.debugTransitions.suffix(20).reversed()) { record in
                    VStack(alignment: .leading, spacing: 2) {
                        Text("\(record.fromState) -> \(record.toState)")
                            .font(.system(.caption2, design: .monospaced))
                        HStack {
                            Text(record.event)
                                .font(.system(.caption2, design: .monospaced))
                                .foregroundColor(.orange)
                            if style == .count && !record.effects.isEmpty {
                                Text("[\(record.effects.count) effects]")
                                    .font(.system(.caption2, design: .monospaced))
                                    .foregroundColor(.secondary)
                            }
                        }
                        if style == .list && !record.effects.isEmpty {
                            Text("fx: " + record.effects.joined(separator: ", "))
                                .font(.system(size: 9, design: .monospaced))
                                .foregroundColor(.secondary)
                        }
                    }
                    .padding(.vertical, 2)
                    Divider().opacity(0.3)
                }
            }
        }
        .frame(maxHeight: 300)
    }

    @ViewBuilder
    private var ignoredEventsView: some View {
        if source.debugIgnoredEvents.isEmpty {
            Text(L10n.debugNoIgnoredEvents)
                .font(.caption2)
                .foregroundColor(.secondary)
                .frame(maxWidth: .infinity, alignment: .center)
                .padding(.vertical, 20)
        } else {
            let grouped = groupedIgnoredEvents
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 4) {
                    ForEach(grouped, id: \.key) { entry in
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text("[\(entry.state)]")
                                    .font(.system(.caption2, design: .monospaced))
                                    .foregroundColor(.secondary)
                                Text(entry.event)
                                    .font(.system(.caption2, design: .monospaced))
                                    .foregroundColor(.orange)
                            }
                            Spacer()
                            Text("x\(entry.count)")
                                .font(.system(.caption, design: .monospaced).bold())
                                .foregroundColor(entry.count > 5 ? .red : .orange)
                        }
                        .padding(.vertical, 2)
                        Divider().opacity(0.3)
                    }
                }
            }
            .frame(maxHeight: 300)
        }
    }

    private var groupedIgnoredEvents: [(key: String, state: String, event: String, count: Int)] {
        var counts: [String: (state: String, event: String, count: Int)] = [:]
        for record in source.debugIgnoredEvents {
            let key = "\(record.state)|\(record.event)"
            if let existing = counts[key] {
                counts[key] = (existing.state, existing.event, existing.count + 1)
            } else {
                counts[key] = (record.state, record.event, 1)
            }
        }
        return counts.map { (key: $0.key, state: $0.value.state, event: $0.value.event, count: $0.value.count) }
            .sorted { $0.count > $1.count }
    }
}

// MARK: - Conformances

extension VoiceConversationController: FSMDebugSource {
    var debugStateName: String { state.rawValue }

    var debugStateColor: Color {
        switch state {
        case .inactive: return .gray
        case .initializing: return .orange
        case .listeningReady: return .green
        case .capturing: return .blue
        case .transcribing: return .purple
        case .waitingForAgent: return .orange
        case .speaking: return .cyan
        case .awaitingPermission: return .yellow
        case .error: return .red
        }
    }

    var debugContextTitle: String { "Voice" }

    var debugContextRows: [FSMDebugContextRow] {
        [
            .flag("VAD", isVADListening),
            .flag("TTS", state == .speaking),
            .flag("Mic Muted", appState?.isMicMuted ?? false),
            .flag("Spk Muted", appState?.isSpeakerMuted ?? false),
        ]
    }

    var debugDumpDetails: [String] {
        [
            "VAD: \(isVADListening)",
            "MicMuted: \(appState?.isMicMuted ?? false)",
            "SpkMuted: \(appState?.isSpeakerMuted ?? false)",
        ]
    }

    private var isVADListening: Bool { state.isVADActive && !state.isVADPaused }

    var debugTransitionCount: Int { context.transitionCount }

    var debugTransitions: [FSMDebugTransition] {
        transitionHistory.map {
            FSMDebugTransition(
                id: $0.id, timestamp: $0.timestamp,
                fromState: $0.fromState.rawValue, toState: $0.toState.rawValue,
                event: $0.event.shortName, effects: $0.sideEffects.map(\.shortName)
            )
        }
    }

    var debugIgnoredEvents: [FSMDebugIgnoredEvent] {
        ignoredEvents.map { FSMDebugIgnoredEvent(timestamp: $0.timestamp, state: $0.state.rawValue, event: $0.event.shortName) }
    }

    var debugEffectsStyle: FSMDebugEffectsStyle { .count }
}

extension AudioRouteController: FSMDebugSource {
    var debugStateName: String { state.description }

    var debugStateColor: Color {
        switch state {
        case .idle: return .gray
        case .starting: return .orange
        case .capturing: return .green
        case .restarting: return .yellow
        case .suspended: return .purple
        case .settlingRouteLoss: return .orange
        case .failed: return .red
        }
    }

    var debugContextTitle: String { "Context" }

    var debugContextRows: [FSMDebugContextRow] {
        var rows: [FSMDebugContextRow] = [
            .value("Input", currentInputDeviceName ?? "—"),
            .value("Origin", context.startOrigin.rawValue),
        ]
        if context.retryCount > 0 {
            rows.append(.value("Retries", "\(context.retryCount)"))
        }
        if context.isInReclaimCooldown(now: Date()) {
            rows.append(.value("BT cooldown", "active"))
        }
        if !context.knownBluetoothInputUIDs.isEmpty {
            rows.append(.value("BT known", "\(context.knownBluetoothInputUIDs.count)"))
        }
        if context.pendingReadyTone {
            rows.append(.value("ReadyTone", "pending"))
        }
        if context.resumeOnForeground {
            rows.append(.value("Resume", "on foreground"))
        }
        if !activeTimerKinds.isEmpty {
            rows.append(.value("Timers", activeTimerKinds.sorted().joined(separator: ", ")))
        }
        return rows
    }

    var debugDumpDetails: [String] {
        var lines: [String] = []
        if let dev = currentInputDeviceName {
            lines.append("Input: \(dev)")
        }
        lines.append("Origin: \(context.startOrigin.rawValue)")
        if context.isInReclaimCooldown(now: Date()) {
            lines.append("BTCooldown: active")
        }
        if !activeTimerKinds.isEmpty {
            lines.append("Timers: \(activeTimerKinds.sorted().joined(separator: ", "))")
        }
        return lines
    }

    var debugTransitionCount: Int { transitionHistory.count }

    var debugTransitions: [FSMDebugTransition] {
        transitionHistory.map {
            FSMDebugTransition(
                id: $0.id, timestamp: $0.timestamp,
                fromState: $0.fromState.description, toState: $0.toState.description,
                event: $0.event.shortName, effects: $0.effects.map(\.shortName)
            )
        }
    }

    var debugIgnoredEvents: [FSMDebugIgnoredEvent] {
        ignoredEvents.map { FSMDebugIgnoredEvent(timestamp: $0.timestamp, state: $0.state.description, event: $0.event.shortName) }
    }

    var debugEffectsStyle: FSMDebugEffectsStyle { .list }
}
