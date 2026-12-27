// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Remote terminal view that shows the output of the engine's terminals.

import SwiftUI
import Combine
import os

/// Live output of a process running on the engine's computer.
struct ProcessRemoteTerminal: View {
    let processId: UUID

    @Environment(HostConnection.self) private var host
    @Environment(AppState.self) private var appState
    @State private var isSubscribed = false
    @State private var isReady = false

    var body: some View {
        RemoteSwiftTermView(
            sessionId: processId,
            slot: .process,
            terminalStreamService: host.terminalStreams,
            terminals: host.terminals,
            acceptsInput: host.isConnected,
            isSubscribed: $isSubscribed,
            isReady: $isReady,
            openLink: { [host, appState] in
                EngineLinkOpener.open($0, engine: host, sessionId: nil, appState: appState)
            }
        )
        .overlay {
            if !isReady {
                ProgressView()
            }
        }
        .terminalOpenElsewhere(host.terminals.away(sessionId: processId, slot: .process),
                               canOpenHere: host.isConnected) {
            host.terminals.take(sessionId: processId, slot: .process)
        }
    }
}

/// A session's terminal. It subscribes to its slot when it appears and unsubscribes when it
/// disappears, to save bandwidth.
struct RemoteTerminalView: View {
    let sessionId: UUID
    let slot: TerminalSlot

    @State private var isSubscribed = false
    /// The voice bar's height at its foot: the chat bar's row, 36, with 6 above and below.
    private static let voiceBarHeight: CGFloat = 48

    @State private var isTerminalReady = false
    @State private var isKeyboardVisible = false
    @State private var keyboardHeight: CGFloat = 0
    @Environment(HostConnection.self) private var host
    @Environment(AppState.self) private var appState
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass

    var body: some View {
        if horizontalSizeClass == .compact {
            // iPhone: the terminal keeps its size and moves up with the keyboard.
            ZStack {
                // The background reaches under the navigation bar and the controls.
                terminalBackgroundColor
                    .ignoresSafeArea()

                terminalContent
                    .padding(.bottom, Self.voiceBarHeight) // Room for the voice bar
                    .offset(y: isKeyboardVisible ? -(keyboardOffset - Self.voiceBarHeight) : 0)
                    .clipped()
                    .overlay(alignment: .bottom) {
                        if !isKeyboardVisible {
                            // The terminal is always dark: so is the bar over it.
                            VoiceOnlyChatBar()
                                .environment(\.colorScheme, .dark)
                                .transition(.move(edge: .bottom).combined(with: .opacity))
                        }
                    }
                    .animation(.easeInOut(duration: 0.25), value: isKeyboardVisible)
            }
            .ignoresSafeArea(.keyboard)
            .toolbarBackground(.hidden, for: .navigationBar)
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { notification in
                if let frame = notification.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? CGRect {
                    keyboardHeight = frame.height
                }
                isKeyboardVisible = true
            }
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in
                isKeyboardVisible = false
                keyboardHeight = 0
            }
        } else {
            // iPad: the terminal fills its panel. The bar is the session's, shared by every tab
            // (`iPadContentView.sessionView`), and so is the room the keyboard takes.
            terminalContent
        }
    }

    @ViewBuilder
    private var terminalContent: some View {
        ZStack {
            RemoteSwiftTermView(
                sessionId: sessionId,
                slot: slot,
                terminalStreamService: host.terminalStreams,
                terminals: host.terminals,
                acceptsInput: host.isConnected,
                isSubscribed: $isSubscribed,
                isReady: $isTerminalReady,
                openLink: { [host, appState, sessionId] in
                    EngineLinkOpener.open($0, engine: host, sessionId: sessionId, appState: appState)
                }
            )

            if !isTerminalReady {
                terminalLoadingOverlay
                    .transition(.opacity)
                    .animation(.easeInOut(duration: 0.2), value: isTerminalReady)
            }
        }
        .pastingImages(host.terminals.isPastingImages(sessionId: sessionId, slot: slot))
        // The agent's terminal shows only while it is this device's (`ObservedSession.showsChat`);
        // the shell has no chat to fall back to.
        .terminalOpenElsewhere(slot == .agent ? nil : host.terminals.away(sessionId: sessionId, slot: slot),
                               canOpenHere: host.isConnected) {
            host.terminals.take(sessionId: sessionId, slot: slot)
        }
    }

    @ViewBuilder
    private var terminalLoadingOverlay: some View {
        ZStack {
            // Always dark, as the terminal.
            Color(red: 0.102, green: 0.102, blue: 0.118) // #1a1a1e
                .ignoresSafeArea()

            VStack(spacing: 20) {
                TerminalLoadingDotsView()

                Text(L10n.loadingTerminal)
                    .font(.subheadline)
                    .foregroundStyle(Color(white: 0.9)) // #e5e5e5
            }
        }
    }

    /// How far the terminal moves up with the keyboard: its height minus the bottom safe area.
    private var keyboardOffset: CGFloat {
        let bottomInset = UIApplication.shared.connectedScenes
            .compactMap { ($0 as? UIWindowScene)?.keyWindow?.safeAreaInsets.bottom }
            .first ?? 0
        return max(keyboardHeight - bottomInset, 0)
    }

    /// Always dark, as the terminal.
    private var terminalBackgroundColor: Color {
        Color(red: 0.102, green: 0.102, blue: 0.118) // #1a1a1e
    }
}

// MARK: - Loading Animation

private struct TerminalLoadingDotsView: View {
    @State private var animating = false

    var body: some View {
        HStack(spacing: 8) {
            ForEach(0..<3, id: \.self) { index in
                Circle()
                    .fill(Color.accentColor)
                    .frame(width: 12, height: 12)
                    .scaleEffect(animating ? 1.0 : 0.5)
                    .opacity(animating ? 1.0 : 0.3)
                    .animation(
                        .easeInOut(duration: 0.6)
                        .repeatForever(autoreverses: true)
                        .delay(Double(index) * 0.2),
                        value: animating
                    )
            }
        }
        .onAppear {
            animating = true
        }
    }
}

// MARK: - Preview

#Preview {
    RemoteTerminalView(sessionId: UUID(), slot: .agent)
}
