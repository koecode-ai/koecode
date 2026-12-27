// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

// The processes of a project on the engine: the definitions and live state
// `process.list` gives, kept current by `process.*` events, and the panel's and the chips'
// actions as `process.*` calls. The engine runs them. The app's
// types (`ProjectProcess`, `ProjectProcessState`) shadow KoeWire's here; the engine's are
// written `KoeWire.…`.

/// The rules of one project's process list on the engine. `process.list` carries no `seq`:
/// each process has its own `rev`, and the highest one seen wins (the engine's event-order rule).
/// The events are followed from before the list is asked for, so none is lost while it is in
/// flight; the ones older than the list lose by their `rev`.
nonisolated struct EngineProcessList: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.processUpsert, .processRemoved]

    /// The project, as the engine writes it (lower case).
    let projectID: String
    /// In the engine's order: by creation.
    private(set) var processes: [KoeWire.ProjectProcess] = []

    init(projectId: UUID) {
        projectID = EngineID.wire(projectId)
    }

    mutating func load(_ processes: [KoeWire.ProjectProcess]) {
        self.processes = processes.filter { isOurs($0.projectID) }
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineProcessList, events: AsyncStream<EngineEvent>) {
        let events = await client.events(Self.eventTypes)
        let result = try await client.call(RPCMethods.ProcessList.self, .init(projectID: projectID))
        var loaded = self
        loaded.load(result.processes)
        return (loaded, events)
    }

    private func isOurs(_ projectID: String) -> Bool {
        projectID.lowercased() == self.projectID
    }

    /// Keeps `process` unless the list holds the same process at a later (or the same) `rev`.
    mutating func merge(_ process: KoeWire.ProjectProcess) -> EngineMirrorOutcome {
        guard isOurs(process.projectID) else { return .unchanged }
        if let index = processes.firstIndex(where: { $0.id.lowercased() == process.id.lowercased() }) {
            guard process.rev > processes[index].rev else { return .unchanged }
            processes[index] = process
        } else {
            processes.append(process)
        }
        return .changed
    }

    mutating func remove(_ processID: String) -> EngineMirrorOutcome {
        let before = processes.count
        processes.removeAll { $0.id.lowercased() == processID.lowercased() }
        return processes.count == before ? .unchanged : .changed
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        switch event.message {
        case .processUpsert(let upsert):
            return merge(upsert.process)
        case .processRemoved(let removed):
            guard isOurs(removed.projectID) else { return .unchanged }
            return remove(removed.processID)
        default:
            return .unchanged
        }
    }
}

// MARK: - Wire ↔ app

enum EngineProcessWire {
    static func state(_ wire: KoeWire.ProjectProcess) -> ProjectProcessState {
        switch wire.state {
        case .running: return .running
        case .stopping: return .stopping
        case .stopped: return .stopped
        case .exited: return .exited(Int32(truncatingIfNeeded: wire.exitCode ?? 0))
        case .failed:
            let code = Int32(truncatingIfNeeded: wire.exitCode ?? -1)
            return .exited(code == 0 ? -1 : code)
        case .idle, .unknown: return .idle
        }
    }

    static func summary(_ wire: KoeWire.ProjectProcess) -> ProjectProcessSummary? {
        guard let id = EngineID.app(wire.id) else {
            Logger.engine.error("Engine process this app cannot show: \(wire.id, privacy: .public)")
            return nil
        }
        return ProjectProcessSummary(id: id, name: wire.name, command: wire.command, folder: wire.folder,
                                     url: wire.url, state: state(wire))
    }

    static func definition(_ wire: KoeWire.ProjectProcess) -> ProjectProcess? {
        guard let id = EngineID.app(wire.id) else { return nil }
        return ProjectProcess(id: id, name: wire.name, command: wire.command, folder: wire.folder, url: wire.url,
                              createdAt: EngineTaskWire.date(wire.createdAt))
    }

    /// An engine error as the app's own: the engine's process errors have the same
    /// meaning and texts as `ProjectProcessError`; anything else keeps the engine's words.
    static func error(_ error: Error) -> ProjectProcessError {
        guard case .engine(let engine) = error as? EngineRPCError else {
            return .engine(message: EngineDataError.message(error))
        }
        let argument = { (name: String) -> String in
            if case .string(let value)? = engine.detail?.args?[name] { return value }
            return ""
        }
        switch engine.detail?.code {
        case "process_error_name_required": return .nameRequired
        case "process_error_command_required": return .commandRequired
        case "process_error_name_taken": return .nameTaken(argument("name"))
        case "process_error_no_root": return .noRoot
        case "process_error_folder_missing": return .folderMissing(argument("folder"))
        case "process_error_launch": return .launchFailed(argument("command"))
        default: return .engine(message: EngineDataError.reason(of: engine))
        }
    }
}

// MARK: - The source

/// The processes of one project on the engine, for every consumer of the app:
/// the processes panel and the chips. Nothing is written to the project's
/// `processes` of the app's `Project`.
@MainActor @Observable
final class EngineProcessSource {
    let projectId: UUID
    private(set) var status: EngineDataStatus = .loading
    /// The engine's processes, by creation.
    private(set) var processes: [KoeWire.ProjectProcess] = []
    /// What the panel, the chips and the iPhone show.
    private(set) var summaries: [ProjectProcessSummary] = []
    /// Whether a `process.list` has been loaded since the source started.
    private(set) var isLoaded = false

