// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The session patch helper against the schema's fixtures, and its field coverage, plus
/// `EngineText`. No socket, no process.
final class EngineSessionPatchTests: XCTestCase {
    /// `../protocol/schema/koewire/fixtures`, found from this file (apple/macOSTests → App → its parent).
    static let fixturesDir: URL = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("protocol/schema/koewire/fixtures", isDirectory: true)

    private func fixture(_ name: String) throws -> Frame {
        let url = Self.fixturesDir.appendingPathComponent("\(name).msgpack")
        guard FileManager.default.fileExists(atPath: url.path) else {
            throw XCTSkip("no schema fixture \(url.path)")
        }
        let frame = try Frame.decode(Data(contentsOf: url))
        XCTAssertNil(frame.decodeError, "\(name): \(String(describing: frame.decodeError))")
        return frame
    }

    private func upsertedSession(_ name: String = "session.upsert") throws -> KoeWire.Session {
        guard case .sessionUpsert(let upsert) = try fixture(name).message else {
            throw XCTSkip("\(name) is not a session.upsert")
        }
        return upsert.session
    }

    private func patch(_ name: String) throws -> SessionPatch {
        guard case .sessionPatch(let patch) = try fixture(name).message else {
            throw XCTSkip("\(name) is not a session.patch")
        }
        return patch
    }

    /// The wire map of a session, to compare field by field by key.
    private func fields(_ session: KoeWire.Session) -> [String: KoeValue] {
        session.toValue().mapValue ?? [:]
    }

    // MARK: The fixtures

    func testFixturePatchesApplyChangesUnsetAndRev() throws {
        let base = try upsertedSession()
        for name in ["session.patch", "session.patch@question", "session.patch@web_view", "session.patch@unset",
                     "session.patch@voice_vocabulary"] {
            let patch = try patch(name)
            XCTAssertEqual(patch.sessionID, base.id, name)
            let result = EngineSessionPatch.apply(patch, to: base)

            XCTAssertEqual(result.rev, patch.rev, name)
            XCTAssertEqual(result.id, base.id, name)

            let before = fields(base)
            let after = fields(result)
            let changed = patch.changes.toValue().mapValue ?? [:]
            let unset = Set(patch.unset ?? [])
            XCTAssertFalse(changed.isEmpty, "\(name) changes nothing")
            for (key, value) in changed {
                XCTAssertEqual(after[key], value, "\(name): \(key) not copied")
            }
            for key in unset {
                XCTAssertNil(after[key], "\(name): \(key) not removed")
            }
            for (key, value) in before where key != "rev" && changed[key] == nil && !unset.contains(key) {
                XCTAssertEqual(after[key], value, "\(name): \(key) changed without being in the patch")
            }
            XCTAssertEqual(Set(after.keys), Set(before.keys).union(changed.keys).subtracting(unset), name)
        }
    }

    func testUnsetFixtureRemovesThePermissionToolOriginAndWait() throws {
        let base = try upsertedSession()
        XCTAssertNotNil(base.pendingPermission)
        XCTAssertNotNil(base.currentTool)
        XCTAssertNotNil(base.turnOrigin)
        XCTAssertNotNil(base.awaitingReplySince)

        let result = EngineSessionPatch.apply(try patch("session.patch@unset"), to: base)
        XCTAssertNil(result.pendingPermission)
        XCTAssertNil(result.currentTool)
        XCTAssertNil(result.turnOrigin)
        XCTAssertNil(result.awaitingReplySince)
        XCTAssertEqual(result.activity, .idle)
        XCTAssertEqual(result.activeSubagentIDs, [])
        XCTAssertEqual(result.rev, 44)
        XCTAssertEqual(result.model, base.model)
    }

    func testWebViewFixtureSetsThePage() throws {
        let result = EngineSessionPatch.apply(try patch("session.patch@web_view"), to: try upsertedSession())
        XCTAssertEqual(result.webView, WebView(url: "http://localhost:3000/", title: "Vite App", presentation: "split"))
    }

    func testUnknownUnsetKeysAreIgnored() throws {
        let base = try upsertedSession("session.upsert@shell")
        let patch = SessionPatch(sessionID: base.id, rev: base.rev + 1, changes: SessionChanges(name: "renamed"),
                                 unset: ["field_of_a_newer_engine", "name", "rev"])
        let result = EngineSessionPatch.apply(patch, to: base)
        var expected = base
        expected.rev = base.rev + 1
        expected.name = "renamed"
        XCTAssertEqual(result, expected)
    }

    // MARK: Coverage, both ways

