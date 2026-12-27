// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

/// Everything the cut-over touches, injected: the app wires its own services, the
/// tests a harness engine, the test host's defaults and a fixture identity.
@MainActor
struct CutOverEnvironment {
    /// The engine's connection (`EngineService.engine()` in the app); a throw fails step 1.
    var engine: () async throws -> EngineClient
    /// The app's defaults suite: the stored projects and sessions are read from it and the
    /// marker (`EngineLaunch.markerKey`) is written to it. Nothing else in it is written.
    var defaults: UserDefaults
    var identity: CutOverIdentitySource
    /// The cut-over's own folder in the app's data folder (`CutOverJournal`): what an attempt
    /// keeps there tells a later launch it was cut short.
    var stateFolder: URL
    /// «Koe on the engine» (the single point that does it, `MacOpenPanels.ensureEngineKoe`).
    var ensureKoe: () async throws -> Void
    var rpcTimeout: Duration = .seconds(30)
    #if DEBUG
    /// The tests' seam: one failure or cut at one point.
    var fault: CutOverFault?
    #endif
}

/// The cut-over: the old app's data moves to
/// the engine once, before any session starts, in five steps (`CutOverStep`). Each step can run
/// again over what an earlier attempt left, finished or cut short.
///
/// The app runs on the engine whatever comes of it: there is no old
/// runtime to go back to, so a failure undoes nothing. The app tells the user, leaves the
/// marker unwritten and the next launch runs the steps again over what this one left, but for
/// what it already imported.
@MainActor
final class CutOverService {
    let environment: CutOverEnvironment
    private(set) var result = CutOverResult()

    init(environment: CutOverEnvironment) {
        self.environment = environment
    }

    var journal: CutOverJournal { CutOverJournal(folder: environment.stateFolder) }

    /// One attempt of the five steps. Never throws: the result says what was done and what
    /// failed.
    func run() async -> CutOverResult {
        reset()
        let started = ContinuousClock.now
        Logger.cutOver.info("Cut-over: starting")

        do {
            let client = try await perform(.legacyImport) { try await self.importAll() }
            try await perform(.identity) {
                try self.journal.begin()
                try await self.handOverIdentity(client)
            }
            try await perform(.koe) { try await self.makeKoe() }
            try await perform(.handOver) { try await self.handOverRuntime(client) }
            // The journal goes before the marker: an app that quits between the two runs the
            // cut-over again, and a launch after the marker never looks at the journal.
            try await perform(.marker) {
                self.clearJournal()
                EngineLaunch.markDone(in: self.environment.defaults)
            }
            Logger.cutOver.info("Cut-over: done in \(String(describing: ContinuousClock.now - started), privacy: .public)")
        } catch is CutOverAbandoned {
            result.abandoned = true
            Logger.cutOver.info("Cut-over: cut short on purpose (tests' seam), nothing undone")
        } catch {
            let failure = error as? CutOverFailure ?? CutOverFailure(step: .legacyImport, reason: String(describing: error))
            result.failure = failure
            Logger.cutOver.error("Cut-over failed at \(failure.description, privacy: .public); the app stays on the engine and it runs again at the next launch")
        }
        logSummary()
        return result
    }

    private func reset() {
        result = CutOverResult()
    }

    private func clearJournal() {
        do {
            try journal.clear()
        } catch {
            Logger.cutOver.error("Cut-over: cannot remove \(self.environment.stateFolder.path, privacy: .public): \(error.localizedDescription, privacy: .public)")
        }
    }

    /// One line per step with its outcome and one on the keychain key, at a level the
    /// log keeps, so `log show` finds them after the launch.
    private func logSummary() {
        for line in result.summary {
            if line.isProblem {
                Logger.cutOver.error("\(line.text, privacy: .public)")
            } else {
                Logger.cutOver.notice("\(line.text, privacy: .public)")
            }
        }
    }

    /// Closes every engine session that is running or starting, Koe's included, before step 1,
    /// so that `legacy.import` does not answer `conflict` over what an earlier attempt or launch
    /// left running. One that cannot be
    /// closed does not stop the others: every one is tried, and the ones that
    /// failed are thrown together at the end.
    private func closeRunningEngineSessions(_ client: EngineClient) async throws {
        let sessions = try await client.call(RPCMethods.SessionList.self, .init(),
                                             timeout: environment.rpcTimeout).sessions
        var problems: [String] = []
        for session in sessions where session.status != .stopped {
            do {
                _ = try await client.call(RPCMethods.SessionClose.self, .init(sessionID: session.id),
                                          timeout: environment.rpcTimeout)
                result.closedEngineSessions.append(session.id)
                Logger.cutOver.info("Cut-over: closed the engine session \(session.id, privacy: .public) (\(session.name, privacy: .public))")
            } catch {
                let problem = "cannot close the engine session \(session.id) (\(session.name)): \(error)"
                problems.append(problem)
                Logger.cutOver.error("Cut-over: \(problem, privacy: .public)")
            }
        }
        if !problems.isEmpty { throw CutOverSessionsNotClosed(problems: problems) }
    }