    /// The list or a state changed: the iPhone needs a new `sessions`.
    @ObservationIgnored var onChange: (() -> Void)?

    @ObservationIgnored private let engine: EngineClientProvider
    @ObservationIgnored private let worker = EngineMirrorWorker()
    @ObservationIgnored private let reloads: AsyncStream<Void>.Continuation
    /// The list as the loop and the writes left it.
    @ObservationIgnored private var list: EngineProcessList

    init(projectId: UUID, engine: @escaping EngineClientProvider) {
        self.projectId = projectId
        self.engine = engine
        let (reloadStream, reloads) = AsyncStream.makeStream(of: Void.self, bufferingPolicy: .bufferingNewest(1))
        self.reloads = reloads
        let rules = EngineProcessList(projectId: projectId)
        list = rules
        worker.start { [weak self] in
            await EngineMirrorLoop.run(rules, engine: engine, reloads: reloadStream) { [weak self] update in
                await self?.receive(update)
            }
        }
    }

    deinit {
        worker.cancel()
    }

    /// Stops following the engine (the project left it).
    func stop() {
        worker.cancel()
        reloads.finish()
    }

    func reload() {
        reloads.yield()
    }

    func process(_ id: UUID) -> KoeWire.ProjectProcess? {
        processes.first { EngineID.app($0.id) == id }
    }

    /// The engine's `rev` of a process: it changes with its definition or its state.
    func revision(of id: UUID) -> Int64? {
        process(id)?.rev
    }

    func state(of id: UUID) -> ProjectProcessState {
        process(id).map(EngineProcessWire.state) ?? .idle
    }

    /// By id, else by name regardless of case (the app's MCP `process` argument).
    func find(_ query: String) -> KoeWire.ProjectProcess? {
        if let id = EngineID.app(query) { return process(id) }
        return processes.first { $0.name.caseInsensitiveCompare(query) == .orderedSame }
    }

    private func receive(_ update: EngineMirrorUpdate<EngineProcessList>) {
        switch update {
        case .list(let fresh):
            isLoaded = true
            // Replaced, not merged with what the writes stored: `rev` is the engine run's
            // own counter and starts again when the engine restarts.
            publish(fresh)
        case .status(let status):
            if self.status != status { self.status = status }
        }
    }

    private func publish(_ fresh: EngineProcessList) {
        list = fresh
        guard fresh.processes != processes else { return }
        processes = fresh.processes
        summaries = fresh.processes.compactMap(EngineProcessWire.summary)
        onChange?()
    }

    /// What a write returned, shown at once; its event brings the same.
    private func stored(_ process: KoeWire.ProjectProcess) {
        var fresh = list
        if fresh.merge(process) == .changed { publish(fresh) }
    }

    private var projectID: String { EngineID.wire(projectId) }

    // MARK: Engine calls

    /// `process.list` now.
    func list() async throws -> [KoeWire.ProjectProcess] {
        let client = try await engine()
        return try await client.call(RPCMethods.ProcessList.self, .init(projectID: projectID)).processes
    }

    /// `process.define`: creates the process with the app's id, or changes the one with it.
    func define(_ process: ProjectProcess) async throws -> ProcessDefineResult {
        let client = try await engine()
        let result = try await client.call(RPCMethods.ProcessDefine.self, .init(
            projectID: projectID, processID: EngineID.wire(process.id), name: process.name,
            command: process.command, folder: process.folder, url: process.url))
        stored(result.process)
        return result
    }

    func start(_ id: UUID) async throws -> ProcessStartResult {
        let client = try await engine()
        let result = try await client.call(RPCMethods.ProcessStart.self,
                                           .init(projectID: projectID, processID: EngineID.wire(id)))
        stored(result.process)
        return result
    }

    /// Answers once the process ended (the engine waits for it, as the app does).
    @discardableResult
    func stop(_ id: UUID) async throws -> KoeWire.ProjectProcess {
        let client = try await engine()
        let result = try await client.call(RPCMethods.ProcessStop.self,
                                           .init(projectID: projectID, processID: EngineID.wire(id)),
                                           timeout: .seconds(30))
        stored(result.process)
        return result.process
    }

    @discardableResult
    func restart(_ id: UUID) async throws -> KoeWire.ProjectProcess {
        let client = try await engine()
        let result = try await client.call(RPCMethods.ProcessRestart.self,
                                           .init(projectID: projectID, processID: EngineID.wire(id)),
                                           timeout: .seconds(30))
        stored(result.process)
        return result.process
    }

    func remove(_ id: UUID) async throws {
        let client = try await engine()
        _ = try await client.call(RPCMethods.ProcessRemove.self,
                                  .init(projectID: projectID, processID: EngineID.wire(id)),
                                  timeout: .seconds(30))
        var fresh = list
        if fresh.remove(EngineID.wire(id)) == .changed { publish(fresh) }
    }

    /// `process.output`: its latest lines as plain text (at most what fits in a frame).
    func output(_ id: UUID, lines: Int = 100) async throws -> ProcessOutputResult {
        let client = try await engine()
        let result = try await client.call(RPCMethods.ProcessOutput.self, .init(
            projectID: projectID, processID: EngineID.wire(id), lines: Int64(min(max(lines, 1), 1_000))))
        stored(result.process)
        return result
    }

    func outputLines(_ id: UUID, lines: Int = 100) async throws -> [String] {
        try await output(id, lines: lines).lines
    }

}
