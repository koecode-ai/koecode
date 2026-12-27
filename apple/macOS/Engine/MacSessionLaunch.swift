// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

/// One Mac launch. The session list can arrive before or after restore is requested.
@MainActor
@Observable
final class MacSessionLaunch {
    static let lastRunningSessionIdsKey = "lastRunningSessionIds"
    private static let activeKey = "lastActiveSessionId"
    private let defaults: UserDefaults
    private(set) var isRestoring: Bool
    private(set) var pending: Set<UUID> = []
    private var active: UUID?
    private var imported = false
    var deadline: Date?
    var awaitingSessions: Bool { isRestoring || !pending.isEmpty }

    private(set) var engineKoeError: String?

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        isRestoring = !(defaults.stringArray(forKey: Self.lastRunningSessionIdsKey) ?? []).isEmpty
    }

    func save(open: [UUID], active: UUID?, importing: Bool) {
        // Opening Koe during import must leave the previous app's list intact.
        guard !importing else { return }
        defaults.set(open.map(\.uuidString), forKey: Self.lastRunningSessionIdsKey)
        defaults.set(active?.uuidString, forKey: Self.activeKey)
    }

    func skipRestore() {
        isRestoring = false
    }

    func restore(afterCutOver: Bool, select: @escaping @MainActor (UUID) -> Void) {
        guard let ids = defaults.stringArray(forKey: Self.lastRunningSessionIdsKey), !ids.isEmpty else {
            isRestoring = false
            return
        }
        let selected = defaults.string(forKey: Self.activeKey).flatMap(UUID.init(uuidString:))
        defaults.removeObject(forKey: Self.lastRunningSessionIdsKey)
        defaults.removeObject(forKey: Self.activeKey)

        pending.formUnion(ids.compactMap(UUID.init(uuidString:)))
        active = selected
        imported = afterCutOver
        deadline = Date().addingTimeInterval(180)

        // After the caller has opened the pending ones that are listed already.
        Task { @MainActor in
            isRestoring = false
            if let selected { select(selected) }
        }
    }

    /// `ready` once both the first list and the engine's welcome arrive. A missing imported session
    /// or one whose project has yet to load can still arrive before the deadline.
    /// After it, the normal attachment of running sessions continues indefinitely.
    func apply(ready: Bool, status: (UUID) -> SessionStatus?, open: (UUID, Bool) -> Bool) {
        guard !pending.isEmpty else { return }
        if let deadline, Date() > deadline {
            pending.removeAll()
            return
        }
        guard ready else { return }
        for id in pending {
            guard let state = status(id) else {
                if !imported { pending.remove(id) }
                continue
            }
            if !imported, state != .running, state != .starting { continue }
            if open(id, id == active) { pending.remove(id) }
        }
    }

    /// Reuse the old folder to preserve Koe's CLAUDE.md across the import.
    static let orchestratorDirectory = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent("KoeCode/Koe", isDirectory: true)

    func ensureKoe<Result>(connect: () async throws -> EngineClient?, previousDirectory: () -> URL?,
                           adopt: (KoeWire.Session) throws -> Result) async throws -> Result {
        do {
            guard let client = try await connect() else { throw EngineRPCError.notConnected }
            guard await client.state.info != nil else { throw EngineRPCError.notConnected }
            let path = (previousDirectory() ?? Self.orchestratorDirectory).standardizedFileURL.path
            let result = try await HostConnection.ensureKoe(on: client, path: path)
            guard EngineID.app(result.session.id) != nil else {
                throw EngineRPCError.invalidResult("koe id \(result.session.id)")
            }
            engineKoeError = nil
            Logger.openPanels.info("Koe on the engine: \(result.session.id, privacy: .public) (created: \(result.created))")
            return try adopt(result.session)
        } catch {
            Logger.openPanels.error("koe.ensure failed: \(String(describing: error), privacy: .public)")
            engineKoeError = KoeEnsureFailure.reason(error)
            throw error
        }
    }
}
