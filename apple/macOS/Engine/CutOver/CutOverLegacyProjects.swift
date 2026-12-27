// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

// The projects the old app made after the cut-over, kept only in its defaults, to the engine.
// Part of the old app's import: it goes with the rest of `CutOver/`.

/// What one move of the app's old projects to the engine did, by the app's project id.
struct LegacyProjectsMove: Equatable {
    /// Created in the engine now, with the engine's id.
    var created: [UUID: UUID] = [:]
    /// The engine had them: the same id (the cut-over's `legacy.import` keeps it), or the same
    /// root folder and name.
    var alreadyInEngine: [UUID] = []
    /// Neither a root folder nor a session to take one from: the engine takes no project
    /// without a folder.
    var withoutFolder: [UUID] = []
    /// The engine refused them (`invalid_params`: a name no project may take, such as «Koe» or
    /// one longer than a session's, or a folder it cannot use): it would refuse them again, so
    /// the next launch does not try. They stay in the app's old copy, unread.
    var refused: [UUID] = []
    /// `project.create` failed otherwise (no connection, the engine's own error): the next
    /// launch tries them again.
    var failed: [UUID] = []
}

@MainActor
enum CutOverLegacyProjects {
    /// Defaults key: the projects the app kept in its defaults are in the engine, and that copy
    /// is not read again.
    static let legacyProjectsMovedKey = "engineLegacyProjectsMoved"

    /// The projects the app kept in its defaults that the engine lacks (those made on the Mac
    /// after the cut-over, while the app still kept its own list) go to the engine once, with
    /// their colour, icon, context and picture. The engine's projects are
    /// matched by id or by root folder and name, so a second run creates nothing again. Nothing
    /// runs before the cut-over is done: the cut-over takes every project then. Without the
    /// engine, or when a `project.create` fails, the marker is not written and the next launch
    /// tries again; one the engine refuses (`refused`) is not tried again. A moved project gets
    /// the main session the engine makes with every project (at its root, named after it, not
    /// started), its one main session: the sessions the app kept in its defaults, its old main
    /// one (`mainSessionId`) included, do not move with it (they only give a project without a
    /// root its folder, `legacyRoot`). Returns what it did, or nil when it did not run.
    @discardableResult
    static func moveIfNeeded(host engineHost: EngineSessionHost?, gate: CutOverGate,
                             defaults: UserDefaults = .standard) async -> LegacyProjectsMove? {
        guard !defaults.bool(forKey: Self.legacyProjectsMovedKey) else { return nil }
        await gate.waitUntilDone()
        guard EngineLaunch.isDone(in: defaults) else { return nil }
        let legacy = SessionStore.legacyProjects(in: defaults)
        guard !legacy.isEmpty else {
            defaults.set(true, forKey: Self.legacyProjectsMovedKey)
            return LegacyProjectsMove()
        }
        guard let engineHost else { return nil }
        let client: EngineClient
        var engineProjects: [KoeWire.Project]
        do {
            client = try await engineHost.start()
            engineProjects = try await client.call(RPCMethods.ProjectList.self, .init()).projects
        } catch {
            Logger.openPanels.error("The app's projects did not move to the engine: \(String(describing: error), privacy: .public)")
            return nil
        }

        let sessions = SessionStore.storedSessions(in: defaults)
        var move = LegacyProjectsMove()
        for project in legacy {
            if engineProjects.contains(where: { EngineID.app($0.id) == project.id }) {
                move.alreadyInEngine.append(project.id)
                continue
            }
            guard let root = Self.legacyRoot(of: project, sessions: sessions) else {
                Logger.openPanels.warning("The app's project \(project.name, privacy: .public) has no folder: it does not move to the engine")
                move.withoutFolder.append(project.id)
                continue
            }
            let name = project.name.trimmingCharacters(in: .whitespacesAndNewlines)
            if engineProjects.contains(where: {
                Self.samePath($0.rootDirectory, root) && $0.name.trimmingCharacters(in: .whitespacesAndNewlines) == name
            }) {
                move.alreadyInEngine.append(project.id)
                continue
            }
            do {
                var created = try await client.call(RPCMethods.ProjectCreate.self, .init(
                    name: name, rootDirectory: root, color: project.color.rawValue,
                    icon: project.icon.rawValue)).project
                engineProjects.append(created)
                engineHost.hostProjects.adopt(created)
                if let id = EngineID.app(created.id) { move.created[project.id] = id }
                created = await moveLegacyExtras(of: project, to: created, client: client)
                engineHost.hostProjects.adopt(created)
                Logger.openPanels.notice("The app's project \(project.name, privacy: .public) moved to the engine as \(created.id, privacy: .public)")
            } catch EngineRPCError.engine(let refusal) where refusal.code == .invalidParams {
                Logger.openPanels.error("The engine refuses the app's project \(project.name, privacy: .public); it does not move: \(refusal.message, privacy: .public)")
                move.refused.append(project.id)
            } catch {
                Logger.openPanels.error("The app's project \(project.name, privacy: .public) did not move to the engine: \(String(describing: error), privacy: .public)")
                move.failed.append(project.id)
            }
        }
        if move.failed.isEmpty {
            defaults.set(true, forKey: Self.legacyProjectsMovedKey)
        }
        return move
    }

