// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The contextual strings of an utterance analyzer: the session's terms as its engine gives
/// them, the permission words before them while a permission waits, no repeats ignoring case
/// and Apple's ceiling of 100; and the terms an engine session carries into its snapshot.
final class SpeechContextStringsTests: XCTestCase {
    static let koeCodeTerms = ["KoeCode", "Koe", "Motor", "Web KoeCode", "CodexNew", "daemon"]

    static func session(vocabulary: VoiceVocabulary?) -> KoeWire.Session {
        var session = EngineSessionTranslatorTests.session(rev: 1)
        session.voiceVocabulary = vocabulary
        return session
    }

    // MARK: Composition

    func testNormalModeTakesExactlyTheEngineTermsInTheirOrder() {
        let strings = SpeechContextStrings.compose(permissionWords: [], sessionTerms: Self.koeCodeTerms)
        XCTAssertEqual(strings, Self.koeCodeTerms)
    }

    func testPermissionModePutsEveryPermissionWordFirstThenTheTermsWithoutRepeats() {
        let words = SpeechContextStrings.permissionWords(language: "es")
        let terms = ["KoeCode", "Vale", "SIEMPRE", "worktree"]
        let strings = SpeechContextStrings.compose(permissionWords: words, sessionTerms: terms)

        var expectedWords: [String] = []
        for word in words where !expectedWords.contains(where: { $0.lowercased() == word.lowercased() }) {
            expectedWords.append(word)
        }
        XCTAssertEqual(Array(strings.prefix(expectedWords.count)), expectedWords)
        XCTAssertEqual(Array(strings.dropFirst(expectedWords.count)), ["KoeCode", "worktree"],
                       "«Vale» and «SIEMPRE» are permission words already, ignoring case")
        XCTAssertTrue(words.contains("vale") && words.contains("siempre"))
        XCTAssertEqual(Set(strings.map { $0.lowercased() }).count, strings.count)
    }

    func testOverTheLimitOnlyTheLastTermsAreCut() {
        let words = SpeechContextStrings.permissionWords(language: "es")
        let terms = (1...150).map { "Term\($0)" }
        let strings = SpeechContextStrings.compose(permissionWords: words, sessionTerms: terms)

        XCTAssertEqual(strings.count, SpeechContextStrings.limit)
        XCTAssertTrue(Set(words).isSubset(of: Set(strings)), "every permission word fits")
        let kept = strings.filter { $0.hasPrefix("Term") }
        XCTAssertEqual(kept, Array(terms.prefix(kept.count)), "the terms kept are the first ones")
    }

    func testTermsAloneAreCutAtTheLimit() {
        let terms = (1...150).map { "Term\($0)" }
        XCTAssertEqual(SpeechContextStrings.compose(permissionWords: [], sessionTerms: terms),
                       Array(terms.prefix(SpeechContextStrings.limit)))
    }

    func testWithoutVocabularyPermissionModeKeepsTheWordsOfToday() {
        let words = SpeechContextStrings.permissionWords(language: "es")
        let expected = VoiceLocalization.affirmativeWords(language: "es")
            + VoiceLocalization.negativeWords(language: "es")
            + VoiceLocalization.alwaysWords(language: "es")
        XCTAssertEqual(words, expected)
        let strings = SpeechContextStrings.compose(permissionWords: words, sessionTerms: [])
        XCTAssertTrue(Set(expected).isSubset(of: Set(strings)))
        XCTAssertEqual(strings.count, Set(expected.map { $0.lowercased() }).count)
    }

    func testWithoutVocabularyNormalModeHasNoContext() {
        XCTAssertTrue(SpeechContextStrings.compose(permissionWords: [], sessionTerms: []).isEmpty)
    }

    func testThePermissionWordsOfEveryLanguageFitTheLimitOnTheirOwn() {
        for language in VoiceLanguage.allCases.map(\.rawValue) {
            let words = SpeechContextStrings.permissionWords(language: language)
            XCTAssertLessThanOrEqual(words.count, SpeechContextStrings.limit, language)
        }
    }

    // MARK: The engine's vocabulary in the snapshot

    func testAnEngineSessionCarriesItsTermsUntouched() throws {
        let vocabulary = VoiceVocabulary(terms: Self.koeCodeTerms, boosted: ["KoeCode", "Web KoeCode", "CodexNew"])
        let snapshot = try XCTUnwrap(SessionSnapshot(engine: Self.session(vocabulary: vocabulary)))
        XCTAssertEqual(snapshot.voiceTerms, Self.koeCodeTerms)
        let listing = try XCTUnwrap(SessionSnapshot(listing: Self.session(vocabulary: vocabulary)))
        XCTAssertEqual(listing.voiceTerms, Self.koeCodeTerms, "the Mac's own sessions start from their listing")
    }

    func testASessionOfAnEngineWithoutTheCapabilityHasNoTerms() throws {
        let snapshot = try XCTUnwrap(SessionSnapshot(engine: Self.session(vocabulary: nil)))
        XCTAssertEqual(snapshot.voiceTerms, [])
    }

    func testANewVocabularyInAPatchReplacesTheOldOne() throws {
        let old = Self.session(vocabulary: VoiceVocabulary(terms: ["KoeCode", "Koe"], boosted: ["KoeCode"]))
        var snapshot = try XCTUnwrap(SessionSnapshot(engine: old))

        let renamed = SessionPatch(sessionID: old.id, rev: 2, changes: SessionChanges(
            voiceVocabulary: VoiceVocabulary(terms: ["KoeApp", "Koe", "KoeCode"], boosted: ["KoeApp", "KoeCode"])))
        snapshot.apply(engine: EngineSessionPatch.apply(renamed, to: old))
        XCTAssertEqual(snapshot.voiceTerms, ["KoeApp", "Koe", "KoeCode"])

        var turn = snapshot
        turn.applyVoiceVocabulary(engine: EngineSessionPatch.apply(renamed, to: old))
        XCTAssertEqual(turn, snapshot, "the Mac's open sessions take it on each new state the same way")
    }

    func testTheEngineVocabularyFixtureReachesTheSnapshot() throws {
        let url = EngineSessionPatchTests.fixturesDir.appendingPathComponent("session.upsert@voice_vocabulary.msgpack")
        guard FileManager.default.fileExists(atPath: url.path) else {
            throw XCTSkip("no schema fixture \(url.path)")
        }
        guard case .sessionUpsert(let upsert) = try Frame.decode(Data(contentsOf: url)).message,
              let vocabulary = upsert.session.voiceVocabulary else {
            return XCTFail("the fixture is a session.upsert with a voice vocabulary")
        }
        let snapshot = try XCTUnwrap(SessionSnapshot(engine: upsert.session))
        XCTAssertEqual(snapshot.voiceTerms, vocabulary.terms)
    }
}
