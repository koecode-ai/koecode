// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import Foundation
import KoeWire
import os
import SwiftUI

/// Mac folder trust, picture selection and presentation of project action failures.
@MainActor
final class MacProjectActions {
    let sidebar: MacSidebarRows
    weak var engineHost: EngineSessionHost?
    var report: ((SessionActionFailure) -> Void)?
    var openMain: ((KoeWire.Session, Bool) -> SessionSnapshot?)?
    var deleteSession: ((SessionSnapshot) -> Void)?
    var pendingProjectOrder: [UUID]?

    init(sidebar: MacSidebarRows) {
        self.sidebar = sidebar
    }

    /// How «New project» reaches the engine for the next colour.
    var engineProvider: EngineClientProvider {
        { [weak self] in
            guard let host = self?.engineHost else { throw EngineRPCError.notConnected }
            return try await host.start()
        }
    }

    /// «New project»: one `project.create` of `draft`; the engine makes the project with its main
    /// session at the root, on the project's agent (else its default agent of sessions), and starts
    /// it (`ProjectMainSession.newProject`, as the desktop asks), and
    /// it opens here at once without another `session.start`, for the sidebar to show it.
    /// Returns the new project's id, or nil when the engine did not create it (the reason is in
    /// `actionFailure`). Its picture goes with `project.set_image` once created.
    /// `askTrust` asks the user about the folder first (`settleFolderTrust`).
    @discardableResult
    func createProject(_ draft: ProjectDraft, askTrust: FolderTrustAsk? = nil) async -> UUID? {
        do {
            let result = try await createEngineProject(draft, mainSession: .newProject, askTrust: askTrust)
            _ = openMain?(result.session, true)
            return EngineID.app(result.project.id)
        } catch {
            Logger.openPanels.error("project.create failed for \(draft.name, privacy: .public): \(String(describing: error), privacy: .public)")
            report?(SessionActionFailure(title: L10n.projectCreateFailedTitle(name: draft.name), error: error))
            return nil
        }
    }

    /// «New session» in a project chosen there that the engine does not have yet (`draft`):
    /// one `project.create` whose main session is the form's, started by the engine (`name`
    /// only when typed, else the project's; `agent` and `model` as `session.create` sends them;
    /// `cwd` only for a folder other than the root), then the project's picture; the session then opens
    /// as one `session.create` made does (`createEngineSession`), without starting it again.
    /// No `session.create` and no `project.update`. Throws the engine's refusal, with nothing
    /// created; a picture it refuses leaves both made and is said in `actionFailure`, as «New
    /// project» says it. `askTrust` asks the user about the folder first, as «New project» does
    /// (`settleFolderTrust`).
    @discardableResult
    func createProject(_ draft: ProjectDraft, sessionName: String?, workingDirectory: URL?,
                       agent: AgentChoice?, model: String? = nil, activate: Bool = true,
                       askTrust: FolderTrustAsk? = nil) async throws -> SessionSnapshot {
        let mainSession = EngineSessionCreate(kind: .agent, agent: agent, model: model)
            .mainSession(name: sessionName, cwd: draft.mainSessionCwd(workingDirectory))
        let result = try await createEngineProject(draft, mainSession: mainSession, askTrust: askTrust)
        guard let created = openMain?(result.session, activate) else {
            throw EngineRPCError.invalidResult("session id \(result.session.id)")
        }
        return created
    }

    /// `project.create` in the local engine, which saves the project with its main session
    /// (`mainSession`), then `project.set_image` for its picture. A colour the draft does not
    /// carry is the engine's to pick. The one `project.create` of
    /// both «New project» flows: right before it, and so before the main session starts, the
    /// user's trust in the folder when the engine has no answer for it (`askTrust`,
    /// `settleFolderTrust`; nil asks nothing). Throws the engine's refusal of the project, with
    /// nothing made; a refused picture leaves the project made and is said in `actionFailure`.
    private func createEngineProject(_ draft: ProjectDraft, mainSession: KoeWire.ProjectMainSession,
                                     askTrust: FolderTrustAsk?) async throws -> KoeWire.ProjectCreateResult {
        guard let engineHost else { throw EngineRPCError.notConnected }
        if let askTrust {
            await settleFolderTrust(URL(fileURLWithPath: draft.rootDirectory, isDirectory: true), ask: askTrust)
        }
        try await engineHost.start()
        let result = try await engineHost.hostProjects.create(
            id: draft.id, name: draft.name, folder: draft.rootDirectory, color: draft.color, icon: draft.icon,
            agent: draft.agent, model: draft.model, mainSession: mainSession)
        if let picture = draft.picture, let id = EngineID.app(result.project.id) {
            do {
                try await engineHost.hostProjects.setImage(id, data: picture)
            } catch {
                Logger.openPanels.error("project.set_image failed for \(draft.name, privacy: .public): \(String(describing: error), privacy: .public)")
                report?(SessionActionFailure(title: L10n.projectUpdateFailedTitle(name: draft.name),
                                                     message: L10n.projectImageRejected))
            }
        }
        return result
    }

