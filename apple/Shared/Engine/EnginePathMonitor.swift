// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Darwin
import Foundation
import Network

protocol EnginePathSource {
    var status: NWPath.Status { get }
    var supportsIPv4: Bool { get }
    var supportsIPv6: Bool { get }
    var activeInterfaces: [String: Int] { get }
    var gateways: [NWEndpoint] { get }
}

extension NWPath: EnginePathSource {
    var activeInterfaces: [String: Int] {
        var result: [String: Int] = [:]
        for interface in availableInterfaces where usesInterfaceType(interface.type) {
            result[interface.name] = interface.index
        }
        return result
    }
}

/// Ordered delivery on the main queue keeps a cancelled monitor's final
/// callbacks out of the next foreground interval.
@MainActor
final class EnginePathMonitor {
    struct Reading: Equatable {
        let online: Bool
        let ipv4: Bool
        let ipv6: Bool
        let interfaces: [String: Int]
        let gateways: Set<NWEndpoint>
        let addresses: [String: Set<Data>]

        // NWPath equality has no socket viability contract. A satisfied path
        // can lose one IP family while the other still carries traffic.
        // https://developer.apple.com/documentation/network/nwpath
        init(_ path: any EnginePathSource, addresses: [String: Set<Data>]) {
            online = path.status == .satisfied
            ipv4 = online && path.supportsIPv4
            ipv6 = online && path.supportsIPv6
            let active = online ? path.activeInterfaces : [:]
            interfaces = active
            gateways = online ? Set(path.gateways) : []
            // Keep IPv4 in full and the IPv6 /64 across privacy address rotations.
            self.addresses = addresses.filter { active[$0.key] != nil }
                .mapValues { Set($0.map { Data($0.prefix(8)) }) }
        }
    }

    private static func localAddresses() -> [String: Set<Data>] {
        var first: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&first) == 0, let first else { return [:] }
        defer { freeifaddrs(first) }
        var result: [String: Set<Data>] = [:]
        for item in sequence(first: first, next: { $0.pointee.ifa_next }) {
            let row = item.pointee
            guard let address = row.ifa_addr else { continue }
            let bytes: Data
            switch Int32(address.pointee.sa_family) {
            case AF_INET:
                var ip = UnsafeRawPointer(address).load(as: sockaddr_in.self).sin_addr
                bytes = Data(bytes: &ip, count: 4)
            case AF_INET6:
                var ip = UnsafeRawPointer(address).load(as: sockaddr_in6.self).sin6_addr
                bytes = Data(bytes: &ip, count: 16)
            default: continue
            }
            result[String(cString: row.ifa_name), default: []].insert(bytes)
        }
        return result
    }

    private var monitor: NWPathMonitor?
    private var previous: Reading?
    var activate: (NWPathMonitor) -> Void = { $0.start(queue: .main) }
    var read: (NWPath) -> Reading = { Reading($0, addresses: EnginePathMonitor.localAddresses()) }

    func start(_ update: @escaping @MainActor (NWPath, Bool) -> Void) {
        guard monitor == nil else { return }
        let monitor = NWPathMonitor()
        self.monitor = monitor
        monitor.pathUpdateHandler = { [weak self, weak monitor] path in
            MainActor.assumeIsolated {
                guard let self, let monitor, monitor === self.monitor else { return }
                let reading = self.read(path)
                let changed = self.previous != nil && reading != self.previous
                self.previous = reading
                update(path, changed)
            }
        }
        activate(monitor)
    }

    func stop() {
        monitor?.cancel()
        monitor = nil
        previous = nil
    }
}
