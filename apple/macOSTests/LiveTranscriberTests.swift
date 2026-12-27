// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Speech
import XCTest
@testable import KoeCode

/// The live voice keeps `SpeechTranscriber`:
/// volatile and fast results for the partial transcript, so the words show as they are said
/// («How fast the partial text shows»), and a locale that the same module resolves and
/// installs, so the voice never ends up without a recognizer for its language.
@MainActor
final class LiveTranscriberTests: XCTestCase {

    func testLivePresetReportsFastVolatileResults() {
        let preset = LiveSpeechTranscriber.preset
        XCTAssertEqual(preset, .progressiveTranscription)
        XCTAssertEqual(preset.reportingOptions, [.volatileResults, .fastResults])
        XCTAssertEqual(preset.transcriptionOptions, [])
        XCTAssertEqual(preset.attributeOptions, [])
    }

    func testLiveTranscriberUsesTheGivenLocale() {
        let locale = Locale(identifier: "es-ES")
        let transcriber = LiveSpeechTranscriber.make(locale: locale)
        XCTAssertEqual(transcriber.selectedLocales.map { $0.identifier(.bcp47) }, ["es-ES"])
    }

    /// The resolver picks among the locales of the module the live voice uses, so the
    /// transcriber it builds always supports the resolved locale.
    func testResolvedLocalesAreSupportedByTheLiveModule() async throws {
        guard await SpeechTranscriber.isAvailable else {
            throw XCTSkip("SpeechTranscriber is not available on this machine")
        }
        let supported = Set(await SpeechTranscriber.supportedLocales.map { $0.identifier(.bcp47) })
        for language in ["es", "en", nil] as [String?] {
            let locale = try await SpeechLocaleResolver.resolve(userLanguage: language)
            XCTAssertTrue(supported.contains(locale.identifier(.bcp47)),
                          "\(locale.identifier(.bcp47)) is not a SpeechTranscriber locale")
            let transcriber = LiveSpeechTranscriber.make(locale: locale)
            XCTAssertEqual(transcriber.selectedLocales.map { $0.identifier(.bcp47) },
                           [locale.identifier(.bcp47)])
        }
    }
}
