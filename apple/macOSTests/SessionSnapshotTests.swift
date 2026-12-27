// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Tests that verify SessionSnapshot and its computed properties.

import Testing
import Foundation
@testable import KoeCode

@Suite("SessionSnapshot Tests")
struct SessionSnapshotTests {

    // MARK: - Initial state

    @Test("Estado inicial correcto")
    func initialState() {
        let id = UUID()
        let snapshot = SessionSnapshot(id: id)

        #expect(snapshot.id == id)
        #expect(snapshot.agentSessionId == nil)
        #expect(snapshot.isProcessing == false)
        #expect(snapshot.isWaitingPermission == false)
        #expect(snapshot.isCompacting == false)
        #expect(snapshot.isSessionReady == false)
        #expect(snapshot.isSessionStarting == false)
        #expect(snapshot.isSessionActive == false)
        #expect(snapshot.currentToolName == nil)
        #expect(snapshot.pendingPermissionTool == nil)
        #expect(snapshot.pendingPermissionMessage == nil)
        #expect(snapshot.activeSubagentIds.isEmpty)
    }

    @Test(arguments: [
        (false, false, false, false, false, "gray", false),
        (true, false, false, false, false, "green", true),
        (true, true, false, false, false, "blue", false),
        (true, false, true, false, false, "orange", false),
        (true, false, false, true, false, "purple", false),
        (true, true, true, true, false, "purple", nil),
        (false, false, false, false, true, "red", nil),
        (true, true, false, true, true, "red", nil)
    ])
    func status(ready: Bool, processing: Bool, permission: Bool, compacting: Bool, closing: Bool,
                color: String, canSpeak: Bool?) {
        var snapshot = SessionSnapshot(id: UUID())
        snapshot.isSessionReady = ready
        snapshot.isProcessing = processing
        snapshot.isWaitingPermission = permission
        snapshot.isCompacting = compacting
        snapshot.isClosing = closing
        #expect(snapshot.statusColorName == color)
        if let canSpeak { #expect(snapshot.canSpeak == canSpeak) }
    }

    @Test("Subagentes en background: la sesión se ve trabajando pero se puede hablar")
    func backgroundSubagentsKeepSessionWorking() {
        var snapshot = SessionSnapshot(id: UUID())
        snapshot.isRunning = true
        snapshot.isSessionReady = true
        #expect(snapshot.statusColorName == "green")

        snapshot.activeSubagentIds = ["agent-1"]
        #expect(snapshot.isWorking)
        #expect(snapshot.statusColorName == "blue")
        #expect(snapshot.canSpeak)

        snapshot.activeSubagentIds = []
        #expect(snapshot.statusColorName == "green")
    }
}
