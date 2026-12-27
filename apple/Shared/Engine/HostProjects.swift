// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

/// One project mirror per client. RPC replies may precede the matching upsert.
@MainActor
@Observable
final class HostProjects {
    private(set) var list = EngineProjectList()
    private(set) var loaded = false
    private(set) var status: EngineDataStatus = .loading
    var onChange: (() -> Void)?
    var onStatus: (() -> Void)?
    private var projectsAhead: [String: KoeWire.Project] = [:]
    private var connection: EngineClient?
    private let worker = EngineMirrorWorker()
    private var isStopped = false

    func stop() {
        isStopped = true
        connection = nil
        worker.cancel()
        onChange = nil
        onStatus = nil
    }

    func start(_ client: EngineClient) {
        connection = client
        worker.start { [weak self] in
            let (reloads, _) = AsyncStream.makeStream(of: Void.self)
            await EngineMirrorLoop.run(EngineProjectList(), engine: { client }, reloads: reloads) { [weak self] update in
                await self?.apply(update)
            }
        }
    }

    private func apply(_ update: EngineMirrorUpdate<EngineProjectList>) {
        guard !isStopped else { return }
        if case .status(let status) = update {
            if self.status != status { self.status = status }
            onStatus?()
            return
        }
        guard case .list(var list) = update else { return }
        // A newer copy an rpc's answer brought stays until its upsert reaches the list.
        for (key, project) in projectsAhead {
            if let mirrored = list.projects[key], mirrored.rev >= project.rev {
                projectsAhead[key] = nil
            } else {
                _ = list.adopt(project)
            }
        }
        guard !loaded || list != self.list else { return }
        self.list = list
        loaded = true
        onChange?()
    }

    /// The project an rpc answered with, in the list before its `project.upsert` arrives.
    func adopt(_ project: KoeWire.Project) {
        guard !isStopped, self.list.adopt(project) == .changed else { return }
        projectsAhead[project.id.lowercased()] = project
        onChange?()
    }

    /// A project `project.delete` removed, out of the list before its `project.removed` arrives.
    func forgetProject(_ id: UUID) {
        let key = EngineID.wire(id)
        projectsAhead[key] = nil
        guard self.list.remove(key) == .changed else { return }
        onChange?()
    }

    private var client: EngineClient {
        get throws {
            guard let connection, !isStopped else { throw EngineRPCError.notConnected }
            return connection
        }
    }

    func create(id: UUID = UUID(), name: String, folder: String, color: String?, icon: String?,
                agent: String?, model: String?, mainSession: ProjectMainSession) async throws -> ProjectCreateResult {
        let result = try await client.call(RPCMethods.ProjectCreate.self, .init(
            id: EngineID.wire(id), name: name, rootDirectory: folder, color: color, icon: icon, agent: agent, model: model,
            mainSession: mainSession))
        adopt(result.project)
        return result
    }

    func update(_ id: UUID, name: String? = nil, color: String? = nil, icon: String? = nil,
                agent: String? = nil, model: String? = nil, main: UUID? = nil) async throws {
        adopt(try await client.call(RPCMethods.ProjectUpdate.self, .init(
            projectID: EngineID.wire(id), name: name, color: color, icon: icon,
            agent: agent, model: model, mainSessionID: main.map(EngineID.wire))).project)
    }

    func setImage(_ id: UUID, data: Data?) async throws {
        adopt(try await client.call(RPCMethods.ProjectSetImage.self,
                                    .init(projectID: EngineID.wire(id), data: data)).project)
    }

    func setContext(_ id: UUID, context: String) async throws {
        adopt(try await client.call(RPCMethods.ProjectSetContext.self,
                                    .init(projectID: EngineID.wire(id), context: context)).project)
    }

    func reorder(_ ids: [UUID]) async throws {
        let others = list.sorted.map(\.id).filter { EngineID.app($0) == nil }
        let result = try await client.call(RPCMethods.ProjectReorder.self,
                                           .init(projectIDs: ids.map(EngineID.wire) + others))
        for project in result.projects { adopt(project) }
    }

    func delete(_ id: UUID) async throws {
        _ = try await client.call(RPCMethods.ProjectDelete.self, .init(projectID: EngineID.wire(id)))
        forgetProject(id)
    }
    /// The projects' pictures (`project.image`), by project, with the hash of `Project.image`
    /// they are: asked again only when the hash changes.
    @ObservationIgnored private var projectPictures: [UUID: (hash: String, data: Data)] = [:]
    /// The pictures being asked for, by project, with the hash asked for.
    @ObservationIgnored private var picturesInFlight: [UUID: String] = [:]
    var cachedImage: ((UUID, String) -> Data?)?
    var saveImage: ((UUID, String, Data) -> Void)?

    // MARK: Pictures

    /// The project's picture as this host has it, or nil while it is asked for (and when the
    /// project has none): the row shows its icon until the bytes come.
    func picture(of project: KoeWire.Project) -> Data? {
        guard let id = EngineID.app(project.id) else { return nil }
        guard let image = project.image else {
            picturesInFlight[id] = nil
            projectPictures.removeValue(forKey: id)
            return nil
        }
        if let cached = projectPictures[id], cached.hash == image.hash { return cached.data }
        if let data = cachedImage?(id, image.hash) {
            projectPictures[id] = (image.hash, data)
            return data
        }
        fetchPicture(id, hash: image.hash)
        return nil
    }

    /// `project.image`, once per hash; the project shows it with the next sync.
    private func fetchPicture(_ id: UUID, hash: String) {
        guard picturesInFlight[id] != hash else { return }
        picturesInFlight[id] = hash
        guard let client = connection else { return }
        Task { @MainActor [weak self] in
            let result = try? await client.call(RPCMethods.ProjectImage.self, .init(projectID: EngineID.wire(id)))
            guard let self, !self.isStopped, self.picturesInFlight[id] == hash else { return }
            self.picturesInFlight.removeValue(forKey: id)
            guard let result, result.image.hash == hash else {
                Logger.engine.info("project.image failed for \(id.uuidString, privacy: .public)")
                return
            }
            self.projectPictures[id] = (result.image.hash, result.data)
            self.saveImage?(id, hash, result.data)
            self.onChange?()
        }
    }
}
