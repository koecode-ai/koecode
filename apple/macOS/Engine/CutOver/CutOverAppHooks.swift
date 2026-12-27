// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// The hooks the old app wrote in every folder it ran a session in (`.claude/settings.local.json`,
/// pointing at its hook server on 127.0.0.1:9847), and the cut-over's removal of them (step 4).
/// The app no longer writes them; a Mac coming from the old version still has them.
enum CutOverAppHooks {
    /// The old app's hook server port, by which its hooks are recognised.
    static let legacyServerPort = 9847
    /// The key the old app stamped its hooks' version under.
    static let versionKey = "_koeCodeHooksVersion"

    /// What the cut-over did with one folder's `.claude/settings.local.json`.
    enum Removal: Equatable, Sendable {
        /// The app's hooks were removed; `original` is the file as it was.
        case removed(original: Data)
        /// Nothing of the app's was there (or no file): nothing was written.
        case untouched
        /// The folder or its settings could not be read or written; the reason, for the log.
        case skipped(String)
    }

    static func settingsFile(in folder: URL) -> URL {
        folder.appendingPathComponent(".claude").appendingPathComponent("settings.local.json")
    }

    /// Removes the app's hooks (`isAppHook`, under any event) and its version stamp from a
    /// folder's `settings.local.json`, keeping the user's hooks, `permissions` and every other
    /// key; a file left empty is deleted. Other files are not touched. `beforeWriting` gets the
    /// file as it is just before it is changed (the cut-over saves its copy on disk there); if
    /// it throws, nothing is written.
    static func remove(fromFolder folder: URL, beforeWriting: (Data) throws -> Void = { _ in }) -> Removal {
        var isDirectory: ObjCBool = false
        guard FileManager.default.fileExists(atPath: folder.path, isDirectory: &isDirectory), isDirectory.boolValue else {
            return .skipped("the folder does not exist")
        }
        let settingsPath = settingsFile(in: folder)
        guard FileManager.default.fileExists(atPath: settingsPath.path) else { return .untouched }
        let original: Data
        do {
            original = try Data(contentsOf: settingsPath)
        } catch {
            return .skipped("cannot read settings.local.json: \(error.localizedDescription)")
        }
        guard var settings = (try? JSONSerialization.jsonObject(with: original)) as? [String: Any] else {
            return .skipped("settings.local.json is not a JSON object")
        }

        var changed = settings.removeValue(forKey: versionKey) != nil
        if var hooks = settings["hooks"] as? [String: Any] {
            for (eventName, value) in hooks {
                guard var eventHooks = value as? [[String: Any]] else { continue }
                let before = eventHooks.count
                eventHooks.removeAll { isAppHook($0) }
                guard eventHooks.count != before else { continue }
                changed = true
                if eventHooks.isEmpty {
                    hooks.removeValue(forKey: eventName)
                } else {
                    hooks[eventName] = eventHooks
                }
            }
            if hooks.isEmpty {
                settings.removeValue(forKey: "hooks")
            } else {
                settings["hooks"] = hooks
            }
        }
        guard changed else { return .untouched }

        do {
            try beforeWriting(original)
        } catch {
            return .skipped("cannot save a copy of settings.local.json: \(error.localizedDescription)")
        }
        do {
            if settings.isEmpty {
                try FileManager.default.removeItem(at: settingsPath)
            } else {
                let data = try JSONSerialization.data(
                    withJSONObject: settings,
                    options: [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes]
                )
                try data.write(to: settingsPath, options: .atomic)
            }
        } catch {
            return .skipped("cannot write settings.local.json: \(error.localizedDescription)")
        }
        return .removed(original: original)
    }

    /// A hook entry of the old app: an HTTP hook or an inline `curl` to its hook server, or one
    /// of its older shell scripts (`koe-code-*`).
    static func isAppHook(_ hookConfig: [String: Any]) -> Bool {
        guard let hooks = hookConfig["hooks"] as? [[String: Any]] else { return false }
        return hooks.contains { hook in
            if hook["type"] as? String == "http",
               let url = hook["url"] as? String,
               url.contains(":\(legacyServerPort)/") {
                return true
            }
            if let command = hook["command"] as? String {
                return command.contains(":\(legacyServerPort)/") || command.contains("koe-code-")
            }
            return false
        }
    }
}