    // MARK: Folder trust

    /// The user's answer on a folder they are asked about (`FolderTrustQuestion.ask`): true
    /// trusts it.
    typealias FolderTrustAsk = @MainActor (URL) async -> Bool

    /// Before a project is made at `root` (so before its main session starts, whose agent gets
    /// the answer at its start): when the engine has no answer for the folder, the user's
    /// (`ask`), kept by the engine. Only `createEngineProject` calls it, right before its
    /// `project.create`, for «New project» and for «New session» with a project filled in alike.
    func settleFolderTrust(_ root: URL, ask: FolderTrustAsk) async {
        guard await asksFolderTrust(root) else { return }
        await answerFolderTrust(root, trusted: await ask(root))
    }

    /// Whether «New project» asks the user if they trust `root` before making the project: the
    /// engine keeps the user's trust in folders (`folder_trust.status`) and has no answer for
    /// this one. False when the engine does not keep it or cannot say: then nothing is asked,
    /// and an agent that needs it asks the user itself.
    func asksFolderTrust(_ root: URL) async -> Bool {
        guard let engineHost else { return false }
        do {
            let client = try await engineHost.start()
            let status = try await client.call(RPCMethods.FolderTrustStatus.self,
                                               .init(path: root.standardizedFileURL.path))
            return status.decision == .undecided
        } catch {
            Logger.openPanels.error("folder_trust.status failed: \(String(describing: error), privacy: .public)")
            return false
        }
    }

    /// The user's answer on `root`, kept by the engine (`folder_trust.set`), which tells each
    /// agent of its sessions before they start. A refusal is logged: the project is made
    /// anyway, and its agents ask the user themselves.
    func answerFolderTrust(_ root: URL, trusted: Bool) async {
        guard let engineHost else { return }
        do {
            let client = try await engineHost.start()
            _ = try await client.call(RPCMethods.FolderTrustSet.self,
                                      .init(path: root.standardizedFileURL.path, trusted: trusted))
        } catch {
            Logger.openPanels.error("folder_trust.set failed: \(String(describing: error), privacy: .public)")
        }
    }

    // MARK: Editing

    /// A change of name, colour, icon, agent or model (`project.update`); only those given go. A
    /// new name renames the main session too, in the engine; a new icon removes the picture there.
    func updateEngineProject(_ project: ProjectSummary, name: String? = nil, color: ProjectColor? = nil,
                             icon: ProjectIcon? = nil, agent: String? = nil, model: String? = nil) {
        runProjectAction(L10n.projectUpdateFailedTitle(name: project.name)) { projects in
            try await projects.update(project.id, name: name, color: color?.rawValue, icon: icon?.rawValue,
                                      agent: agent, model: model)
        }
    }

    func renameProject(_ project: ProjectSummary, newName: String) {
        updateEngineProject(project, name: newName)
    }

    func changeProjectColor(_ project: ProjectSummary, newColor: ProjectColor) {
        updateEngineProject(project, color: newColor)
    }

    func changeProjectIcon(_ project: ProjectSummary, newIcon: ProjectIcon) {
        updateEngineProject(project, icon: newIcon)
    }

    /// The project's own agent, nil for none; the engine drops the model of the one before.
    func changeProjectAgent(_ project: ProjectSummary, to agent: String?) {
        guard agent != project.agent else { return }
        updateEngineProject(project, agent: agent ?? "")
    }

    /// The model of the project's own agent, nil for the agent's default.
    func changeProjectModel(_ project: ProjectSummary, to model: String?) {
        guard model != project.model else { return }
        updateEngineProject(project, model: model ?? "")
    }

    /// The project's picture (`project.set_image`): a PNG, or nil to remove it.
    func setEngineProjectPicture(_ project: ProjectSummary, png: Data?) {
        runProjectAction(L10n.projectUpdateFailedTitle(name: project.name)) { projects in
            try await projects.setImage(project.id, data: png)
        }
    }

    func removeProjectPicture(_ project: ProjectSummary) {
        setEngineProjectPicture(project, png: nil)
    }

