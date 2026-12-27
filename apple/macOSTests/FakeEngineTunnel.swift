// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
#if os(iOS)
@testable import iOS
#else
@testable import KoeCode
#endif

/// An `EngineTunnel` that opens no bridge: it answers `port` after `delay` (or fails), and
/// counts its opens, closes, network changes and refused bridge ports.
final class FakeEngineTunnel: EngineTunnel, @unchecked Sendable {
    let delay: Duration
    let fails: Bool
    let port: UInt16
    let path: EngineConnectionPath

    private let lock = NSLock()
    private var samples = 0
    var pathReads: Int { lock.withLock { samples } }
    private var _opens: [Date] = []
    private var _closes = 0
    private var _networkChanges = 0
    private var _refusedPorts: [UInt16] = []

    /// When each `openBridge()` started.
    var opens: [Date] { lock.withLock { _opens } }
    var closes: Int { lock.withLock { _closes } }
    var networkChanges: Int { lock.withLock { _networkChanges } }
    var refusedPorts: [UInt16] { lock.withLock { _refusedPorts } }

    init(delay: Duration = .zero, fails: Bool = false, port: UInt16 = 50_000,
         path: EngineConnectionPath = .tailcatDirect) {
        self.delay = delay
        self.fails = fails
        self.port = port
        self.path = path
    }

    func openBridge() async throws -> UInt16 {
        lock.withLock { _opens.append(Date()) }
        if delay > .zero { try await Task.sleep(for: delay) }
        if fails { throw EngineTransportError.connectionFailed(posixCode: nil, description: "no tunnel") }
        return port
    }

    func currentPath() async -> EngineConnectionPath {
        lock.withLock { samples += 1 }
        return path
    }
    func close() async { lock.withLock { _closes += 1 } }
    func notifyNetworkChanged() async { lock.withLock { _networkChanges += 1 } }
    func bridgeRefused(port: UInt16) async { lock.withLock { _refusedPorts.append(port) } }
}
