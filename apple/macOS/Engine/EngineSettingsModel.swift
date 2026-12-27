// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// What the engine's section of the settings shows and does: the
/// service's state turned into localized text, and its actions. Opening the section only
/// reads the agent's status (`appeared()`); nothing here starts, registers or connects the
/// engine.
@MainActor
struct EngineSettingsModel {
    /// How the status line is drawn.
    enum Tone: Equatable {
        case idle, progress, ok, warning, error
    }

    let service: EngineService

    var state: EngineServiceState { service.state }

    // MARK: Status

    var status: String {
        switch state {
        case .unused: return L10n.engineStateNotStarted
        case .starting: return L10n.engineStateStarting
        case .connected: return L10n.engineStateConnected
        case .updating: return L10n.engineStateUpdating
        case .appTooOld: return L10n.engineStateAppTooOld
        case .versionMismatch: return L10n.engineStateVersionMismatch
        case .stopped: return L10n.engineStateStopped
        case .failed: return L10n.engineStateFailed
        }
    }

    var tone: Tone {
        switch state {
        case .unused, .stopped: return .idle
        case .starting, .updating: return .progress
        case .connected: return .ok
        case .appTooOld: return .warning
        case .versionMismatch, .failed: return .error
        }
    }

    /// The second line under the status: the failure's reason or the protocols that do not
    /// meet.
    var detail: String? {
        switch state {
        case .failed(let failure, _): return Self.reason(failure)
        case .appTooOld(let mismatch), .versionMismatch(let mismatch):
            return L10n.engineProtocolMismatch(app: mismatch.client.description, engine: mismatch.engine.description)
        default: return nil
        }
    }

    /// The connected engine: mode, version and protocol.
    var connectedInfo: EngineRunInfo? {
        if case .connected(let info) = state { return info }
        return nil
    }

    func modeText(_ mode: EngineRunMode) -> String {
        switch mode {
        case .agent: return L10n.engineModeAgent
        case .child: return L10n.engineModeChild
        }
    }

    /// The engine's log, when it failed.
    var logPath: String? {
        if case .failed(_, let path) = state { return path }
        return nil
    }

    // MARK: The agent

    /// Why the engine runs as a process of the app, when it does.
    var notice: String? {
        switch service.agentNotice {
        case .requiresApproval: return L10n.engineNoticeRequiresApproval
        case .notFound: return L10n.engineNoticeNotFound
        case .registrationFailed(let error): return L10n.engineNoticeRegistrationFailed(error: error)
        case nil: return nil
        }
    }

    /// The button to Login Items, while the agent waits for approval.
    var showsApprovalButton: Bool { service.agentNotice == .requiresApproval }

    /// The agent's status as last read, for its row.
    var agentStatusText: String? {
        switch service.agentStatus {
        case .enabled: return L10n.engineAgentEnabled
        case .requiresApproval: return L10n.engineAgentRequiresApproval
        case .notRegistered: return L10n.engineAgentNotRegistered
        case .notFound: return L10n.engineAgentNotFound
        case nil: return nil
        }
    }

    /// The line under the version while a restart waits for the engine to be idle: why the
    /// newer engine is not running yet, next to the button that applies it now.
    var restartWaitText: String? {
        state.isConnected && service.restartWaitsForIdle ? L10n.engineRestartWaitsForIdle : nil
    }

    // MARK: Actions

    /// «Reiniciar el motor ahora» is only active with the engine connected.
    var canRestart: Bool { state.isConnected }

    /// The section appeared: the agent's status and whether a restart waits are read again.
    func appeared() {
        service.refreshAgent()
        Task { await service.refreshRestartWait() }
    }

    func openLoginItems() {
        service.openLoginItems()
    }

    /// After the user confirmed: `engine.restart_when_idle {force: true}`. Nil when it went
    /// out, otherwise the text of why it did not.
    func restart() async -> String? {
        do {
            try await service.restartNow()
            return nil
        } catch {
            return L10n.engineRestartFailed(error: String(describing: error))
        }
    }

    // MARK: Texts

    static func reason(_ failure: EngineStartFailure) -> String {
        switch failure {
        case .binaryMissing(let path): return L10n.engineFailureBinaryMissing(path: path)
        case .binaryNotExecutable(let path): return L10n.engineFailureBinaryNotExecutable(path: path)
        case .launchFailed(let code): return L10n.engineFailureLaunch(error: String(cString: strerror(code)))
        case .exitedRepeatedly(let failures, let lastExit):
            return L10n.engineFailureExitedRepeatedly(failures: failures, lastExit: exitText(lastExit))
        case .socketNotReady(let path): return L10n.engineFailureSocketNotReady(path: path)
        case .connectionFailed: return L10n.engineFailureConnection
        case .notAuthenticated: return L10n.engineFailureNotAuthenticated
        }
    }

    static func exitText(_ exit: EngineExitStatus) -> String {
        switch exit {
        case .exited(let code): return L10n.engineExitCode(code: Int(code))
        case .signaled(let signal): return L10n.engineExitSignal(signal: Int(signal))
        }
    }
}