    /// An image chosen by the user as the project's picture, as a 256×256 aspect-fit PNG. The
    /// caller handles security-scoped access when the URL comes from a file picker. False when
    /// the file is not an image the Mac reads.
    @discardableResult
    func setProjectImage(_ project: ProjectSummary, from sourceURL: URL) -> Bool {
        guard let png = ProjectSummary.projectPicturePNG(from: sourceURL) else { return false }
        setEngineProjectPicture(project, png: png)
        return true
    }

    /// The project's context (`project.set_context`); the engine records who changed it.
    func setProjectContext(_ project: ProjectSummary, context: String?) {
        let sanitized = ProjectSummary.sanitizedProjectContext(context)
        guard sanitized != project.context else { return }
        runProjectAction(L10n.projectUpdateFailedTitle(name: project.name)) { projects in
            try await projects.setContext(project.id, context: sanitized ?? "")
        }
    }

    /// The engine keeps a project's root as it was created: the only change it takes is none.
    func setProjectRoot(_ project: ProjectSummary, directory: URL?) async throws {
        let current = project.rootDirectory.map { URL(fileURLWithPath: $0).standardizedFileURL.path }
        guard directory?.standardizedFileURL.path != current else { return }
        throw ProjectRootError.engineKeepsRoot(project: project.name)
    }

    // MARK: Main session

    /// A session of the project at its root becomes its main one (`project.update` with
    /// `main_session_id`, and the project's name, which the engine gives the new main
    /// session). The previous main session stays as a regular one. False when `config`
    /// cannot be the main one.
    @discardableResult
    func makeMainSession(_ config: SessionSnapshot) -> Bool {
        guard let projectId = config.projectId,
              let project = sidebar.projects.first(where: { $0.id == projectId }),
              project.mainSessionId != config.id,
              engineHost?.session(config.id) != nil,
              let root = project.rootDirectory,
              config.workingDirectory.standardizedFileURL.path == URL(fileURLWithPath: root).standardizedFileURL.path else {
            return false
        }
        Task { @MainActor [weak self] in
            do {
                try await self?.setEngineMainSession(projectId: projectId, sessionId: config.id, name: project.name)
            } catch {
                Logger.openPanels.error("The main session of \(project.name, privacy: .public) did not change: \(String(describing: error), privacy: .public)")
                self?.report?(SessionActionFailure(title: L10n.projectMainSessionFailedTitle(name: project.name), error: error))
            }
        }
        return true
    }

    func setEngineMainSession(projectId: UUID, sessionId: UUID, name: String?) async throws {
        guard let engineHost else { throw EngineRPCError.notConnected }
        try await engineHost.start()
        try await engineHost.hostProjects.update(projectId, name: name, main: sessionId)
    }

    // MARK: Order

    /// The sidebar's drag and drop: the new order shows at once and goes to the engine
    /// (`project.reorder`, the whole list); the engine's upserts confirm it, and a refusal
    /// puts the engine's order back.
    func moveProjects(from source: IndexSet, to destination: Int) {
        guard let engineHost else { return }
        var ids = sidebar.projects.map(\.id)
        ids.move(fromOffsets: source, toOffset: destination)
        guard ids != sidebar.projects.map(\.id) else { return }
        pendingProjectOrder = ids
        engineHost.hostProjects.onChange?()
        Task { @MainActor [weak self] in
            do {
                try await engineHost.start()
                try await engineHost.hostProjects.reorder(ids)
            } catch {
                Logger.openPanels.error("project.reorder failed: \(String(describing: error), privacy: .public)")
                self?.report?(SessionActionFailure(title: L10n.projectReorderFailedTitle, error: error))
            }
            guard let self, self.pendingProjectOrder == ids else { return }
            self.pendingProjectOrder = nil
            engineHost.hostProjects.onChange?()
        }
    }

    // MARK: Deleting

    /// `project.delete`, then `session.delete` of its main session and, with
    /// `deleteSessions`, of its other sessions. The engine keeps a deleted project's sessions,
    /// without a project, and refuses while one of them is busy (`project_busy`); folders on
    /// disk are never touched.
    func deleteProject(_ project: ProjectSummary, deleteSessions: Bool = false) {
        guard let engineHost else {
            report?(SessionActionFailure(title: L10n.projectDeleteFailedTitle(name: project.name),
                                                 message: L10n.engineNotConnectedReason))
            return
        }
        let sessions = sidebar.sessions.filter { $0.projectId == project.id && engineHost.session($0.id) != nil }
        let doomed = sessions.filter { deleteSessions || $0.id == project.mainSessionId }
        Task { @MainActor [weak self] in
            do {
                try await engineHost.start()
                try await engineHost.hostProjects.delete(project.id)
            } catch {
                Logger.openPanels.error("project.delete failed for \(project.name, privacy: .public): \(String(describing: error), privacy: .public)")
                self?.report?(SessionActionFailure(title: L10n.projectDeleteFailedTitle(name: project.name), error: error))
                return
            }
            for config in doomed { self?.deleteSession?(config) }
        }
    }
}

