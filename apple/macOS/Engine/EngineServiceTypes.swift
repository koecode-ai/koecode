// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

// The vocabulary of `EngineService`: how the engine runs, the state the settings
// section and the project's engine switch show, and why a request for the engine failed. Typed
// cases, never user-facing text: the settings section localizes them.

/// Who keeps the engine running.
nonisolated enum EngineRunMode: Sendable, Equatable {
    /// The launchd agent (`SMAppService`), approved by the user.
    case agent
    /// A child process of the app, until the agent is approved (and always in the tests).
    case child
}

/// Why the engine runs as a child instead of as the agent; shown next to the state.
nonisolated enum EngineAgentNotice: Sendable, Equatable {
    /// The user has to allow it in Login Items; the settings button opens them.
    case requiresApproval
    /// This build has no agent plist (or the system cannot find it).
    case notFound
    /// `register()` threw; its description, for the settings section.
    case registrationFailed(String)
}

/// The engine this app is connected to.
nonisolated struct EngineRunInfo: Sendable, Equatable {
    let mode: EngineRunMode
    /// `auth_status.app_version`.
    let engineVersion: String
    var engineBuild: Int64? = nil
    /// The engine's protocol range, from `auth_status`.
    let engineProtocol: EngineProtocolRange
    let engineID: String
    let bootID: String?
}

/// How a child engine ended.
nonisolated enum EngineExitStatus: Sendable, Equatable, CustomStringConvertible {
    case exited(Int32)
    case signaled(Int32)

    /// `engine.restart_when_idle` and updates exit with it (daemon `exitRestart`, EX_TEMPFAIL).
    static let restartCode: Int32 = 75

    /// 0 is `engine.shutdown`: the engine is stopped for good and is not started again.
    var isSuccess: Bool { self == .exited(0) }

    var description: String {
        switch self {
        case .exited(let code): return "exit \(code)"
        case .signaled(let signal): return "signal \(signal)"
        }
    }

    init(waitStatus status: Int32) {
        let low = status & 0x7f
        self = low == 0 ? .exited((status >> 8) & 0xff) : .signaled(low)
    }
}

/// Why the engine could not be started or reached (the state `.failed`).
nonisolated enum EngineStartFailure: Error, Sendable, Equatable {
    /// The `koecode` binary is not in the bundle (or where it was injected).
    case binaryMissing(path: String)
    case binaryNotExecutable(path: String)
    /// `posix_spawn` failed with this errno.
    case launchFailed(posixCode: Int32)
    /// The child exited `failures` times in a row without the app ever connecting:
    /// it is not started again.
    case exitedRepeatedly(failures: Int, lastExit: EngineExitStatus)
    /// Its socket did not accept within the timeout.
    case socketNotReady(path: String)
    /// The socket accepted but the KoeWire handshake did not end in `welcome`.
    case connectionFailed(EngineConnectionState)
    /// `welcome.authenticated == false`: the app's own engine should always know it.
    case notAuthenticated
}

/// What the app shows about its engine. `EngineService` publishes it on the main
/// actor; the agent notice (`EngineAgentNotice`) goes alongside, not inside.
nonisolated enum EngineServiceState: Sendable, Equatable {
    /// No project uses the engine: nothing was started, registered or connected.
    case unused
    case starting(EngineRunMode?)
    case connected(EngineRunInfo)
    /// The engine's protocol does not overlap and the app's is newer: the bundle's binary is
    /// replacing it («Actualizando el motor…»).
    case updating
    /// The engine is newer than the app («Actualiza KoeCode para usar este motor»).
    case appTooOld(EngineProtocolMismatch)
    /// Still no common protocol after the bundle's binary replaced the engine.
    case versionMismatch(EngineProtocolMismatch)
    /// The engine exited with 0 (`engine.shutdown`) and is not started again.
    case stopped
    /// It could not be started or reached; `logPath` is the engine's log.
    case failed(EngineStartFailure, logPath: String)

    var isConnected: Bool {
        if case .connected = self { return true }
        return false
    }
}

/// Why a request for the engine failed.
nonisolated enum EngineServiceError: Error, Sendable, Equatable {
    case start(EngineStartFailure)
    case appTooOld(EngineProtocolMismatch)
    case versionMismatch(EngineProtocolMismatch)
    case stopped
    /// The service was shut down (the app is quitting).
    case shutDown
}

nonisolated extension EngineServiceError: EngineUnreachableError {}