    // MARK: Steps

    /// Runs one step and maps its error to a `CutOverFailure` naming it; its outcome goes to
    /// the log in the run's summary.
    private func perform<T>(_ step: CutOverStep, _ body: () async throws -> T) async throws -> T {
        do {
            try checkpoint(.start(step), in: step)
            let value = try await body()
            try checkpoint(.end(step), in: step)
            result.completed.append(step)
            return value
        } catch let abandoned as CutOverAbandoned {
            result.abandonedAt = step
            throw abandoned
        } catch {
            let reason = (error as? CutOverFailure)?.reason ?? String(describing: error)
            throw CutOverFailure(step: step, reason: reason)
        }
    }

    /// Step 1: `legacy.import` of every project the app stored, then the global
    /// layers. A source the engine could not read is noted and does not fail the step. An import
    /// replaces the engine's copy, where the user works since the first attempt: what an
    /// earlier attempt imported is not imported again, and with nothing left no session is closed.
    private func importAll() async throws -> EngineClient {
        let client = try await environment.engine()
        let journal = journal
        // Past step 1, everything was imported.
        guard !journal.isPending else { return client }
        let imported = try journal.imported()
        let projects = try storedProjects().filter { !imported.contains(EngineID.wire($0.id)) }
        let needsGlobal = !imported.contains(CutOverJournal.globalImport)
        guard needsGlobal || !projects.isEmpty else { return client }
        try await closeRunningEngineSessions(client)
        for project in projects {
            let answer = try await client.call(RPCMethods.LegacyImport.self,
                                               .init(projectID: EngineID.wire(project.id)),
                                               timeout: environment.rpcTimeout)
            note(answer, projectId: project.id)
            try journal.noteImported(EngineID.wire(project.id))
        }
        guard needsGlobal else { return client }
        let global = try await client.call(RPCMethods.LegacyImport.self, .init(global: true),
                                           timeout: environment.rpcTimeout)
        note(global, projectId: nil)
        try journal.noteImported(CutOverJournal.globalImport)
        return client
    }

    private func note(_ answer: LegacyImportResult, projectId: UUID?) {
        result.imports.append(.init(projectId: projectId, counts: answer.imported))
        let what = projectId.map { "project \($0.uuidString)" } ?? "global"
        for failure in answer.failed ?? [] {
            result.unreadableSources.append(failure.source)
            Logger.cutOver.warning("Cut-over: legacy.import (\(what, privacy: .public)) could not read \(failure.source, privacy: .public): \(failure.error, privacy: .public)")
        }
        if answer.mainSessionMissing == true {
            Logger.cutOver.warning("Cut-over: \(what, privacy: .public) was imported without its main session")
        }
    }

    /// Step 2: the app's key, certificate and `trusted_devices.json` go to the
    /// engine; without an exportable key, a new identity without devices.
    private func handOverIdentity(_ client: EngineClient) async throws {
        let source = environment.identity
        let identity: CutOverIdentity
        var devices: Data?
        switch source.exportIdentity() {
        case .exported(let key, let certificate):
            result.hadIdentity = true
            result.keyExported = true
            identity = CutOverIdentity(privateKey: key, certificateDER: certificate)
            devices = try source.trustedDevicesFile()
            result.pairedDevices = CutOverResult.pairedDeviceCount(in: devices)
        case .none:
            result.keyExported = false
            identity = try CutOverIdentity.fresh(commonName: source.freshIdentityCommonName)
            result.pairedDevices = CutOverResult.pairedDeviceCount(in: try? source.trustedDevicesFile())
            // After a signing team change the old key can be invisible even
            // though the trusted devices still identify a previous pairing.
            result.hadIdentity = result.hadPairedDevices
            if result.hadPairedDevices {
                result.keyExportProblem = "The identity for the paired devices is unavailable"
            }
        case .notExportable(let reason):
            result.hadIdentity = true
            result.keyExported = false
            result.keyExportProblem = reason
            identity = try CutOverIdentity.fresh(commonName: source.freshIdentityCommonName)
            // Not handed over (they were paired with the old key), only counted for the notice.
            result.pairedDevices = CutOverResult.pairedDeviceCount(in: try? source.trustedDevicesFile())
        }
        let answer = try await client.call(RPCMethods.IdentityImport.self,
                                           .init(privateKey: identity.privateKey,
                                                 certificate: identity.certificateDER,
                                                 appTrustedDevices: devices),
                                           timeout: environment.rpcTimeout)
        result.importedEngineID = answer.engineID
        result.tcp = answer.tcp
        Logger.cutOver.info("Cut-over: identity.import gave engine \(answer.engineID, privacy: .public), \(answer.devices) devices (the app had \(self.result.pairedDevices ?? 0) paired), tcp \(String(describing: answer.tcp.state), privacy: .public)")
    }