extension MacProjectActions {
    /// One project rpc that answers with the project: its answer goes to the mirror, and a
    /// failure to the main window's alert, with `title`.
    fileprivate func runProjectAction(_ title: String,
                                      _ call: @escaping @MainActor (HostProjects) async throws -> Void) {
        guard let engineHost else {
            report?(SessionActionFailure(title: title, message: L10n.engineNotConnectedReason))
            return
        }
        Task { @MainActor [weak self] in
            do {
                try await engineHost.start()
                try await call(engineHost.hostProjects)
            } catch {
                Logger.openPanels.error("A project action failed: \(String(describing: error), privacy: .public)")
                self?.report?(SessionActionFailure(title: title, error: error))
            }
        }
    }
}

extension ProjectSummary {
    @MainActor
    static func projectPicturePNG(from sourceURL: URL) -> Data? {
        guard let image = NSImage(contentsOf: sourceURL), image.size.width > 0, image.size.height > 0 else {
            return nil
        }
        let side: CGFloat = 256
        let scale = min(side / image.size.width, side / image.size.height)
        let drawSize = NSSize(width: image.size.width * scale, height: image.size.height * scale)
        let canvas = NSImage(size: NSSize(width: side, height: side))
        canvas.lockFocus()
        NSGraphicsContext.current?.imageInterpolation = .high
        image.draw(
            in: NSRect(x: (side - drawSize.width) / 2, y: (side - drawSize.height) / 2,
                       width: drawSize.width, height: drawSize.height),
            from: .zero, operation: .sourceOver, fraction: 1.0
        )
        canvas.unlockFocus()
        guard let tiff = canvas.tiffRepresentation else { return nil }
        return NSBitmapImageRep(data: tiff)?.representation(using: .png, properties: [:])
    }

    /// Same rules for every source (editor, MCP, iOS), which the engine applies again.
    nonisolated static func sanitizedProjectContext(_ context: String?) -> String? {
        // Control characters (a NUL truncates argv) are dropped; newlines and tabs stay.
        let cleaned = context.map { text in
            String(String.UnicodeScalarView(text.unicodeScalars.filter {
                $0 == "\n" || $0 == "\t" || !CharacterSet.controlCharacters.contains($0)
            }))
        }
        let trimmed = cleaned?.trimmingCharacters(in: .whitespacesAndNewlines).prefix(Self.maxContextLength)
        return (trimmed?.isEmpty ?? true) ? nil : trimmed.map(String.init)
    }
}

@MainActor
enum MacProjectPictures {
    // MARK: Pictures

    /// The folder where the engine's project pictures are kept, as PNGs named
    /// `<project id>-<hash>.png`.
    static var projectPicturesFolder: URL? {
        FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first?
            .appendingPathComponent("KoeCode/ProjectIcons", isDirectory: true)
    }

    private static func picturePath(_ id: UUID, hash: String) -> URL? {
        projectPicturesFolder?.appendingPathComponent("\(id.uuidString)-\(hash).png")
    }

    static func read(_ id: UUID, hash: String) -> Data? {
        guard let path = picturePath(id, hash: hash)?.path else { return nil }
        return ProjectIconCache.data(at: path)
    }

    static func save(_ id: UUID, hash: String, data: Data) {
        guard let folder = projectPicturesFolder, let destination = picturePath(id, hash: hash) else { return }
        do {
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            try data.write(to: destination, options: .atomic)
            removeCachedPictures(of: id, except: destination.lastPathComponent)
        } catch {
            Logger.engine.error("Could not cache the project image: \(String(describing: error), privacy: .public)")
        }
    }

    static func removeCachedPictures(of id: UUID, except kept: String?) {
        guard let folder = Self.projectPicturesFolder,
              let names = try? FileManager.default.contentsOfDirectory(atPath: folder.path) else { return }
        for name in names where name.hasPrefix(id.uuidString) && name != kept {
            try? FileManager.default.removeItem(at: folder.appendingPathComponent(name))
        }
    }
}

/// The engine keeps a project's root as the project was created with it.
enum ProjectRootError: LocalizedError {
    case engineKeepsRoot(project: String)

    var errorDescription: String? {
        switch self {
        case .engineKeepsRoot(let project): return L10n.projectRootKeptByEngine(project: project)
        }
    }
}
