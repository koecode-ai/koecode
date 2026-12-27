// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Speech
import XCTest
@testable import KoeCode

/// The recognizer behind SpeechTranscriber: the audio never leaves the device, and the person is told when it cannot
/// recognize them.
@MainActor
final class SpeechOnDeviceTests: XCTestCase {
    private final class Fallback: OnDeviceSpeechRecognizer {
        var locale = Locale(identifier: "es-ES")
        var isAvailable = true
        var supportsOnDeviceRecognition = true
        private(set) var requests: [SFSpeechRecognitionRequest] = []

        func text(of request: SFSpeechRecognitionRequest) async throws -> String? {
            requests.append(request)
            return "hola"
        }
    }

    private let spanish = Locale(identifier: "es-ES")
    private let audio = [Float](repeating: 0, count: 1600)
    private var fallback = Fallback()
    private var installs = 0
    private var isOnline = false
    /// How many times the person was asked for the speech recognition permission.
    private var permissionsAsked = 0

    /// Speech with the fallback alone: SpeechTranscriber is not there or, `downloading`, its model cannot be downloaded.
    private func service(downloading: Bool = false, authorized: Bool = true) -> SharedASRService {
        SharedASRService(system: SpeechSystem(
            authorize: { [unowned self] in
                permissionsAsked += 1
                return authorized
            },
            transcriberLocale: { [spanish] _ in
                if downloading { return spanish }
                throw SpeechRecognitionProblem.languageUnsupported(spanish)
            },
            installModel: { [unowned self] locale in
                installs += 1
                if !isOnline { throw SpeechRecognitionProblem.modelNotDownloaded(locale) }
            },
            fallback: { [unowned self] _ in fallback }))
    }

    private func name(_ code: String) -> String { Locale.current.localizedString(forLanguageCode: code) ?? code }

    func testTheFallbackKeepsTheAudioOnTheDevice() async throws {
        let speech = service()
        await speech.initialize(userLanguage: "es-ES")
        XCTAssertTrue(speech.isReady)
        let text = await speech.transcribe(audio)
        XCTAssertEqual(text, "hola")
        XCTAssertEqual(fallback.requests.map(\.requiresOnDeviceRecognition), [true])
    }

    func testWithoutTheLanguageOnTheDeviceItSaysSoAndSendsNothing() async throws {
        fallback.supportsOnDeviceRecognition = false
        let speech = service()
        await speech.initialize(userLanguage: "es-ES")
        XCTAssertFalse(speech.isReady)
        XCTAssertEqual(speech.errorMessage, L10n.voiceLanguageUnsupported(language: name("es")))

        // The system gives the keyboard's recognizer for a language it does not have.
        fallback.supportsOnDeviceRecognition = true
        fallback.locale = Locale(identifier: "en-US")
        await speech.initialize(userLanguage: "es-ES")
        XCTAssertFalse(speech.isReady)

        // Once it can, the next try works.
        fallback.locale = spanish
        await speech.initialize(userLanguage: "es-ES")
        XCTAssertTrue(speech.isReady)
        XCTAssertNil(speech.errorMessage)

        // It stops being on the device later on: it is said, and what comes after is still recognized.
        fallback.supportsOnDeviceRecognition = false
        let refused = await speech.transcribe(audio)
        XCTAssertNil(refused)
        XCTAssertEqual(speech.errorMessage, L10n.voiceLanguageUnsupported(language: name("es")))
        XCTAssertEqual(fallback.requests.count, 0)
        fallback.supportsOnDeviceRecognition = true
        let text = await speech.transcribe(audio)
        XCTAssertEqual(text, "hola")
        XCTAssertNil(speech.errorMessage)
    }

    func testAModelNotDownloadedIsSaidAndTriedAgain() async throws {
        fallback.supportsOnDeviceRecognition = false
        let speech = service(downloading: true)
        await speech.initialize(userLanguage: "es-ES")
        XCTAssertFalse(speech.isReady)
        XCTAssertEqual(speech.errorMessage, L10n.voiceLanguageNotDownloaded(language: name("es")))
        isOnline = true
        await speech.initialize(userLanguage: "es-ES")
        XCTAssertTrue(speech.isReady)
        XCTAssertTrue(speech.usesSpeechTranscriber)
        XCTAssertEqual(installs, 2)
    }

