// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Testing
@testable import KoeCode

extension CutOverAppHooks {
    /// A `settings.local.json` as the old app wrote it in a folder it ran a session in (hooks
    /// version 3.3.0): an HTTP hook to its hook server on every event, an inline `curl` on
    /// `SessionStart`/`SessionEnd`, its version stamp and its allow list. The app no longer
    /// writes it; the tests and scenarios seed it.
    static func oldAppSettings() -> [String: Any] {
        let url = "http://127.0.0.1:\(legacyServerPort)/claude-event"
        let http: [String: Any] = ["type": "http", "url": url, "timeout": 5]
        let curl: [String: Any] = [
            "type": "command",
            "command": "curl -s -X POST \"\(url)\" -H 'Content-Type: application/json' -d \"$(cat)\" --connect-timeout 2 --max-time 5 > /dev/null 2>&1 || true",
            "timeout": 5,
        ]
        var hooks: [String: Any] = [:]
        for event in ["Stop", "StopFailure", "Notification", "PostToolUse", "PostToolUseFailure",
                      "PermissionRequest", "PermissionDenied", "UserPromptSubmit", "SessionStart", "SessionEnd",
                      "PreToolUse", "PreCompact", "PostCompact", "SubagentStart", "SubagentStop"] {
            var entry: [String: Any] = ["hooks": [event.hasPrefix("Session") ? curl : http]]
            if event == "Notification" { entry["matcher"] = ".*" }
            hooks[event] = [entry]
        }
        return [
            versionKey: "3.3.0",
            "hooks": hooks,
            "permissions": ["allow": ["mcp__koecode__list_tasks", "mcp__koecode__show_notification"]],
        ]
    }

    /// The folder's `settings.local.json` keeps a hook of the old app; nothing is written.
    static func hasAppHooks(in folder: URL) -> Bool {
        struct Look: Error {}
        if case .skipped(let reason) = remove(fromFolder: folder, beforeWriting: { _ in throw Look() }) {
            return reason.hasPrefix("cannot save a copy")
        }
        return false
    }

    /// Writes `oldAppSettings()` as the folder's `settings.local.json`.
    static func seedOldAppSettings(in folder: URL) throws {
        let url = settingsFile(in: folder)
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        try JSONSerialization.data(withJSONObject: oldAppSettings(), options: [.prettyPrinted, .sortedKeys])
            .write(to: url)
    }
}

/// The cut-over's removal of the old app's hooks from a folder, on temporary folders
/// only. The cut-over scenarios check the same on the fixture's folders against an engine.
@MainActor
@Suite("Cut-over hooks")
struct CutOverHooksTests {

    private func folder() throws -> URL {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("koe-cutover-hooks-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
        return url
    }

    private func settings(in folder: URL) -> URL {
        folder.appendingPathComponent(".claude/settings.local.json")
    }

    private func json(_ url: URL) throws -> [String: Any] {
        try #require(try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    }

    @Test func removesOnlyTheAppsHooks() throws {
        let dir = try folder()
        defer { try? FileManager.default.removeItem(at: dir) }
        try CutOverAppHooks.seedOldAppSettings(in: dir)
        var withUser = try json(settings(in: dir))
        var hooks = try #require(withUser["hooks"] as? [String: Any])
        var stop = try #require(hooks["Stop"] as? [[String: Any]])
        stop.append(["hooks": [["type": "command", "command": "say done"]]])
        hooks["Stop"] = stop
        withUser["hooks"] = hooks
        withUser["model"] = "opus"
        try JSONSerialization.data(withJSONObject: withUser).write(to: settings(in: dir))
        let original = try Data(contentsOf: settings(in: dir))
        let allowBefore = (withUser["permissions"] as? [String: Any])?["allow"] as? [String]

        guard case .removed(let saved) = CutOverAppHooks.remove(fromFolder: dir) else {
            Issue.record("the app's hooks were not removed")
            return
        }
        #expect(saved == original)
        let after = try json(settings(in: dir))
        #expect(after["_koeCodeHooksVersion"] == nil)
        #expect(after["model"] as? String == "opus")
        #expect((after["permissions"] as? [String: Any])?["allow"] as? [String] == allowBefore)
        let left = try #require(after["hooks"] as? [String: Any])
        #expect(Array(left.keys) == ["Stop"])
        let userStop = try #require(left["Stop"] as? [[String: Any]])
        #expect(userStop.count == 1)
        #expect(((userStop.first?["hooks"] as? [[String: Any]])?.first?["command"] as? String) == "say done")

        #expect(CutOverAppHooks.remove(fromFolder: dir) == .untouched)
    }

    @Test func aFileWithOnlyTheAppsHooksGoes() throws {
        let dir = try folder()
        defer { try? FileManager.default.removeItem(at: dir) }
        let onlyHooks: [String: Any] = [
            "_koeCodeHooksVersion": "3.3.0",
            "hooks": ["Stop": [["hooks": [["type": "http", "url": "http://127.0.0.1:9847/claude-event"]]]]],
        ]
        try FileManager.default.createDirectory(at: dir.appendingPathComponent(".claude"), withIntermediateDirectories: true)
        let original = try JSONSerialization.data(withJSONObject: onlyHooks)
        try original.write(to: settings(in: dir))

        #expect(CutOverAppHooks.remove(fromFolder: dir) == .removed(original: original))
        #expect(!FileManager.default.fileExists(atPath: settings(in: dir).path))
    }

    @Test func missingFoldersAndBrokenFilesAreSkipped() throws {
        let missing = FileManager.default.temporaryDirectory.appendingPathComponent("koe-cutover-missing-\(UUID().uuidString)")
        guard case .skipped = CutOverAppHooks.remove(fromFolder: missing) else {
            Issue.record("a missing folder was not skipped")
            return
        }
        let dir = try folder()
        defer { try? FileManager.default.removeItem(at: dir) }
        #expect(CutOverAppHooks.remove(fromFolder: dir) == .untouched)
        try FileManager.default.createDirectory(at: dir.appendingPathComponent(".claude"), withIntermediateDirectories: true)
        try Data("not json".utf8).write(to: settings(in: dir))
        guard case .skipped = CutOverAppHooks.remove(fromFolder: dir) else {
            Issue.record("a broken settings.local.json was not skipped")
            return
        }
        #expect(try Data(contentsOf: settings(in: dir)) == Data("not json".utf8))
    }

    /// The copy is taken before the file changes, and a copy that cannot be
    /// saved leaves the file as it was.
    @Test func theCopyIsTakenBeforeTheFileChanges() throws {
        struct CannotSave: Error {}
        let dir = try folder()
        defer { try? FileManager.default.removeItem(at: dir) }
        try CutOverAppHooks.seedOldAppSettings(in: dir)
        let original = try Data(contentsOf: settings(in: dir))

        guard case .skipped = CutOverAppHooks.remove(fromFolder: dir, beforeWriting: { _ in throw CannotSave() }) else {
            Issue.record("a folder whose copy could not be saved was not skipped")
            return
        }
        #expect(try Data(contentsOf: settings(in: dir)) == original)

        var seen: Data?
        let removal = CutOverAppHooks.remove(fromFolder: dir) { copy in
            seen = copy
            #expect((try? Data(contentsOf: settings(in: dir))) == original, "the file changed before its copy")
        }
        #expect(removal == .removed(original: original))
        #expect(seen == original)
        #expect(CutOverAppHooks.remove(fromFolder: dir) { _ in Issue.record("a copy of an untouched file") } == .untouched)
    }
}
