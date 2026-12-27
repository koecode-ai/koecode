// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// Owned by the dispatcher so recreating a window cannot rearm it.
struct LaunchVoice {
    static let key = "startWithVoice"
    private(set) var pending: Bool
    private var target: UUID?

    init(defaults: UserDefaults = .standard) {
        pending = defaults.bool(forKey: Self.key)
    }

    mutating func cancel() { pending = false }

    mutating func consume(session: UUID?, ready: Bool, restoring: Bool, phase: ScenePhase) -> Bool {
        guard pending else { return false }
        if phase == .background || (target != nil && session != target) {
            cancel()
            return false
        }
        guard phase == .active else { return false }
        guard let session else {
            if !restoring { cancel() }
            return false
        }
        target = session
        guard ready else { return false }
        cancel()
        return true
    }
}

struct LaunchVoiceModifier: ViewModifier {
    let dispatcher: ActionDispatcher
    let restoring: Bool
    @Environment(\.scenePhase) private var phase
    @AppStorage(LaunchVoice.key) private var enabled = false

    private struct Input: Equatable {
        let session: UUID?
        let ready: Bool
        let restoring: Bool
        let phase: ScenePhase
        let enabled: Bool
    }

    func body(content: Content) -> some View {
        let state = dispatcher.state
        let id = dispatcher.launchVoice.pending ? state.activeSessionId : nil
        let ready = id.map { state.observedSession(for: $0).isSessionReady } ?? false
        let input = Input(session: id, ready: ready, restoring: restoring, phase: phase, enabled: enabled)
        content.onChange(of: input, initial: true) { _, value in
            guard dispatcher.launchVoice.pending else { return }
            guard value.enabled else {
                dispatcher.launchVoice.cancel()
                return
            }
            if dispatcher.launchVoice.consume(session: value.session, ready: value.ready,
                                              restoring: value.restoring, phase: value.phase),
               !state.isVoiceModeActive {
                dispatcher.dispatch(.startVoiceMode)
            }
        }
    }
}