    /// A download that failed does not leave the fallback for as long as voice is on.
    func testTheFallbackGivesWayOnceTheModelIsDownloaded() async throws {
        let speech = service(downloading: true)
        await speech.initialize(userLanguage: "es-ES")
        XCTAssertTrue(speech.isReady)
        XCTAssertFalse(speech.usesSpeechTranscriber)

        _ = await speech.transcribe(audio)
        await speech.modelRetry?.value
        XCTAssertFalse(speech.usesSpeechTranscriber, "still offline")

        isOnline = true
        let text = await speech.transcribe(audio)
        XCTAssertEqual(text, "hola", "it does not wait for the download")
        await speech.modelRetry?.value
        XCTAssertTrue(speech.usesSpeechTranscriber)
        XCTAssertEqual(installs, 3)
    }

    /// The system's question says that the speech goes to Apple, which is so for nobody.
    func testThePermissionIsAskedOnlyToUseTheFallback() async throws {
        isOnline = true
        let transcriber = service(downloading: true, authorized: false)
        await transcriber.initialize(userLanguage: "es-ES")
        XCTAssertTrue(transcriber.isReady, "SpeechTranscriber needs none")
        XCTAssertEqual(permissionsAsked, 0)

        isOnline = false
        fallback.supportsOnDeviceRecognition = false
        await service(downloading: true).initialize(userLanguage: "es-ES")
        XCTAssertEqual(permissionsAsked, 0, "a fallback that cannot recognize them is not used")

        fallback.supportsOnDeviceRecognition = true
        let allowed = service(downloading: true)
        await allowed.initialize(userLanguage: "es-ES")
        XCTAssertTrue(allowed.isReady)
        XCTAssertEqual(permissionsAsked, 1)

        let refused = service(downloading: true, authorized: false)
        await refused.initialize(userLanguage: "es-ES")
        XCTAssertFalse(refused.isReady)
        XCTAssertEqual(refused.errorMessage, L10n.voiceLanguageNotDownloaded(language: name("es")))
    }

    func testTheUsersLanguageIsTheOneAskedFor() {
        XCTAssertEqual(SpeechLocaleResolver.wanted("pt-BR").identifier(.bcp47), "pt-BR")
        XCTAssertEqual(SpeechLocaleResolver.wanted(nil), .current)
        let system = Locale.current.language.languageCode?.identifier ?? "en"
        XCTAssertEqual(SpeechLocaleResolver.wanted(system), .current)
        let other = system == "fr" ? "de" : "fr"
        XCTAssertEqual(SpeechLocaleResolver.wanted(other).language.languageCode?.identifier, other)
    }

    /// The capture prepares its recognizer first, so it is where voice usually finds out.
    func testVoiceSaysWhyItDidNotStart() async throws {
        final class NoLanguage: SharedAudioCapture {
            override func initializeVAD() async throws {
                throw SpeechRecognitionProblem.modelNotDownloaded(Locale(identifier: "es-ES"))
            }
        }
        let reason = L10n.voiceLanguageNotDownloaded(language: name("es"))
        let services = VoiceServicesContainer(audioCapture: NoLanguage(), asrService: service(), ttsService: SharedTTSService(),
                                              headphoneService: HeadphoneControlService(), feedbackSounds: FeedbackSounds())
        let started = await services.initializeIfNeeded()
        XCTAssertFalse(started)
        XCTAssertEqual(services.lastInitError, reason)

        let state = AppState()
        let id = UUID()
        state.upsertSession(SessionSnapshot(id: id))
        state.activeSessionId = id
        let adapter = VoiceServicesAdapter(appState: state)
        adapter.handleSessionChanged(from: nil, to: id)
        let voice = adapter.controller(for: id)
        voice.isEnabled = true
        voice.send(.userActivatedVoice)
        voice.send(.initializationFailed(error: reason))
        XCTAssertEqual(state.voiceFSMState, .error)
        XCTAssertEqual(state.voiceFailure, reason, "the chat's bar says it")
        voice.send(.userActivatedVoice)
        XCTAssertNil(state.voiceFailure, "gone on the next try")
    }
}
