// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Network
import Observation

/// Interface kind informs the views only. Every distinct path
/// restarts the visible remote subscriptions in engine order.
@MainActor @Observable
final class HostNetworkMonitor {
    enum Kind: Equatable { case wifi, cellular, unknown }

    private(set) var kind: Kind = .unknown
    private(set) var hasNetwork = true
    var isOnCellular: Bool { kind == .cellular }

    @ObservationIgnored let paths = EnginePathMonitor()
    @ObservationIgnored var visibleConnections: () -> [HostConnection] = { [] }

    func start() {
        paths.start { [weak self] path, changed in
            guard let self else { return }
            self.kind = Self.classify(path)
            self.hasNetwork = path.status == .satisfied
            guard changed else { return }
            for connection in self.visibleConnections() {
                if let gate = connection.configuration.tunnel as? EngineTunnelGate {
                    Task { await gate.notifyNetworkChanged() }
                }
                connection.networkChanged()
            }
        }
    }

    func resume(_ connections: [HostConnection]) {
        start()
        for connection in connections {
            guard let gate = connection.configuration.tunnel as? EngineTunnelGate else { continue }
            gate.resume()
            Task { await gate.notifyNetworkChanged() }
        }
    }

    /// Enqueue disconnect now, before any subsequent foreground request.
    @discardableResult
    func suspend(_ connections: [HostConnection]) -> [Task<Void, Never>] {
        var closing = [Task<Void, Never>]()
        paths.stop()
        for connection in connections {
            if let gate = connection.configuration.tunnel as? EngineTunnelGate {
                closing.append(gate.suspend())
            }
            closing.append(connection.requestDisconnect(cause: .background))
        }
        return closing
    }

    /// On a wifi-only iPad `usesInterfaceType(.wifi)` may say false: the interfaces and
    /// `isExpensive` are the other hints.
    private nonisolated static func classify(_ path: NWPath) -> Kind {
        if path.usesInterfaceType(.wifi) { return .wifi }
        if path.usesInterfaceType(.cellular) { return .cellular }
        let types = path.availableInterfaces.map(\.type)
        if types.contains(.wifi) { return .wifi }
        if types.contains(.cellular) { return .cellular }
        if path.status == .satisfied && !path.isExpensive { return .wifi }
        return .unknown
    }
}
