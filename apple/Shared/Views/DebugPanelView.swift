// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Unified debug side panel that shows the state of the FSMs and raw events. Activated with the
// ladybug easter egg (5 taps in 3s).

import SwiftUI

struct DebugPanelView: View {
    let voiceAdapter: VoiceServicesAdapter?
    let sessionId: UUID?
    /// The audio route's state machine: one for the app, not one per session.
    let audioController: AudioRouteController?
    /// Collects the FSM transitions of every connected device; only the Mac gives one.
    var aggregator: FSMDebugAggregator? = nil
    var onClose: () -> Void

    // Bug report capture
    @State private var isCapturing = false
    @State private var captureStartDate: Date?
    @State private var reportURL: URL?
    @State private var showingReport = false
    @State private var reportCopied = false

    #if os(iOS)
    /// Live preview of the overlay without recording a take, to adjust how it looks.
    @State private var showingOverlayPreview = false
    #if os(iOS)
    /// Mirror of the overlay's performance HUD switch. The real value is
    /// `ContentOverlayCompositor.debugHUDEnabled`, a main-actor static that a property initializer
    /// cannot read, so onAppear and onChange keep them in step.
    @State private var overlayHUDEnabled = false
    #endif
    #endif

    var body: some View {
        VStack(spacing: 0) {
            header
            Divider()
            scrollContent
            Divider()
            captureSection
        }
        .frame(width: 250)
        #if os(macOS)
        .background(Color(NSColor.controlBackgroundColor))
        #else
        .background(Color(.tertiarySystemBackground))
        #endif
        // Opening this panel turns the capture on: the other devices send their FSM transitions for as
        // long as it stays open.
        .onAppear { aggregator?.panelDidAppear() }
        .onDisappear { aggregator?.panelDidDisappear() }
        #if os(iOS)
        .fullScreenCover(isPresented: $showingOverlayPreview) {
            if let sessionId {
                OverlayLivePreviewView(sessionId: sessionId) { showingOverlayPreview = false }
            }
        }
        #endif
    }

    // MARK: - Header

