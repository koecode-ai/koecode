// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Koe, the orchestrator, can speak with its own voice; every other session
// and Koe without a chosen voice use the general one.

import Testing
import Foundation
@testable import KoeCode

@Suite("Koe's voice", .serialized)
@MainActor
struct KoeVoiceTests {

    init() throws {
        try TestHostIsolation.require()
    }

    private func withDefaults(_ body: (UserDefaults) -> Void) {
        let suite = UUID().uuidString
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        body(defaults)
    }

    private func withTTS(_ body: (SharedTTSService) -> Void) {
        withDefaults { body(SharedTTSService(defaults: $0, cloud: Language())) }
    }

    private final class Language: ConversationLanguage {
        var ttsLanguage: String? = "es"
    }

    @Test func bothVoicesFollowTheLanguageOnReadAcrossLaunches() {
        withDefaults { defaults in
            defaults.set("general", forKey: "tts_selected_voice")
            defaults.set("koe", forKey: "tts_koe_voice")
            let language = Language()
            let tts = SharedTTSService(defaults: defaults, cloud: language)
            #expect(tts.selectedVoice == "general")
            #expect(tts.koeVoice == "koe")
            language.ttsLanguage = "en"
            #expect(tts.selectedVoice == "system-default-en")
            #expect(tts.koeVoice.isEmpty)
            tts.selectedVoice = "other"
            tts.koeVoice = "otherKoe"
            let reopened = SharedTTSService(defaults: defaults, cloud: language)
            #expect(reopened.selectedVoice == "other")
            #expect(reopened.koeVoice == "otherKoe")
            language.ttsLanguage = "es"
            #expect(reopened.selectedVoice == "general")
            #expect(reopened.koeVoice == "koe")
        }
    }

    @Test func koeUsesItsVoiceAndOthersTheGeneralOne() {
        withTTS { tts in
            tts.selectedVoice = "general-voice"
            tts.koeVoice = "koe-voice"
            #expect(tts.voice(for: "Hola", asKoe: true) == "koe-voice")
            #expect(tts.voice(for: "Hola", asKoe: false) == "general-voice")
        }
    }

    @Test func withoutAKoeVoiceKoeSoundsAsToday() {
        withTTS { tts in
            tts.selectedVoice = "general-voice"
            tts.koeVoice = ""
            #expect(tts.voice(for: "Hola", asKoe: true) == "general-voice")
        }
    }

    @Test func onlyTheOrchestratorSessionSpeaksAsKoe() {
        let state = AppState()
        var koe = SessionSnapshot(id: UUID())
        koe.isOrchestrator = true
        let project = SessionSnapshot(id: UUID())
        state.upsertSession(koe)
        state.upsertSession(project)

        #expect(VoiceServicesAdapter.speaksAsKoe(koe.id, in: state))
        #expect(!VoiceServicesAdapter.speaksAsKoe(project.id, in: state))
        #expect(!VoiceServicesAdapter.speaksAsKoe(nil, in: state))
    }
}
