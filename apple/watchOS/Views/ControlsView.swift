// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Main button panel: skip TTS, cancel execution, mic and voice mode.
// Horizontal swipe: switches to the previous/next running session (no wrap-around), like the
// iPhone's swipe between sessions.

import SwiftUI
import WatchKit

struct ControlsView: View {
    @Environment(PhoneLink.self) private var phone
    @State private var showClearConfirm = false

    var body: some View {
        content
        .overlay(alignment: .topLeading) {
            if let state = phone.state, let session = phone.displayedSession {
                // On the left half of the time's row, which is free. The content starts right
                // under that row, so its global minY is the row's height; the offset places
                // the dots on it without changing the layout.
                GeometryReader { geo in
                    let rowHeight = geo.frame(in: .global).minY
                    // The time's text is not centered in the row: its center falls at about
                    // 85% of the height, measured on screenshots.
                    sessionDots(for: state, current: session)
                        .padding(.leading, 10)
                        .offset(y: -(rowHeight * 0.15 + sessionDotSize / 2))
                }
                .allowsHitTesting(false)
            }
        }
        .confirmationDialog(
            L10n.watchClearConfirm(name: clearTarget?.name ?? ""),
            isPresented: $showClearConfirm,
            titleVisibility: .visible
        ) {
            Button(L10n.clearContext, role: .destructive) {
                if let session = clearTarget {
                    phone.send(.clearSession, sessionId: session.id)
                }
            }
        }
    }

    private var content: some View {
        VStack(spacing: 6) {
            if let state = phone.state {
                // The spare room goes on top, so the chip stays next to the buttons.
                Spacer(minLength: 2)
                header(for: state)
                buttons(for: state)
            }
        }
        .padding(.horizontal, 4)
        .contentShape(Rectangle())
        .gesture(sessionSwipe)
    }

    private var clearTarget: WatchSessionInfo? {
        phone.displayedSession
    }

    // MARK: - Swipe between sessions

    private var sessionSwipe: some Gesture {
        DragGesture(minimumDistance: 20)
            .onEnded { value in
                // Only clearly horizontal swipes; vertical ones page the TabView.
                guard abs(value.translation.width) > abs(value.translation.height) else { return }
                switchSession(value.translation.width < 0 ? 1 : -1)
            }
    }

    /// Left goes to the next session and right to the previous, over the running sessions in the
    /// iPhone's order. At the ends there is no wrap-around: a haptic says so.
    private func switchSession(_ delta: Int) {
        guard let state = phone.state else { return }
        let sessions = state.runningSessions
        guard !sessions.isEmpty else { return }
        guard let index = sessions.firstIndex(where: { $0.id == phone.effectiveActiveSessionId }) else {
            phone.selectSession(sessions[0].id)
            return
        }
        let target = index + delta
        guard sessions.indices.contains(target) else {
            WKInterfaceDevice.current().play(.failure)
            return
        }
        phone.selectSession(sessions[target].id)
    }

    // MARK: - State header

    private func header(for state: WatchStateSnapshot) -> some View {
        VStack(spacing: 2) {
            if let alert = phone.alertText {
                Label(alert, systemImage: "exclamationmark.triangle.fill")
                    .font(.caption2)
                    .foregroundStyle(.yellow)
                    .lineLimit(1)
                    .minimumScaleFactor(0.75)
            } else if !state.phoneConnectedToMac {
                Label(L10n.watchMacDisconnected, systemImage: "wifi.slash")
                    .font(.caption2)
                    .foregroundStyle(.orange)
                    .lineLimit(1)
                    .minimumScaleFactor(0.75)
            } else if let session = phone.displayedSession {
                SessionChip(session: session, phase: state.voicePhase)
            } else {
                Text(state.voicePhase.label)
                    .font(.footnote)
                    .foregroundStyle(state.voicePhase.tint)
            }
        }
        // The chip's height, so the buttons do not move when a notice takes its place.
        .frame(height: 24)
        .animation(.easeInOut(duration: 0.15), value: phone.displayedSession?.id)
    }

    /// As the vertical page indicator's dots.
    private let sessionDotSize: CGFloat = 6

