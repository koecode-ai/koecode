// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// Each session's panels as the Mac and the iPad keep them (`PanelLayoutStore`): per session, in
/// the common format's JSON, read again after a restart, and nothing of an older format.
final class PanelLayoutStoreTests: XCTestCase {
    private var suiteName = ""
    private var defaults: UserDefaults!

    private let first = UUID()
    private let second = UUID()

    override func setUpWithError() throws {
        suiteName = "PanelLayoutStoreTests-\(UUID().uuidString)"
        defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
    }

    override func tearDown() {
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
    }

    /// The agent with Files on the right.
    private var agentAndFiles: PanelLayout {
        var layout = PanelLayout.agentAlone
        layout.split(.files, beside: 1, edge: .right)
        layout.moveFocus(to: 1)
        return layout
    }

    /// The agent on the left, Git over Tasks on the right, the right column at 0.3.
    private var threePanels: PanelLayout {
        var layout = PanelLayout.agentAlone
        layout.split(.git, beside: 1, edge: .right)
        layout.split(.tasks, beside: 2, edge: .bottom)
        if case .split(var split) = layout.root {
            split.sizes = [0.7, 0.3]
            layout.root = .split(split)
        }
        return layout.normalized()
    }

    func testASessionWithoutAnEntryHasTheAgentAlone() {
        XCTAssertEqual(PanelLayoutStore(defaults: defaults).savedLayout(of: first), .agentAlone)
    }

    func testEachSessionKeepsItsOwnLayoutAcrossARestart() {
        let store = PanelLayoutStore(defaults: defaults)
        store.set(agentAndFiles, for: first)
        store.update(second) { $0 = threePanels }
        XCTAssertEqual(store.savedLayout(of: first), agentAndFiles)
        XCTAssertEqual(store.savedLayout(of: second), threePanels)

        let restarted = PanelLayoutStore(defaults: defaults)
        XCTAssertEqual(restarted.savedLayout(of: first), agentAndFiles)
        XCTAssertEqual(restarted.savedLayout(of: second), threePanels)
    }

    func testEveryChangeIsWrittenAtOnce() {
        let store = PanelLayoutStore(defaults: defaults)
        store.set(agentAndFiles, for: first)
        store.update(first) { $0.close(2) }
        XCTAssertEqual(PanelLayoutStore(defaults: defaults).savedLayout(of: first), .agentAlone)
        store.update(first) { $0.show(.git) }
        XCTAssertEqual(PanelLayoutStore(defaults: defaults).savedLayout(of: first).leaves.map(\.tabs), [[.git]])
    }

    func testWhatIsWrittenIsTheCommonFormatsJSON() throws {
        let store = PanelLayoutStore(defaults: defaults)
        store.set(threePanels, for: first)
        let entries = try XCTUnwrap(defaults.dictionary(forKey: PanelLayoutStore.defaultsKey))
        let data = try XCTUnwrap(entries[first.uuidString] as? Data)
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
        XCTAssertEqual(Set(json.keys), ["version", "root", "focus"])
        XCTAssertEqual(json["version"] as? Int, 1)
        let root = try XCTUnwrap(json["root"] as? [String: Any])
        XCTAssertEqual(root["type"] as? String, "split")
        XCTAssertEqual(root["axis"] as? String, "horizontal")
        XCTAssertEqual(PanelLayout.decoded(from: data), threePanels)
    }

    func testADeletedSessionsEntryGoes() {
        let store = PanelLayoutStore(defaults: defaults)
        store.set(agentAndFiles, for: first)
        store.set(threePanels, for: second)
        store.remove(first)
        XCTAssertEqual(store.savedLayout(of: first), .agentAlone)
        let restarted = PanelLayoutStore(defaults: defaults)
        XCTAssertEqual(restarted.savedLayout(of: first), .agentAlone)
        XCTAssertEqual(restarted.savedLayout(of: second), threePanels)
        XCTAssertEqual(defaults.dictionary(forKey: PanelLayoutStore.defaultsKey)?.keys.sorted(), [second.uuidString])
    }

    func testOnlyTheSessionsStillListedKeepTheirEntries() {
        let store = PanelLayoutStore(defaults: defaults)
        store.set(agentAndFiles, for: first)
        store.set(threePanels, for: second)
        defaults.set(["not-a-session": Data("{}".utf8)].merging(
            defaults.dictionary(forKey: PanelLayoutStore.defaultsKey) ?? [:]) { $1 },
                     forKey: PanelLayoutStore.defaultsKey)
        store.retain(only: [second])
        XCTAssertEqual(store.savedLayout(of: first), .agentAlone)
        XCTAssertEqual(store.savedLayout(of: second), threePanels)
        XCTAssertEqual(defaults.dictionary(forKey: PanelLayoutStore.defaultsKey)?.keys.sorted(), [second.uuidString])
    }