    /// A session with every field set, optional ones included (the fixture has no `role`,
    /// `web_view`, `agent`, the permission mode and usage, `voice_vocabulary`, nor
    /// Koe's footprint and the attention route).
    private func fullSession() throws -> KoeWire.Session {
        var session = try upsertedSession()
        session.imageInput = true
        session.role = .orchestrator
        session.agent = "gemini-cli"
        session.webView = WebView(url: "http://localhost:1/", title: "t", presentation: "split")
        session.permissionMode = .plan
        session.permissionModeSaved = true
        session.usage = SessionUsage(inputTokens: 10, outputTokens: 2)
        session.voiceVocabulary = VoiceVocabulary(terms: ["KoeCode", "AppMac"], boosted: ["KoeCode"])
        session.state = .waitingForUser
        session.waitingFor = SessionWait(kind: .question, signal: .hook)
        session.waitingSince = 1_700_000_000_000
        session.dormant = true
        session.queuedMessages = 4
        session.koeFootprint = .koe
        session.koeFootprintAt = 1_700_000_000_500
        session.attentionRoute = .user
        session.attentionRoutedAt = 1_700_000_000_600
        session.agentTerminalOpenOn = "ipad"
        for child in Mirror(reflecting: session).children {
            let label = child.label ?? "?"
            XCTAssertFalse(isNil(child.value), "the full session leaves \(label) unset: set it here")
        }
        return session
    }

    private func isNil(_ value: Any) -> Bool {
        let mirror = Mirror(reflecting: value)
        return mirror.displayStyle == .optional && mirror.children.isEmpty
    }

    /// Fails when `SessionChanges` has a field the helper does not copy to `Session`.
    func testEveryChangeFieldIsCopied() throws {
        let full = try fullSession()
        // The full session read as changes: every field `SessionChanges` reads, set.
        let changes = try SessionChanges(value: full.toValue())
        for child in Mirror(reflecting: changes).children {
            XCTAssertFalse(isNil(child.value), "SessionChanges.\(child.label ?? "?") is not set by the full session")
        }

        let sessionLabels = Set(Mirror(reflecting: full).children.compactMap(\.label))
        for label in Mirror(reflecting: changes).children.compactMap(\.label) {
            XCTAssertTrue(sessionLabels.contains(label), "SessionChanges.\(label) has no Session property")
        }

        // A session that differs from the full one in every field.
        var other = KoeWire.Session(id: full.id, rev: 1, name: "other", kind: .shell, path: "/other",
                                      fullPath: "/other/full", sortOrder: 99, isOrchestrator: false,
                                      status: .stopped, activity: .compacting, activeSubagentIDs: ["x"],
                                      holdingPeerMessage: true)
        other.permissionMode = .default
        other.permissionModeSaved = false
        other.usage = SessionUsage(model: "other")
        other.agentTerminalOpenOn = "phone"
        let fullFields = Dictionary(uniqueKeysWithValues: Mirror(reflecting: full).children.map { ($0.label ?? "", "\($0.value)") })
        for child in Mirror(reflecting: other).children where child.label != "id" {
            XCTAssertNotEqual("\(child.value)", fullFields[child.label ?? ""], "the other session equals the full one in \(child.label ?? "?")")
        }

        let result = EngineSessionPatch.apply(SessionPatch(sessionID: full.id, rev: full.rev, changes: changes), to: other)
        XCTAssertEqual(result, full)
        let resultFields = Dictionary(uniqueKeysWithValues: Mirror(reflecting: result).children.map { ($0.label ?? "", "\($0.value)") })
        for label in Mirror(reflecting: changes).children.compactMap(\.label) {
            XCTAssertEqual(resultFields[label], fullFields[label], "the helper does not copy \(label)")
        }
    }

    /// Fails when `Session` has an optional field no `unset` key can remove.
    func testEveryOptionalSessionFieldHasAnUnsetKey() throws {
        let full = try fullSession()
        let optionalLabels = Set(Mirror(reflecting: full).children.compactMap { child -> String? in
            Mirror(reflecting: child.value).displayStyle == .optional ? child.label : nil
        })
        XCTAssertFalse(optionalLabels.isEmpty)

        var removed: Set<String> = []
        let fullWire = fields(full)
        for key in EngineSessionPatch.unsetters.keys.sorted() {
            XCTAssertNotNil(fullWire[key], "unset key \(key) is not a field of Session on the wire")
            let result = EngineSessionPatch.apply(SessionPatch(sessionID: full.id, rev: full.rev, changes: SessionChanges(),
                                                               unset: [key]), to: full)
            XCTAssertNil(fields(result)[key], "unset \(key) does not remove it")
            let cleared = Mirror(reflecting: result).children.compactMap { child -> String? in
                isNil(child.value) ? child.label : nil
            }
            XCTAssertEqual(cleared.count, 1, "unset \(key) clears \(cleared)")
            removed.formUnion(cleared)
        }
        XCTAssertEqual(removed, optionalLabels, "optional Session fields without an unset key: \(optionalLabels.subtracting(removed))")
    }

    // MARK: EngineText, rendered in the app's language

    func testEngineTextRendersInTheAppLanguageAndFallsBackToText() {
        let known = TextType(code: "permission_write_file", text: "Write file")
        let unknown = TextType(code: "a_code_from_a_newer_engine", args: ["n": .int(3)], text: "Something new (3)")
        let renderer = EngineTextRenderer()
        // Whatever language the Mac running the tests is in, display is the default-language render.
        XCTAssertEqual(EngineText.display(known), renderer.render(known))
        XCTAssertEqual(EngineText.display(unknown), renderer.render(unknown))
        XCTAssertEqual(renderer.render(known, language: "en"), "Write file")
        XCTAssertEqual(renderer.render(known, language: "es"), "Escribir archivo")
        XCTAssertEqual(EngineText.display(unknown), "Something new (3)")
    }
}
