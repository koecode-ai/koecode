// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
@testable import KoeCode

/// A stand-in for the engine's launchd agent: a status the test sets, what
/// `register()` turns it into, and how many times each call came. It never touches
/// `SMAppService`, so no test registers a real agent.
final class EngineAgentDouble: EngineAgentRegistering, @unchecked Sendable {
    nonisolated struct RegisterFailure: Error, CustomStringConvertible {
        let description: String
    }

    private let lock = NSLock()
    private var _status: EngineAgentStatus
    private var _statusAfterRegister: EngineAgentStatus?
    private var _registerError: RegisterFailure?
    private var _registerCalls = 0
    private var _unregisterCalls = 0
    private var _openLoginItemsCalls = 0
    private var _startCalls = 0
    private var _restartCalls = 0
    private var _onRestart: (@Sendable () -> Void)?

    private let startExitStatus: Int32

    init(status: EngineAgentStatus = .requiresApproval, startExitStatus: Int32 = 0) {
        self.startExitStatus = startExitStatus
        _status = status
    }

    var status: EngineAgentStatus {
        get { lock.withLock { _status } }
        set { lock.withLock { _status = newValue } }
    }

    /// The status `register()` leaves (nil: it stays as it was).
    var statusAfterRegister: EngineAgentStatus? {
        get { lock.withLock { _statusAfterRegister } }
        set { lock.withLock { _statusAfterRegister = newValue } }
    }

    /// When set, `register()` throws it and the status does not change.
    var registerError: RegisterFailure? {
        get { lock.withLock { _registerError } }
        set { lock.withLock { _registerError = newValue } }
    }

    var registerCalls: Int { lock.withLock { _registerCalls } }
    var unregisterCalls: Int { lock.withLock { _unregisterCalls } }
    var openLoginItemsCalls: Int { lock.withLock { _openLoginItemsCalls } }
    var startCalls: Int { lock.withLock { _startCalls } }
    private var _startPID: pid_t?
    var startPID: pid_t? {
        get { lock.withLock { _startPID } }
        set { lock.withLock { _startPID = newValue } }
    }
    func startIfNeeded() async throws -> pid_t? {
        try lock.withLock {
            _startCalls += 1
            if startExitStatus != 0 { throw SystemEngineAgent.RestartFailure(exitStatus: startExitStatus) }
            return _startPID
        }
    }
    var restartCalls: Int { lock.withLock { _restartCalls } }

    /// What `restartRunningEngine()` does besides counting (a test playing launchd restarts
    /// the harness's engine here).
    var onRestart: (@Sendable () -> Void)? {
        get { lock.withLock { _onRestart } }
        set { lock.withLock { _onRestart = newValue } }
    }

    func register() throws {
        try lock.withLock {
            _registerCalls += 1
            if let error = _registerError { throw error }
            if let next = _statusAfterRegister { _status = next }
        }
    }

    func unregister() async throws {
        lock.withLock {
            _unregisterCalls += 1
            _status = .notRegistered
        }
    }

    func openSystemSettingsLoginItems() {
        lock.withLock { _openLoginItemsCalls += 1 }
    }

    func restartRunningEngine() async throws {
        let action = lock.withLock { () -> (@Sendable () -> Void)? in
            _restartCalls += 1
            return _onRestart
        }
        action?()
    }
}
