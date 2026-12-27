// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Tests that verify AppState and its session management.

import Testing
import Foundation
@testable import KoeCode

@Suite("AppState Tests")
@MainActor
struct AppStateTests {

    // MARK: - Initial state

    @Test("Estado inicial correcto")
    func initialState() {
        let state = AppState()

        #expect(state.sessions.isEmpty)
        #expect(state.activeSessionId == nil)
        #expect(state.voiceFSMState == .inactive)
        #expect(state.isMicMuted == false)
        #expect(state.isSpeakerMuted == false)
        #expect(state.isSpeechDetected == false)
    }

    // MARK: - Sessions

    @Test("upsertSession añade nueva sesión")
    func upsertSessionAdds() {
        let state = AppState()
        let id = UUID()
        var snapshot = SessionSnapshot(id: id)
        snapshot.isSessionReady = true

        state.upsertSession(snapshot)

        #expect(state.sessions.count == 1)
        #expect(state.sessions[id]?.isSessionReady == true)
    }

    @Test("upsertSession actualiza sesión existente")
    func upsertSessionUpdates() {
        let state = AppState()
        let id = UUID()

        var snapshot1 = SessionSnapshot(id: id)
        snapshot1.isSessionReady = false
        state.upsertSession(snapshot1)

        var snapshot2 = SessionSnapshot(id: id)
        snapshot2.isSessionReady = true
        state.upsertSession(snapshot2)

        #expect(state.sessions.count == 1)
        #expect(state.sessions[id]?.isSessionReady == true)
    }

    @Test("session(for:) obtiene sesión existente")
    func sessionForExisting() {
        let state = AppState()
        let id = UUID()
        var snapshot = SessionSnapshot(id: id)
        snapshot.isProcessing = true
        state.upsertSession(snapshot)

        let retrieved = state.session(for: id)

        #expect(retrieved.id == id)
        #expect(retrieved.isProcessing == true)
    }

    @Test("session(for:) crea sesión si no existe")
    func sessionForCreates() {
        let state = AppState()
        let id = UUID()

        #expect(state.sessions[id] == nil)

        let retrieved = state.session(for: id)

        #expect(retrieved.id == id)
        #expect(state.sessions[id] != nil)
    }

    @Test("updateSession modifica sesión existente")
    func updateSessionModifies() {
        let state = AppState()
        let id = UUID()
        state.upsertSession(SessionSnapshot(id: id))

        state.updateSession(id) { session in
            session.isProcessing = true
            session.currentToolName = "Read"
        }

        #expect(state.sessions[id]?.isProcessing == true)
        #expect(state.sessions[id]?.currentToolName == "Read")
    }

    @Test("updateSession no hace nada si sesión no existe")
    func updateSessionNoOp() {
        let state = AppState()
        let id = UUID()

        state.updateSession(id) { session in
            session.isProcessing = true
        }

        #expect(state.sessions[id] == nil)
    }

    @Test("removeSession elimina sesión")
    func removeSession() {
        let state = AppState()
        let id = UUID()
        state.upsertSession(SessionSnapshot(id: id))

        #expect(state.sessions.count == 1)

        state.removeSession(id)

        #expect(state.sessions.count == 0)
    }

    @Test("removeSession limpia activeSessionId si es la sesión activa")
    func removeSessionClearsActive() {
        let state = AppState()
        let id = UUID()
        state.upsertSession(SessionSnapshot(id: id))
        state.activeSessionId = id

        state.removeSession(id)

        #expect(state.activeSessionId == nil)
    }

    @Test("removeSession no limpia activeSessionId si es otra sesión")
    func removeSessionKeepsOtherActive() {
        let state = AppState()
        let id1 = UUID()
        let id2 = UUID()
        state.upsertSession(SessionSnapshot(id: id1))
        state.upsertSession(SessionSnapshot(id: id2))
        state.activeSessionId = id1

        state.removeSession(id2)

        #expect(state.activeSessionId == id1)
    }

    // MARK: - Computed properties

    @Test("activeSession devuelve sesión activa")
    func activeSession() {
        let state = AppState()
        let id = UUID()
        var snapshot = SessionSnapshot(id: id)
        snapshot.isProcessing = true
        state.upsertSession(snapshot)
        state.activeSessionId = id

        let active = state.activeSession

        #expect(active?.id == id)
        #expect(active?.isProcessing == true)
    }

    @Test("activeSession devuelve nil si no hay sesión activa")
    func activeSessionNil() {
        let state = AppState()

        #expect(state.activeSession == nil)
    }

    @Test("activeSession devuelve nil si activeSessionId no existe")
    func activeSessionNotFound() {
        let state = AppState()
        state.activeSessionId = UUID()

        #expect(state.activeSession == nil)
    }

    @Test("isVoiceModeActive refleja voiceFSMState")
    func isVoiceModeActive() {
        let state = AppState()

        #expect(state.isVoiceModeActive == false)

        state.voiceFSMState = .listeningReady
        #expect(state.isVoiceModeActive == true)

        state.voiceFSMState = .speaking
        #expect(state.isVoiceModeActive == true)

        state.voiceFSMState = .inactive
        #expect(state.isVoiceModeActive == false)
    }

    @Test(arguments: [
        (VoiceConversationState.inactive, false, true, false, false),
        (.listeningReady, true, true, false, false),
        (.speaking, false, true, false, false),
        (.listeningReady, false, false, false, false),
        (.listeningReady, false, true, true, false),
        (.awaitingPermission, false, true, false, true),
        (.waitingForAgent, false, true, false, false),
        (.listeningReady, false, true, false, true)
    ])
    func canSpeak(voice: VoiceConversationState, muted: Bool, ready: Bool, compacting: Bool, expected: Bool) {
        let state = AppState()
        var snapshot = SessionSnapshot(id: UUID())
        snapshot.isSessionReady = ready
        snapshot.isCompacting = compacting
        snapshot.isWaitingPermission = voice == .awaitingPermission
        snapshot.isProcessing = voice == .waitingForAgent
        state.upsertSession(snapshot)
        state.activeSessionId = snapshot.id
        state.voiceFSMState = voice
        state.isMicMuted = muted
        #expect(state.canSpeak == expected)
    }
}
