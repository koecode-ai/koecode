// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Tailcat
import os
#if !os(iOS)
// The Mac test host compiles this file too (macOSTests/IOSClientScenarios links to it), so the
// scenarios dial through the real tunnel against a local relay.
@testable import KoeCode
#endif

#if os(iOS)
extension TailcatConnection: EngineBridgeStream {}
#else
extension TailcatConnection: @retroactive EngineBridgeStream {}
#endif

/// The tunnel to one engine over Tailcat: a `TailcatClient` to the engine's address and the
/// local bridge whose connections become flows to the engine's TLS port inside the tunnel (and
/// to no other port): the KoeWire connection and the loopback tunnels (`EngineTunnelDialer`). The
/// bridge closes with the client.
///
/// `openBridge()` makes one try; a failed one is tried again only by the core's next attempt,
/// after its growing wait, so a tunnel that does not come up never loops fast. The tunnel is
/// handed out only while it works: when its bridge stops listening without being closed (iOS
/// takes the sockets of an app it suspends) or its client closes, it forgets both, and the next
/// attempt opens it again.
final class TailcatEngineTunnel: EngineTunnel, @unchecked Sendable {
    /// TCP setup and the KoeWire greeting have separate deadlines after the bridge opens.
    static let connectTimeout = TimeInterval(EngineDialCoordinator.bridgeSeconds)

    /// The engine's TLS port inside the tunnel. The engine always serves it there on the
    /// default port, whatever port it listens on outside (its own forwards dial the same), so
    /// the link's port, which may differ, is not the one to dial.
    static let enginePort = PairingLink.defaultPort

    private let address: String
    private let privateKey: Data
    private let relayFirst: Bool
    private let lock = NSLock()
    // Under `lock`.
    private var client: TailcatClient?
    private var bridge: EngineLocalBridge?
    private var bridgePort: UInt16?
    private var opening: Task<UInt16, Error>?
    private var generation = 0

    /// - Parameters:
    ///   - address: the engine's `tc`.
    ///   - privateKey: this device's node key for that engine, from the keychain.
    init(address: String, privateKey: Data, relayFirst: Bool = false) {
        self.relayFirst = relayFirst
        self.address = address
        self.privateKey = privateKey
    }

    func openBridge() async throws -> UInt16 {
        let task = lock.withLock { () -> Task<UInt16, Error> in
            if let port = bridgePort { return Task { port } }
            if let opening { return opening }
            generation += 1
            let generation = generation
            let task = Task { try await self.connect(generation) }
            opening = task
            return task
        }
        return try await task.value
    }

    // A pairing link must work on mobile data even when the map service is unavailable.
    static func resolvedAddress(_ text: String) throws -> TailcatAddress {
        var address = try TailcatAddress(text)
        if address.regions.isEmpty {
            let map = try JSONDecoder().decode(DERPMap.self, from: Data(BuiltInRelays.json.utf8))
            guard let region = map.regions[address.regionID] else { throw TailcatError.noRelay }
            address.regions = [region]
            address.regionID = 0
        }
        return address
    }

    private func connect(_ generation: Int) async throws -> UInt16 {
        defer { lock.withLock { if self.generation == generation { opening = nil } } }
        var configuration = TailcatClient.Configuration()
        configuration.privateKey = try NodePrivateKey(rawValue: privateKey)
        configuration.connectTimeout = Self.connectTimeout
        configuration.relayFirst = relayFirst
        let client = try await TailcatClient.connect(to: Self.resolvedAddress(address), configuration: configuration)
        let port = Self.enginePort
        // The KoeWire connection and the loopback tunnels, each a flow to the same port. A client
        // that closed opens no flow ever again: the tunnel is over.
        let clientID = ObjectIdentifier(client)
        let bridge = EngineLocalBridge(maximumConnections: EngineLocalBridge.tunnelMaximumConnections) { [weak self] in
            do {
                return try await client.openTCP(port: port)
            } catch {
                if error as? TailcatError == .closed { self?.lose(clientID, "its Tailcat client closed") }
                throw error
            }
        }
        let bridgeID = ObjectIdentifier(bridge)
        bridge.onEnded = { [weak self] in self?.lose(bridgeID, "its bridge stopped listening") }
        // Held before the bridge listens, so its end is this tunnel's from the first moment.
        // `close()` while connecting: nothing may stay open after it.
        let held = lock.withLock { () -> Bool in
            guard self.generation == generation, !Task.isCancelled else { return false }
            self.client = client
            self.bridge = bridge
            return true
        }
        guard held else {
            await client.close()
            throw CancellationError()
        }
        let bridgePort: UInt16
        do {
            bridgePort = try await bridge.open()
        } catch {
            lose(bridgeID, "its bridge did not open")
            throw error
        }
        // Closed or lost while the bridge opened: it is not this tunnel's any more.
        let kept = lock.withLock { () -> Bool in
            guard !Task.isCancelled, self.bridge === bridge else { return false }
            self.bridgePort = bridgePort
            return true
        }
        guard kept else {
            bridge.close()
            await client.close()
            throw CancellationError()
        }
        Logger.engine.info("Tailcat: tunnel up, bridge listening")
        return bridgePort
    }

    /// The tunnel's client or bridge is gone for good (`part`, either one): the tunnel forgets
    /// both and closes them, so the next `openBridge()` opens the tunnel again instead of handing
    /// out a port nobody listens on, or one whose flows can never open. A part of an earlier
    /// tunnel changes nothing.
    private func lose(_ part: ObjectIdentifier, _ reason: String) {
        let lost = lock.withLock { () -> (TailcatClient, EngineLocalBridge)? in
            guard let client, let bridge,
                  ObjectIdentifier(client) == part || ObjectIdentifier(bridge) == part else { return nil }
            defer { self.client = nil; self.bridge = nil; bridgePort = nil }
            return (client, bridge)
        }
        guard let (client, bridge) = lost else { return }
        Logger.engine.info("Tailcat: tunnel lost (\(reason, privacy: .public)); the next attempt opens it again")
        bridge.close()
        Task { await client.close() }
    }

    func currentPath() async -> EngineConnectionPath {
        guard let client = lock.withLock({ client }) else { return .tailcat }
        let path = await client.path
        guard lock.withLock({ self.client === client && bridgePort != nil }) else { return .tailcat }
        switch path {
        case .direct: return .tailcatDirect
        case .relay: return .tailcatRelay
        }
    }

    /// TCP can see the listener disappear before its end callback runs.
    func bridgeRefused(port: UInt16) async {
        let refused = lock.withLock { bridgePort == port ? bridge : nil }
        if let refused { lose(ObjectIdentifier(refused), "its bridge refused the connection") }
    }

    /// Tells Tailcat the network changed, so it finds its path again.
    func notifyNetworkChanged() async {
        await lock.withLock({ client })?.notifyNetworkChanged()
    }

    /// Takes the bridge's listener and connections away, as iOS does with the sockets of an app
    /// it suspended.
    func cutBridge() {
        lock.withLock { bridge }?.cut()
    }

    func close() async {
        let (client, bridge, opening) = lock.withLock { () -> (TailcatClient?, EngineLocalBridge?, Task<UInt16, Error>?) in
            generation += 1
            defer { self.client = nil; self.bridge = nil; bridgePort = nil; self.opening = nil }
            return (self.client, self.bridge, self.opening)
        }
        opening?.cancel()
        // Cancelling pending bridge writes can remove their TCP flows.
        // Let the client retire them while the path is still available.
        await client?.close()
        bridge?.close()
    }
}
