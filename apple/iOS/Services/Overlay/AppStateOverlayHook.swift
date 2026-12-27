// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Weak link to `AppState`, so that the content overlay can read whether the
// session being recorded is processing ("thinking") or not ("listening") without
// `SessionVideoRecorder` receiving `AppState`. Same pattern as
// `LiveVideoSourceHook` and `TerminalOverlaySourceHook`.

import Foundation

@MainActor
enum AppStateOverlayHook {
    static weak var appState: AppState?

    /// Sessions whose visible content view is the Overlay, kept up to date by
    /// `ContentView`. `SessionVideoRecorder` reads it when a take starts, because a
    /// take records what is on screen: with the Overlay visible, through the
    /// compositor; with Chat or Terminal, through ReplayKit.
    static var sessionsShowingOverlay: Set<UUID> = []
}