    /// A session its engine removes, from another device or by an agent, loses its entry, also
    /// when that happened while this device was away; an engine whose list is not loaded (not
    /// connected, or out of view without Pro) forgets nothing, and one engine's list never
    /// touches another's sessions.
    func testASessionItsEngineRemovedLosesItsEntry() {
        let third = UUID()
        let store = PanelLayoutStore(defaults: defaults)
        store.set(agentAndFiles, for: first)
        store.set(threePanels, for: second)
        store.set(agentAndFiles, for: third)
        store.forgetSessions(removedBy: "engine-a", listing: [first, second])
        store.forgetSessions(removedBy: "engine-b", listing: [third])

        // Engine A removes the first session; B's list is not loaded.
        store.forgetSessions(removedBy: "engine-a", listing: [second])
        store.forgetSessions(removedBy: "engine-b", listing: nil)
        XCTAssertEqual(store.savedLayout(of: first), .agentAlone)
        XCTAssertEqual(store.savedLayout(of: second), threePanels)
        XCTAssertEqual(store.savedLayout(of: third), agentAndFiles, "another engine's session is not touched")

        // B removes its session while the device is away: its first list after a restart forgets it.
        let restarted = PanelLayoutStore(defaults: defaults)
        XCTAssertEqual(restarted.savedLayout(of: third), agentAndFiles)
        restarted.forgetSessions(removedBy: "engine-b", listing: [])
        XCTAssertEqual(restarted.savedLayout(of: third), .agentAlone)
        XCTAssertEqual(restarted.savedLayout(of: second), threePanels)
        XCTAssertEqual(defaults.dictionary(forKey: PanelLayoutStore.defaultsKey)?.keys.sorted(), [second.uuidString])
    }

    /// No migration: the old format (primary, secondary and tertiary tab with their ratios),
    /// another version and a broken value start with the agent alone.
    func testNothingButVersionOneIsRead() throws {
        // The old format's keys, put together here so that no code names the old ratios.
        let ratio = { (axis: String) in "\(axis)SplitRatio" }
        let oldFormat: [String: Any] = ["primaryTab": "files", "secondaryTab": "git", "tertiaryTab": "tasks",
                                        ratio("horizontal"): 0.6, ratio("vertical"): 0.4]
        let old = try XCTUnwrap(String(data: JSONSerialization.data(withJSONObject: oldFormat), encoding: .utf8))
        let otherVersion = #"{"version":2,"focus":1,"root":{"type":"leaf","id":1,"tabs":["files"],"active":"files"}}"#
        let broken = #"{"version":1,"focus":1,"root":{"type":"leaf""#
        let ids = [UUID(), UUID(), UUID()]
        defaults.set([ids[0].uuidString: Data(old.utf8), ids[1].uuidString: Data(otherVersion.utf8),
                      ids[2].uuidString: Data(broken.utf8), "garbage": "not data"],
                     forKey: PanelLayoutStore.defaultsKey)
        let store = PanelLayoutStore(defaults: defaults)
        for id in ids {
            XCTAssertEqual(store.savedLayout(of: id), .agentAlone)
        }
    }

    /// Hiding a tab resolves what is drawn and leaves what is saved as it was: the tab is back in
    /// its place when it shows again.
    func testHidingATabChangesNothingSaved() {
        let store = PanelLayoutStore(defaults: defaults)
        var layout = PanelLayout.agentAlone
        layout.split(.git, beside: 1, edge: .right)
        store.set(layout, for: first)

        let hidden = SessionTabRules(hasProject: true, isKoe: false, hasGitRepository: false, hasWebPage: false).hidden
        let drawn = store.savedLayout(of: first).resolve(hidden: hidden)
        XCTAssertEqual(drawn.leaves.map(\.tabs), [[.agent]])
        XCTAssertEqual(store.savedLayout(of: first), layout)
        XCTAssertEqual(PanelLayoutStore(defaults: defaults).savedLayout(of: first), layout)

        let shown = SessionTabRules(hasProject: true, isKoe: false, hasGitRepository: true, hasWebPage: false).hidden
        XCTAssertEqual(store.savedLayout(of: first).resolve(hidden: shown).leaves.map(\.tabs), [[.agent], [.git]])
    }
}
