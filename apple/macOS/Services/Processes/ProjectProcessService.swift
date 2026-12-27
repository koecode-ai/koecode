// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The processes of every project, kept and run by the engine: their definitions and states are read
// and written through the project's `EngineProcessSource`. The panel and the chips come here.

import Foundation
import KoeWire

@MainActor
final class ProjectProcessService {
    let projectData: EngineProjectData

    /// A process changed (definition or state): the status bar is due.
    var onChange: (() -> Void)?

    init(projectData: EngineProjectData) {
        self.projectData = projectData
        projectData.onProcessesChanged = { [weak self] _ in self?.onChange?() }
    }

    func engineSource(for projectId: UUID) -> EngineProcessSource {
        projectData.processes(for: projectId)
    }

    // MARK: - Reading

    /// What the panel, the chips and the sidebar show.
    func summaries(for projectId: UUID) -> [ProjectProcessSummary] {
        engineSource(for: projectId).summaries
    }

    func state(of processId: UUID, in projectId: UUID) -> ProjectProcessState {
        engineSource(for: projectId).state(of: processId)
    }

    /// The latest output lines of a process as plain text.
    func outputTail(of processId: UUID, in projectId: UUID, lines: Int) async -> Result<[String], ProjectProcessError> {
        do {
            return .success(try await engineSource(for: projectId).output(processId, lines: lines).lines)
        } catch {
            return .failure(EngineProcessWire.error(error))
        }
    }

    // MARK: - Operations

    /// Creates the process, or replaces the one with the same id.
    func save(_ process: ProjectProcess, in projectId: UUID) async -> Result<ProjectProcess, ProjectProcessError> {
        let cleaned: ProjectProcess
        switch Self.cleaned(process) {
        case .success(let value): cleaned = value
        case .failure(let error): return .failure(error)
        }
        do {
            let result = try await engineSource(for: projectId).define(cleaned)
            return EngineProcessWire.definition(result.process).map { .success($0) } ?? .success(cleaned)
        } catch {
            return .failure(EngineProcessWire.error(error))
        }
    }

    func remove(_ processId: UUID, from projectId: UUID) async -> ProjectProcessError? {
        do {
            try await engineSource(for: projectId).remove(processId)
            return nil
        } catch {
            return EngineProcessWire.error(error)
        }
    }

    func start(_ processId: UUID, in projectId: UUID) async -> Result<Void, ProjectProcessError> {
        do {
            _ = try await engineSource(for: projectId).start(processId)
            return .success(())
        } catch {
            return .failure(EngineProcessWire.error(error))
        }
    }

    func stop(_ processId: UUID, in projectId: UUID) async -> ProjectProcessError? {
        do {
            try await engineSource(for: projectId).stop(processId)
            return nil
        } catch {
            return EngineProcessWire.error(error)
        }
    }

    func restart(_ processId: UUID, in projectId: UUID) async -> Result<Void, ProjectProcessError> {
        do {
            try await engineSource(for: projectId).restart(processId)
            return .success(())
        } catch {
            return .failure(EngineProcessWire.error(error))
        }
    }

    /// Start when stopped, stop when running: the status bar's one button.
    func toggle(_ processId: UUID, in projectId: UUID) async -> Result<Void, ProjectProcessError> {
        if state(of: processId, in: projectId).isAlive {
            if let error = await stop(processId, in: projectId) { return .failure(error) }
            return .success(())
        }
        return await start(processId, in: projectId)
    }

    // MARK: - Helpers

    /// Trimmed, empty folder and URL as none, and the checks the editor makes before saving.
    static func cleaned(_ process: ProjectProcess) -> Result<ProjectProcess, ProjectProcessError> {
        var cleaned = process
        cleaned.name = process.name.trimmingCharacters(in: .whitespacesAndNewlines)
        cleaned.command = process.command.trimmingCharacters(in: .whitespacesAndNewlines)
        cleaned.folder = nonEmpty(process.folder)
        cleaned.url = nonEmpty(process.url)
        guard !cleaned.name.isEmpty else { return .failure(.nameRequired) }
        guard !cleaned.command.isEmpty else { return .failure(.commandRequired) }
        return .success(cleaned)
    }

    private static func nonEmpty(_ value: String?) -> String? {
        guard let trimmed = value?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmed.isEmpty else { return nil }
        return trimmed
    }
}