    /// The context and the picture of a project just created from the app's copy. Neither
    /// failing undoes the project: each is logged and left as the engine has it.
    private static func moveLegacyExtras(of project: LegacyProject, to created: KoeWire.Project, client: EngineClient) async -> KoeWire.Project {
        var current = created
        if let context = ProjectSummary.sanitizedProjectContext(project.context) {
            do {
                current = try await client.call(RPCMethods.ProjectSetContext.self,
                                                .init(projectID: created.id, context: context)).project
            } catch {
                Logger.openPanels.error("The context of \(project.name, privacy: .public) did not reach the engine: \(String(describing: error), privacy: .public)")
            }
        }
        if let path = project.customIconPath {
            if let png = Self.legacyPicturePNG(atPath: path) {
                do {
                    current = try await client.call(RPCMethods.ProjectSetImage.self,
                                                    .init(projectID: created.id, data: png)).project
                } catch {
                    Logger.openPanels.error("The picture of \(project.name, privacy: .public) did not reach the engine: \(String(describing: error), privacy: .public)")
                }
            } else {
                Logger.openPanels.warning("The picture of \(project.name, privacy: .public) cannot be read at \(path, privacy: .public)")
            }
        }
        return current
    }

    /// The PNG the app kept as a project's picture, as it is; another image the Mac reads,
    /// converted as a picture chosen now would be.
    static func legacyPicturePNG(atPath path: String) -> Data? {
        guard let data = FileManager.default.contents(atPath: path) else { return nil }
        if data.starts(with: [0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]) { return data }
        return ProjectSummary.projectPicturePNG(from: URL(fileURLWithPath: path))
    }

    /// The folder of an old project: its root, or else the folder of its main session or of
    /// its first session the app kept.
    static func legacyRoot(of project: LegacyProject, sessions: [LegacySessionConfig]) -> String? {
        if let root = project.rootDirectory?.trimmingCharacters(in: .whitespacesAndNewlines), !root.isEmpty {
            return standardPath(root)
        }
        let own = sessions.filter { $0.projectId == project.id }
        let session = own.first { $0.id == project.mainSessionId } ?? own.first
        return session.map { $0.workingDirectory.standardizedFileURL.path }
    }

    private static func standardPath(_ path: String) -> String {
        URL(fileURLWithPath: NSString(string: path).expandingTildeInPath).standardizedFileURL.path
    }

    private static func samePath(_ engineRoot: String?, _ root: String) -> Bool {
        guard let engineRoot, !engineRoot.isEmpty else { return false }
        return standardPath(engineRoot) == root
    }
}
