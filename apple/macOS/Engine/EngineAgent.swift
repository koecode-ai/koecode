// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import ServiceManagement

/// The registration of the engine's launchd agent, as `SMAppService.Status` gives it.
nonisolated enum EngineAgentStatus: Sendable, Equatable {
    case notRegistered
    case enabled
    case requiresApproval
    case notFound
}

/// The only door to `SMAppService` for the engine's agent: `EngineService`
/// speaks this protocol, the app gives it `SystemEngineAgent`, the tests a double. Under the
/// test host the app never builds `SystemEngineAgent` (`EngineAgents.forThisProcess`), so no
/// test registers or unregisters a real agent.
///
/// `SMAppService` does not notify changes: callers read `status` again when it may have
/// changed (the app coming to the front, the settings section appearing).
nonisolated protocol EngineAgentRegistering: AnyObject, Sendable {
    var status: EngineAgentStatus { get }
    func register() throws
    func unregister() async throws
    func openSystemSettingsLoginItems()
    func startIfNeeded() async throws -> pid_t?
    /// Stops the engine launchd runs and starts it again from the plist's binary (the
    /// bundle's): how an engine that shares no protocol line with the app gets replaced.
    func restartRunningEngine() async throws
}

extension EngineAgentRegistering {
    nonisolated func startOrReregisterIfMissing() async throws -> pid_t? {
        do {
            return try await startIfNeeded()
        } catch let failure as SystemEngineAgent.RestartFailure where failure.exitStatus == 113 {
            // After a reinstall SMAppService can still report enabled while launchd has
            // no such service. Clear the stale registration first. RunAtLoad starts it.
            try? await unregister()
            try register()
            return nil
        }
    }
}

/// `SMAppService.agent(plistName: "ai.koecode.engine.plist")`, the plist the app bundles
/// in `Contents/Library/LaunchAgents`.
nonisolated final class SystemEngineAgent: EngineAgentRegistering, @unchecked Sendable {
    static let plistName = "ai.koecode.engine.plist"
    /// The plist's `Label`: what `launchctl print gui/<uid>/…` names.
    static let label = "ai.koecode.engine"

    private let service = SMAppService.agent(plistName: SystemEngineAgent.plistName)

    var status: EngineAgentStatus {
        switch service.status {
        case .notRegistered: return .notRegistered
        case .enabled: return .enabled
        case .requiresApproval: return .requiresApproval
        case .notFound: return .notFound
        @unknown default: return .notFound
        }
    }

    func register() throws {
        try service.register()
    }

    func unregister() async throws {
        try await service.unregister()
    }

    func openSystemSettingsLoginItems() {
        SMAppService.openSystemSettingsLoginItems()
    }

    nonisolated struct RestartFailure: Error, CustomStringConvertible {
        let exitStatus: Int32
        var description: String { "launchctl kickstart exited \(exitStatus)" }
    }

    func startIfNeeded() async throws -> pid_t? {
        try await kickstart(replacing: false)
    }

    /// `launchctl kickstart -k`: launchd sends the running engine SIGTERM and starts the
    /// binary its plist names, without waiting for `KeepAlive` (an engine stopped with
    /// SIGTERM exits 0, which `SuccessfulExit: false` would not restart).
    func restartRunningEngine() async throws {
        _ = try await kickstart(replacing: true)
    }

    private func kickstart(replacing: Bool) async throws -> pid_t? {
        let output = Pipe()
        let target = "gui/\(getuid())/\(Self.label)"
        let status: Int32 = try await withCheckedThrowingContinuation { continuation in
            let process = Process()
            process.executableURL = URL(fileURLWithPath: "/bin/launchctl")
            process.arguments = replacing ? ["kickstart", "-k", target] : ["kickstart", "-p", target]
            process.standardOutput = output
            process.standardError = FileHandle.nullDevice
            process.terminationHandler = { continuation.resume(returning: $0.terminationStatus) }
            do {
                try process.run()
            } catch {
                continuation.resume(throwing: error)
            }
        }
        guard status == 0 else { throw RestartFailure(exitStatus: status) }
        // -p reports the PID even when the job was already running.
        let data = output.fileHandleForReading.readDataToEndOfFile()
        guard let pid = pid_t(String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)),
              pid > 0 else { return nil }
        return pid
    }
}

/// The agent under the test host: never there, never registered. A test that wants the agent's
/// states injects its own double.
nonisolated final class AbsentEngineAgent: EngineAgentRegistering {
    nonisolated enum Failure: Error { case notAvailable }

    var status: EngineAgentStatus { .notFound }
    func register() throws { throw Failure.notAvailable }
    func unregister() async throws {}
    func openSystemSettingsLoginItems() {}
    func startIfNeeded() async throws -> pid_t? { throw Failure.notAvailable }
    func restartRunningEngine() async throws { throw Failure.notAvailable }
}

enum EngineAgents {
    /// The real agent in the app, the absent one when XCTest hosts the app.
    static func forThisProcess() -> any EngineAgentRegistering {
        TestHost.isActive ? AbsentEngineAgent() : SystemEngineAgent()
    }
}
