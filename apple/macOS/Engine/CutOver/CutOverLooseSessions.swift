// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

/// The sessions the old app kept outside every project, to the engine, which keeps them by
/// project and decides which one each goes to (`legacy.import` with `loose_sessions`). Once per
/// Mac, after the cut-over and after the projects made since (`CutOverLegacyProjects`): it also
/// brings those of a Mac whose cut-over left them out. Part of the old app's import: it goes
/// with the rest of `CutOver/`.
@MainActor
enum CutOverLooseSessions {
    /// Defaults key: the loose sessions are in the engine. Never asked for again, so one deleted
    /// there does not come back.
    static let importedKey = "engineLooseSessionsImported"

    /// Nil when it did not run or the engine could not do it: the next launch tries again, and
    /// the engine leaves the sessions it already has as they are.
    @discardableResult
    static func importIfNeeded(host engineHost: EngineSessionHost?,
                               defaults: UserDefaults = .standard) async -> LegacyImportResult? {
        guard !defaults.bool(forKey: importedKey), EngineLaunch.isDone(in: defaults),
              defaults.bool(forKey: CutOverLegacyProjects.legacyProjectsMovedKey) else { return nil }
        guard defaults.object(forKey: SessionStore.sessionsDefaultsKey) != nil else {
            defaults.set(true, forKey: importedKey)
            return nil
        }
        guard let engineHost else { return nil }
        do {
            let result = try await engineHost.start().call(RPCMethods.LegacyImport.self, .init(looseSessions: true),
                                                           timeout: .seconds(30))
            for failure in result.failed ?? [] {
                Logger.cutOver.warning("Loose sessions: could not read \(failure.source, privacy: .public): \(failure.error, privacy: .public)")
            }
            defaults.set(true, forKey: importedKey)
            Logger.cutOver.notice("Loose sessions: \(result.imported.sessions ?? 0) in the engine, \(result.imported.projects ?? 0) new projects")
            return result
        } catch {
            Logger.cutOver.error("Loose sessions not imported, the next launch tries again: \(String(describing: error), privacy: .public)")
            return nil
        }
    }
}