    private var header: some View {
        HStack(spacing: 8) {
            Image(systemName: "ladybug.fill")
                .foregroundColor(.orange)
                .font(.system(size: 14))
            Text(L10n.debugPanelTitle)
                .font(.subheadline.bold())
            Spacer()
            Button(action: onClose) {
                Image(systemName: "xmark.circle.fill")
                    .foregroundColor(.secondary)
                    .font(.system(size: 16))
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
    }

    // MARK: - Scroll Content

    private var scrollContent: some View {
        ScrollView {
            VStack(spacing: 12) {
                if let voiceAdapter = voiceAdapter {
                    FSMDebugView.voice(adapter: voiceAdapter, sessionId: sessionId)
                }
                if let audioController = audioController {
                    FSMDebugView.audioRoute(controller: audioController)
                }
                if let aggregator {
                    FSMDebugAggregatorSection(aggregator: aggregator)
                }
                #if os(macOS)
                #if DEBUG
                HealthSectionView()
                #endif
                #elseif os(iOS)
                if sessionId != nil {
                    Button(L10n.contentOverlayPreviewButton) {
                        showingOverlayPreview = true
                    }
                    .font(.caption)
                    .padding(.top, 4)
                }
                Toggle(L10n.contentOverlayDebugHud, isOn: $overlayHUDEnabled)
                    .font(.caption)
                    .padding(.top, 4)
                    .onAppear { overlayHUDEnabled = ContentOverlayCompositor.debugHUDEnabled }
                    .onChange(of: overlayHUDEnabled) { _, enabled in
                        ContentOverlayCompositor.debugHUDEnabled = enabled
                    }
                #endif
            }
            .padding(8)
        }
    }

    // MARK: - Capture Section (inline, no modal)

    @ViewBuilder
    private var captureSection: some View {
        if showingReport {
            // Report ready - inline summary + actions
            reportInlineView
        } else if isCapturing {
            // Capturing
            HStack(spacing: 8) {
                HStack(spacing: 4) {
                    Circle()
                        .fill(Color.red)
                        .frame(width: 8, height: 8)
                    Text(L10n.debugRecording)
                        .font(.system(.caption2, design: .monospaced))
                        .foregroundColor(.red)
                }

                Spacer()

                Button(action: stopAndShare) {
                    HStack(spacing: 4) {
                        Image(systemName: "stop.circle.fill")
                            .font(.system(size: 12))
                        Text(L10n.debugStopAndShare)
                            .font(.caption)
                    }
                }
                .buttonStyle(.borderedProminent)
                .tint(.red)
                .controlSize(.small)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
        } else {
            // Idle
            HStack {
                Spacer()
                Button(action: startCapture) {
                    HStack(spacing: 4) {
                        Image(systemName: "record.circle")
                            .font(.system(size: 12))
                        Text(L10n.debugStartCapture)
                            .font(.caption)
                    }
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
        }
    }

    // MARK: - Inline Report View

    private var reportInlineView: some View {
        VStack(alignment: .leading, spacing: 8) {
            // Summary header
            HStack(spacing: 6) {
                Image(systemName: "doc.text")
                    .foregroundColor(.orange)
                    .font(.system(size: 12))
                Text(L10n.debugBugReport)
                    .font(.caption.bold())
                Spacer()
                Button(action: dismissReport) {
                    Image(systemName: "xmark")
                        .font(.system(size: 10))
                        .foregroundColor(.secondary)
                }
                .buttonStyle(.plain)
            }

            // Stats
            VStack(alignment: .leading, spacing: 3) {
                if let startDate = captureStartDate {
                    let duration = Int(Date().timeIntervalSince(startDate))
                    Text("\(L10n.debugDuration): \(duration)s")
                        .font(.system(.caption2, design: .monospaced))
                        .foregroundColor(.secondary)
                }
                reportSummary
            }

            // Action buttons
            HStack(spacing: 8) {
                Button(action: copyReportToClipboard) {
                    HStack(spacing: 4) {
                        Image(systemName: reportCopied ? "checkmark" : "doc.on.clipboard")
                            .font(.system(size: 11))
                        Text(reportCopied ? L10n.debugCopied : L10n.debugCopyReport)
                            .font(.caption)
                    }
                }
                .buttonStyle(.bordered)
                .controlSize(.small)

                if let url = reportURL {
                    ShareLink(item: url) {
                        HStack(spacing: 4) {
                            Image(systemName: "square.and.arrow.up")
                                .font(.system(size: 11))
                            Text(L10n.debugShareReport)
                                .font(.caption)
                        }
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.small)
                }
            }
        }
        .padding(10)
    }

    @ViewBuilder
    private var reportSummary: some View {
        VStack(alignment: .leading, spacing: 2) {
            if let id = sessionId {
                if let adapter = voiceAdapter {
                    let ctrl = adapter.controller(for: id)
                    let count = captureStartDate.map { start in
                        ctrl.transitionHistory.filter { $0.timestamp >= start }.count
                    } ?? ctrl.transitionHistory.count
                    Text(L10n.debugVoiceFsmTransitions(count: count))
                        .font(.system(.caption2, design: .monospaced))
                        .foregroundColor(.secondary)
                }
            }
            if let audio = audioController {
                let count = captureStartDate.map { start in
                    audio.transitionHistory.filter { $0.timestamp >= start }.count
                } ?? audio.transitionHistory.count
                Text(L10n.debugAudioRouteFsmTransitions(count: count))
                    .font(.system(.caption2, design: .monospaced))
                    .foregroundColor(.secondary)
            }
        }
    }

    // MARK: - Capture Actions

    private func startCapture() {
        captureStartDate = Date()
        isCapturing = true
        showingReport = false
        reportCopied = false
    }

    private func stopAndShare() {
        isCapturing = false
        let report = generateReport()
        if let url = saveReportToFile(report) {
            reportURL = url
            showingReport = true
        }
    }

    private func dismissReport() {
        showingReport = false
        reportURL = nil
        reportCopied = false
    }

    private func copyReportToClipboard() {
        guard let url = reportURL,
              let text = try? String(contentsOf: url, encoding: .utf8) else { return }
        #if os(macOS)
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
        #else
        UIPasteboard.general.string = text
        #endif
        reportCopied = true
    }

    // MARK: - Report Generation

    private func generateReport() -> String {
        let fmt = DateFormatter()
        fmt.dateFormat = "yyyy-MM-dd HH:mm:ss.SSS"
        let timeFmt = DateFormatter()
        timeFmt.dateFormat = "HH:mm:ss.SSS"

        let captureStart = captureStartDate ?? Date()
        let now = Date()
        let duration = Int(now.timeIntervalSince(captureStart))

        var lines: [String] = []
        lines.append("# KoeCode Bug Report")
        lines.append("Generated: \(fmt.string(from: now))")
        lines.append("Capture duration: \(duration)s")
        lines.append("")

        // Current state snapshot
        lines.append("## Current State")
        if let adapter = voiceAdapter, let id = sessionId {
            let ctrl = adapter.controller(for: id)
            let micLabel = (ctrl.appState?.isMicMuted ?? false) ? "muted" : "on"
            let speakerLabel = (ctrl.appState?.isSpeakerMuted ?? false) ? "muted" : "on"
            lines.append("Voice FSM: \(ctrl.state.rawValue) | mic: \(micLabel) | speaker: \(speakerLabel)")
        }
        if let audio = audioController {
            var s = "Audio Route FSM: \(audio.state.description) | origin: \(audio.context.startOrigin.rawValue)"
            if let dev = audio.currentInputDeviceName { s += " | input: \(dev)" }
            if audio.context.isInReclaimCooldown(now: now) { s += " | BTcooldown" }
            if !audio.activeTimerKinds.isEmpty { s += " | timers: \(audio.activeTimerKinds.sorted().joined(separator: ","))" }
            lines.append(s)
        }
        lines.append("")

        // Build unified timeline
        var timeline: [(timestamp: Date, line: String)] = []

        if let adapter = voiceAdapter, let id = sessionId {
            let ctrl = adapter.controller(for: id)
            // Transitions
            for record in ctrl.transitionHistory where record.timestamp >= captureStart {
                var line = "[VOICE] \(record.fromState.rawValue) → \(record.toState.rawValue) [\(record.event.shortName)]"
                if !record.sideEffects.isEmpty {
                    line += " fx: \(record.sideEffects.map { $0.shortName }.joined(separator: ", "))"
                }
                timeline.append((record.timestamp, line))
            }
            // Ignored events
            for record in ctrl.ignoredEvents where record.timestamp >= captureStart {
                timeline.append((record.timestamp, "[VOICE:ignored] [\(record.state.rawValue)] \(record.event.shortName)"))
            }
        }

        if let audio = audioController {
            for record in audio.transitionHistory where record.timestamp >= captureStart {
                var line = "[AUDIO] \(record.fromState.description) → \(record.toState.description) [\(record.event.shortName)]"
                if !record.effects.isEmpty {
                    line += " fx: \(record.effects.map { $0.shortName }.joined(separator: ", "))"
                }
                timeline.append((record.timestamp, line))
            }
            for record in audio.ignoredEvents where record.timestamp >= captureStart {
                timeline.append((record.timestamp, "[AUDIO:ignored] [\(record.state.description)] \(record.event.shortName)"))
            }
        }

        timeline.sort { $0.timestamp < $1.timestamp }

        lines.append("## Timeline (\(timeline.count) events)")
        for entry in timeline {
            lines.append("[\(timeFmt.string(from: entry.timestamp))] \(entry.line)")
        }
        lines.append("")

        return lines.joined(separator: "\n")
    }

    private func saveReportToFile(_ report: String) -> URL? {
        let dateFormatter = DateFormatter()
        dateFormatter.dateFormat = "yyyyMMdd-HHmmss"
        let dateStr = dateFormatter.string(from: Date())
        let fileName = "KoeCode-BugReport-\(dateStr).txt"
        let url = FileManager.default.temporaryDirectory.appendingPathComponent(fileName)
        do {
            try report.write(to: url, atomically: true, encoding: .utf8)
            return url
        } catch {
            return nil
        }
    }
}

// MARK: - FSM capture of every device

/// The Mac's section of the panel: whether the capture is on, and the FSM transitions of every
/// device, labelled by origin.
private struct FSMDebugAggregatorSection: View {
    var aggregator: FSMDebugAggregator
    @State private var showEvents = false

    private static let timeFormatter: DateFormatter = {
        let f = DateFormatter()
        f.dateFormat = "HH:mm:ss.SSS"
        return f
    }()

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text(L10n.debugFsmCapture)
                    .font(.caption.bold())
                Spacer()
                // The capture lives while the panel is open, so this only shows it. The devices may take
                // a moment to join.
                HStack(spacing: 4) {
                    Circle()
                        .fill(aggregator.captureEnabled ? Color.green : Color.gray)
                        .frame(width: 8, height: 8)
                    Text(aggregator.captureEnabled ? "LIVE" : "OFF")
                        .font(.system(.caption2, design: .monospaced))
                        .foregroundColor(aggregator.captureEnabled ? .green : .secondary)
                }
            }

            Text(L10n.debugFsmCaptureDescription)
                .font(.caption2)
                .foregroundColor(.secondary)

            HStack {
                Text(L10n.debugEventCount(count: aggregator.events.count))
                    .font(.caption2)
                    .foregroundColor(.secondary)

                Spacer()

                Button(action: { copyString(aggregator.exportText()) }) {
                    Image(systemName: "doc.on.clipboard")
                        .font(.caption)
                }
                .buttonStyle(.plain)
                .foregroundColor(.secondary)
                #if os(macOS)
                .help(L10n.debugCopyAllEvents)
                #endif

                Button(action: { aggregator.clear() }) {
                    Image(systemName: "trash")
                        .font(.caption)
                }
                .buttonStyle(.plain)
                .foregroundColor(.secondary)
                #if os(macOS)
                .help(L10n.debugClearEvents)
                #endif

                Button(action: { showEvents.toggle() }) {
                    Image(systemName: "list.bullet")
                        .font(.caption)
                }
                .buttonStyle(.plain)
                .foregroundColor(.secondary)
                .popover(isPresented: $showEvents) {
                    eventsPopover
                }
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
                .strokeBorder(aggregator.captureEnabled ? Color.orange.opacity(0.4) : Color.white.opacity(0.2), lineWidth: 1)
        }
        .frame(width: 220)
    }

    @ViewBuilder
    private var eventsPopover: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(L10n.debugFsmEvents(count: aggregator.events.count))
                .font(.caption.bold())

            Divider()

            if aggregator.events.isEmpty {
                Text(L10n.debugNoFsmEvents)
                    .font(.caption2)
                    .foregroundColor(.secondary)
                    .frame(maxWidth: .infinity, alignment: .center)
                    .padding(.vertical, 20)
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 4) {
                        ForEach(aggregator.events.suffix(100).reversed()) { event in
                            VStack(alignment: .leading, spacing: 2) {
                                HStack(spacing: 4) {
                                    Text(Self.timeFormatter.string(from: event.timestamp))
                                        .font(.system(size: 9, design: .monospaced))
                                        .foregroundColor(.secondary)
                                    Text(event.deviceName)
                                        .font(.system(size: 9, design: .monospaced).bold())
                                        .foregroundColor(.teal)
                                    Text(event.fsm + (event.session.map { ":\($0)" } ?? ""))
                                        .font(.system(size: 9, design: .monospaced))
                                        .foregroundColor(.purple)
                                }
                                if event.kind == "ignored" {
                                    Text("(\(event.fromState)) ignored: \(event.event)")
                                        .font(.system(.caption2, design: .monospaced))
                                        .foregroundColor(.orange)
                                } else {
                                    Text("\(event.fromState) -> \(event.toState)")
                                        .font(.system(.caption2, design: .monospaced))
                                    Text(event.event)
                                        .font(.system(.caption2, design: .monospaced))
                                        .foregroundColor(.orange)
                                    if !event.effects.isEmpty {
                                        Text("fx: " + event.effects.joined(separator: ", "))
                                            .font(.system(size: 9, design: .monospaced))
                                            .foregroundColor(.secondary)
                                    }
                                }
                                if let route = event.route {
                                    Text(route)
                                        .font(.system(size: 9, design: .monospaced))
                                        .foregroundColor(.secondary)
                                        .lineLimit(2)
                                }
                            }
                            .padding(.vertical, 2)
                            Divider().opacity(0.3)
                        }
                    }
                }
                .frame(maxHeight: 350)
            }
        }
        .padding()
        .frame(width: 340)
    }

    private func copyString(_ text: String) {
        #if os(macOS)
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
        #else
        UIPasteboard.general.string = text
        #endif
    }
}
