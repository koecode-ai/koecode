// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Maps sessionId -> WebViewState of the WKWebView visible on this device. The agent's device tools
// use it, through IOSDeviceSinks, to find the web view to navigate, read or capture.

import Foundation

@MainActor
final class WebViewRegistry {
    static let shared = WebViewRegistry()

    private var entries: [UUID: WeakEntry] = [:]

    private init() {}

    func register(sessionId: UUID, state: WebViewState) {
        entries[sessionId] = WeakEntry(state: state)
    }

    /// Removes the entry only if it still points to the `state` going away: when one
    /// web view replaces another of the same session, SwiftUI may call the new one's
    /// onAppear before the old one's onDisappear, and an unconditional removal would
    /// drop the new registration.
    func unregister(sessionId: UUID, state: WebViewState) {
        guard entries[sessionId]?.state === state else { return }
        entries.removeValue(forKey: sessionId)
    }

    func state(for sessionId: UUID) -> WebViewState? {
        entries[sessionId]?.state
    }

    private final class WeakEntry {
        weak var state: WebViewState?
        init(state: WebViewState) { self.state = state }
    }
}
