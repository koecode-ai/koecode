// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

/// What the Mac kept for the agents before its engine had agent settings: the one permission
/// mode of the old Settings › Agent (`UserDefaults`) and the co-authorship choice (iCloud KVS).
/// Read only to hand it over once; the old key stays for
/// an older version of the app.
struct LegacyAgentSettings: Equatable {
    /// nil: never chosen on this Mac.
    var permissionMode: AgentPermissionMode?
    /// Commits drop the AI co-authorship. Kept (false) is also the engine's default, so only
    /// a Mac that turned it off has something to hand over.
    var coAuthorshipDisabled: Bool

    static func read(defaults: UserDefaults, coAuthorshipDisabled: Bool) -> LegacyAgentSettings {
        LegacyAgentSettings(
            permissionMode: defaults.string(forKey: AgentPermissionMode.settingKey).flatMap(AgentPermissionMode.init(rawValue:)),
            coAuthorshipDisabled: coAuthorshipDisabled)
    }

    /// This Mac's values.
    @MainActor static var current: LegacyAgentSettings {
        read(defaults: .standard, coAuthorshipDisabled: CloudSettingsService.shared.disableCoAuthorship)
    }

    /// The `agents.import_settings` that hands over what the engine has not saved, by its own
    /// `settings`; nil when there is nothing to hand over. The engine checks again on its side.
    func params(against settings: AgentSettings) -> AgentsImportSettingsParams? {
        // The one mode was Claude Code's, the only agent the old page knew.
        let claudeCode = settings.agents.first { $0.id == AgentProvider.claudeCode.rawValue }
        let mode = claudeCode?.permissionMode == nil
            ? permissionMode.flatMap { KoeWire.PermissionMode(rawValue: $0.rawValue) } : nil
        let coAuthorship: Bool? = coAuthorshipDisabled && settings.coAuthorshipSaved != true ? false : nil
        guard mode != nil || coAuthorship != nil else { return nil }
        return AgentsImportSettingsParams(permissionMode: mode, coAuthorship: coAuthorship)
    }
}

/// The one-time hand-over of `LegacyAgentSettings` to the Mac's own engine. Only
/// `EngineSessionHost`, the local engine's, runs it: a remote engine never gets this Mac's
/// values. Once the engine answered, it is not tried again; a failure is tried on the next
/// connection.
@MainActor
struct EngineAgentSettingsImport {
    /// Set in `defaults` once the hand-over went through (or had nothing to send).
    static let doneKey = "agentSettingsImportedToEngine"

    let defaults: UserDefaults
    let legacy: @MainActor () -> LegacyAgentSettings

    /// This Mac's: `UserDefaults.standard` and iCloud KVS.
    static var standard: EngineAgentSettingsImport {
        EngineAgentSettingsImport(defaults: .standard) { LegacyAgentSettings.current }
    }

    var isDone: Bool { defaults.bool(forKey: Self.doneKey) }

    /// Hands over what the engine has not saved, if the hand-over is still to do and `client` is
    /// connected.
    func run(on client: EngineClient) async {
        guard !isDone, await client.state.info != nil else { return }
        do {
            let settings = try await client.call(RPCMethods.AgentsSettings.self, .init()).settings
            if let params = legacy().params(against: settings) {
                let result = try await client.call(RPCMethods.AgentsImportSettings.self, params)
                Logger.engine.info("""
                    agents.import_settings: mode \(result.permissionModeApplied, privacy: .public), \
                    co-authorship \(result.coAuthorshipApplied, privacy: .public)
                    """)
            }
            defaults.set(true, forKey: Self.doneKey)
        } catch {
            Logger.engine.info("agents.import_settings failed: \(String(describing: error), privacy: .public)")
        }
    }
}
