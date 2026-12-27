// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import Testing
@testable import KoeCode

/// The test host runs while the user works on the Mac: it stays out of
/// the Dock, shows no window and never takes the focus.
@MainActor
@Suite(.serialized)
struct TestHostPresenceTests {
    @Test func theHostHasNoDockIcon() {
        #expect(TestHost.isActive)
        #expect(NSApp.activationPolicy() != .regular)
    }

    @Test func theHostShowsNoWindow() async throws {
        // The scene's window is ordered out during the first turns of the run loop.
        var visible = NSApp.windows.filter(\.isVisible)
        for _ in 0..<30 where !visible.isEmpty {
            try await Task.sleep(for: .milliseconds(100))
            visible = NSApp.windows.filter(\.isVisible)
        }
        #expect(visible.isEmpty, "visible windows: \(visible.map { "\($0.title) \($0.frame)" })")
    }

    @Test func theHostIsNotTheActiveApp() {
        #expect(!NSApp.isActive)
        #expect(NSWorkspace.shared.frontmostApplication?.processIdentifier != ProcessInfo.processInfo.processIdentifier)
    }
}