    /// Page dots on the time's row: where the session shown is in the swipe. Only with several.
    @ViewBuilder
    private func sessionDots(for state: WatchStateSnapshot, current: WatchSessionInfo) -> some View {
        let sessions = state.runningSessions
        if sessions.count > 1, let index = sessions.firstIndex(where: { $0.id == current.id }) {
            HStack(spacing: 4) {
                ForEach(sessions.indices, id: \.self) { i in
                    Circle()
                        .fill(i == index ? Color.primary : Color.secondary.opacity(0.4))
                        .frame(width: sessionDotSize, height: sessionDotSize)
                }
            }
        }
    }

    // MARK: - Buttons

    private func buttons(for state: WatchStateSnapshot) -> some View {
        Grid(horizontalSpacing: 6, verticalSpacing: 4) {
            // From least used, at the top, to most used: the thumb comes in from the bottom.
            GridRow {
                controlButton(
                    icon: "waveform",
                    label: L10n.voiceMode,
                    tint: state.voicePhase == .inactive ? .gray : .purple,
                    enabled: state.phoneConnectedToMac || state.voicePhase != .inactive
                ) {
                    phone.send(.toggleVoiceMode)
                }
                controlButton(
                    icon: "arrow.counterclockwise",
                    label: L10n.clearShort,
                    tint: .orange,
                    enabled: state.phoneConnectedToMac && clearTarget?.isRunning == true
                ) {
                    showClearConfirm = true
                }
            }
            GridRow {
                controlButton(
                    icon: state.isMicMuted ? "mic.slash.fill" : "mic.fill",
                    label: state.isMicMuted ? L10n.unmute : L10n.mute,
                    tint: state.isMicMuted ? .red : .green,
                    enabled: state.voicePhase != .inactive
                ) {
                    phone.send(.toggleMicrophone)
                }
                controlButton(
                    icon: "stop.fill",
                    label: L10n.cancel,
                    tint: .red,
                    enabled: state.activeSession?.isProcessing == true
                ) {
                    phone.send(.cancelExecution, sessionId: state.activeSessionId)
                }
            }
            // Skip is the most frequent action: full width, at the bottom.
            GridRow {
                controlButton(
                    icon: "forward.fill",
                    label: L10n.skip,
                    tint: .blue,
                    enabled: state.voicePhase == .speaking
                ) {
                    phone.send(.skipTTS)
                }
                // The double tap gesture (Series 9 and later, Ultra 2) skips.
                .handGestureShortcut(.primaryAction)
                .gridCellColumns(2)
            }
        }
    }

    private func controlButton(
        icon: String,
        label: String,
        tint: Color,
        enabled: Bool,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            VStack(spacing: 2) {
                Image(systemName: icon)
                    .font(.body)
                Text(label)
                    .font(.system(size: 11))
                    .lineLimit(1)
                    .minimumScaleFactor(0.7)
            }
            .frame(maxWidth: .infinity)
        }
        .buttonStyle(.bordered)
        // Follows the screen's curved corners.
        .buttonBorderShape(.roundedRectangle(radius: 26))
        .tint(tint)
        .disabled(!enabled)
    }

}

extension WatchVoicePhase {
    var label: String {
        switch self {
        case .inactive: return L10n.voicePhaseInactive
        case .starting: return L10n.voicePhaseStarting
        case .listening: return L10n.voicePhaseListening
        case .processing: return L10n.voicePhaseProcessing
        case .speaking: return L10n.voicePhaseSpeaking
        case .permission: return L10n.voicePhasePermission
        case .error: return L10n.voiceError
        }
    }

    var tint: Color {
        switch self {
        case .inactive: return .secondary
        case .starting: return .orange
        case .listening: return .blue
        case .processing: return .orange
        case .speaking: return .green
        case .permission: return .orange
        case .error: return .red
        }
    }
}

/// A session's row across the whole width, under the system's time: the project's icon and color,
/// the name, and a dot with the voice phase.
struct SessionChip: View {
    let session: WatchSessionInfo
    let phase: WatchVoicePhase

    var body: some View {
        HStack(spacing: 5) {
            Image(systemName: session.projectIcon ?? "folder.fill")
                .font(.system(size: 10))
                .foregroundStyle(session.projectTint)
            Text(session.name)
                .font(.footnote.weight(.medium))
                .lineLimit(1)
            Spacer(minLength: 4)
            Circle()
                .fill(phase.tint)
                .frame(width: 7, height: 7)
                .accessibilityLabel(phase.label)
        }
        .padding(.horizontal, 9)
        .padding(.vertical, 4)
        .frame(maxWidth: .infinity)
    }
}