    /// Step 3: Koe on the engine. With no agent that can run it (`unavailable`: none installed,
    /// or none signed in) there is nothing of the old app left to move, so the cut-over goes on;
    /// every launch asks for Koe again (`MacOSServices.prepareEngineAtLaunch`) and its band
    /// says what it needs meanwhile.
    private func makeKoe() async throws {
        do {
            try await environment.ensureKoe()
        } catch EngineRPCError.engine(let error) where error.code == .unavailable {
            Logger.cutOver.warning("Cut-over: no agent can run Koe yet, it is made once one can: \(error.message, privacy: .public)")
        }
    }

    /// Step 4: the old app's hooks out of every folder, and the engine with the identity its
    /// TCP port needs. Each folder's settings are copied to the journal before they change, so
    /// the user can recover them.
    private func handOverRuntime(_ client: EngineClient) async throws {
        let journal = journal
        for folder in try hookFolders() {
            var copy: URL?
            let removal = CutOverAppHooks.remove(fromFolder: folder) { original in
                copy = try journal.saveHookBackup(.init(folder: folder, original: original))
            }
            switch removal {
            case .removed:
                result.hooksRemovedFrom.append(folder)
                try checkpoint(.afterHooksRemoved(count: result.hooksRemovedFrom.count), in: .handOver)
            case .untouched:
                break
            case .skipped(let reason):
                // Saved but not written: nothing of the folder's to put back.
                if let copy { try? FileManager.default.removeItem(at: copy) }
                result.skippedFolders.append(.init(folder: folder, reason: reason))
                Logger.cutOver.warning("Cut-over: hooks left in \(folder.path, privacy: .public): \(reason, privacy: .public)")
            }
        }
        Logger.cutOver.info("Cut-over: the app's hooks are out of \(self.result.hooksRemovedFrom.count) folders")

        // `identity.import` already tried the port once. Off is the user's setting, and an address
        // another program has is told in the settings: running the cut-over again helps neither.
        let status = try await client.call(RPCMethods.EngineTcpStatus.self, .init(), timeout: .seconds(5)).tcp
        result.tcp = status
        guard status.state != .awaitingIdentity else {
            throw CutOverFailure(step: .handOver, reason: "the engine does not have the app's identity")
        }
        Logger.cutOver.info("Cut-over: the engine's TCP port is \(String(describing: status.state), privacy: .public) \(status.address ?? "", privacy: .public)")
    }

    // MARK: What the app has

    private func storedProjects() throws -> [LegacyProject] {
        guard let data = environment.defaults.data(forKey: SessionStore.projectsDefaultsKey) else { return [] }
        do {
            return try JSONDecoder().decode([LegacyProject].self, from: data)
        } catch {
            throw CutOverFailure(step: .legacyImport, reason: "the stored projects cannot be read: \(error)")
        }
    }

    private func savedSessions() throws -> [LegacySessionConfig] {
        guard let data = environment.defaults.data(forKey: SessionStore.sessionsDefaultsKey) else { return [] }
        do {
            return try JSONDecoder().decode([LegacySessionConfig].self, from: data)
        } catch {
            throw CutOverFailure(step: .handOver, reason: "savedSessions cannot be read: \(error)")
        }
    }

    /// The folder of every saved session (Koe's included) and every project's root, once each.
    private func hookFolders() throws -> [URL] {
        var seen: Set<String> = []
        var folders: [URL] = []
        func add(_ url: URL) {
            let folder = url.standardizedFileURL
            if seen.insert(folder.path).inserted { folders.append(folder) }
        }
        for session in try savedSessions() { add(session.workingDirectory) }
        for project in try storedProjects() {
            guard let root = project.rootDirectory, !root.isEmpty else { continue }
            add(URL(fileURLWithPath: NSString(string: root).expandingTildeInPath, isDirectory: true))
        }
        return folders
    }

    // MARK: The tests' seam

    private func checkpoint(_ point: CutOverCheckpoint, in step: CutOverStep) throws {
        #if DEBUG
        guard let fault = environment.fault, fault.point == point else { return }
        switch fault.kind {
        case .fail: throw CutOverFailure(step: step, reason: "injected failure at \(point)")
        case .abandon: throw CutOverAbandoned()
        }
        #endif
    }
}

/// The tests' seam cut the run short.
struct CutOverAbandoned: Error {}

/// Some of the engine's sessions could not be closed; the others were.
struct CutOverSessionsNotClosed: Error, CustomStringConvertible {
    let problems: [String]

    var description: String { problems.joined(separator: "; ") }
}
