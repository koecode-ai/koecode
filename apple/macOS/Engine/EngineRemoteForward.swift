// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import os

/// The Mac's way to a remote engine through Tailcat. The Mac app carries no Tailcat of its own:
/// its local engine opens a forward (`remote.forward`) on a port of 127.0.0.1 that carries each
/// connection, untouched, to the remote engine's TLS port inside the tunnel. The shared client
/// layer dials that port as it dials a bridge, with its own certificate and the remote engine
/// pinned, so the local engine never sees inside the TLS.
///
/// A forward lives as long as the local connection that asked for it: it is kept with that
/// connection's `client_id`, and a connection with another one (the local engine restarted, or
/// the socket reconnected) gets a new forward instead of the old port. A forward whose port
/// refuses a connection (the local engine closed it when its port stopped taking connections)
/// is forgotten too, and the next attempt asks for another (`bridgeRefused(port:)`).
///
/// The forward carries the app's identity (the SHA-256 of its
/// device certificate), so the local engine dials with that identity's own Tailcat key and
/// another local client paired with the same remote engine keeps its own.
///
/// A forward of tunnels (`tunnels`) carries the loopback tunnels of the remote engine's pages,
/// apart from the KoeWire connection's forward: it takes more connections at once, and a page that
/// opens many never takes the place of the KoeWire connection.
nonisolated final class EngineForwardTunnel: EngineTunnel, @unchecked Sendable {
    /// The local engine's connection; it throws while there is none.
    typealias LocalEngine = @Sendable () async throws -> EngineClient

    struct NotConnected: Error {}

    static let rpcTimeout: Duration = .seconds(10)

    private struct Forward {
        let client: EngineClient
        let clientID: String
        let id: String
        let port: UInt16
    }

    private let address: String
    /// `EngineRemoteForward.identity(of:)`; nil, for a device without a certificate, asks for the
    /// engine's single key.
    private let identity: String?
    /// A forward of loopback tunnels (`remote.forward`'s `tunnels`).
    let tunnels: Bool
    private let local: LocalEngine
    private let lock = NSLock()
    // Under `lock`.
    private var forward: Forward?
    private var opening: Task<UInt16, Error>?
    private var generation = 0

    /// - Parameters:
    ///   - address: the remote engine's `tc`.
    ///   - identity: the app's identity for the local engine's forwards
    ///     (`EngineRemoteForward.identity(of:)`).
    ///   - tunnels: a forward of loopback tunnels, not of a KoeWire connection.
    ///   - local: the local engine's connection (the app's: `EngineService.engine()`).
    init(address: String, identity: String?, tunnels: Bool = false, local: @escaping LocalEngine) {
        self.address = address
        self.identity = identity
        self.tunnels = tunnels
        self.local = local
    }

    func openBridge() async throws -> UInt16 {
        let task = lock.withLock { () -> Task<UInt16, Error> in
            if let opening { return opening }
            generation += 1
            let generation = generation
            let task = Task { try await self.open(generation) }
            opening = task
            return task
        }
        return try await task.value
    }

    private func open(_ generation: Int) async throws -> UInt16 {
        defer { lock.withLock { if self.generation == generation { opening = nil } } }
        let client = try await local()
        guard let clientID = await client.state.info?.clientID else { throw NotConnected() }
        let held = lock.withLock { forward }
        if let held, held.client === client, held.clientID == clientID { return held.port }
        // The old forward went with its connection; nothing to close on the engine.
        // A local engine without `localhost_tunnel` does not know the flag: its forward of
        // tunnels is a plain one, still apart from the KoeWire connection's.
        let localOffersTunnels = await client.state.info?.capabilities.contains(.localhostTunnel) == true
        let tunnels = self.tunnels && localOffersTunnels
        let result = try await client.call(RPCMethods.RemoteForward.self,
                                           .init(address: address, identity: identity, tunnels: tunnels ? true : nil),
                                           timeout: .seconds(EngineDialCoordinator.bridgeSeconds))
        guard let port = UInt16(exactly: result.port), port != 0 else {
            throw EngineTransportError.connectionFailed(posixCode: nil, description: "remote.forward: bad port")
        }
        let made = Forward(client: client, clientID: clientID, id: result.forwardID, port: port)
        // `close()` while asking: the forward must not stay open.
        let kept = lock.withLock { () -> Bool in
            guard self.generation == generation, !Task.isCancelled else { return false }
            forward = made
            return true
        }
        guard kept else {
            await Self.closeOnEngine(made)
            throw CancellationError()
        }
        Logger.engine.info("Tailcat: local forward\(self.tunnels ? " of tunnels" : "", privacy: .public) to a remote engine on port \(port, privacy: .public)")
        return port
    }

    /// Only the session that opened this forward can attest to its peer path.
    private func readPath(_ client: isolated EngineClient, for held: Forward) async -> ForwardRoute? {
        guard let info = client.state.info, info.clientID == held.clientID else { return nil }
        return try? await client.call(RPCMethods.RemoteForwardRoute.self, .init(forwardID: held.id),
                                      timeout: Self.rpcTimeout).route
    }

    func currentPath() async -> EngineConnectionPath {
        guard let (held, version) = lock.withLock({ forward.map { ($0, generation) } }) else { return .tailcat }
        let path = await readPath(held.client, for: held)
        guard await held.client.state.info?.clientID == held.clientID,
              lock.withLock({ generation == version && forward?.id == held.id }) else { return .tailcat }
        switch path {
        case .direct: return .tailcatDirect
        case .relay: return .tailcatRelay
        case .unknown, .undetermined, nil: return .tailcat
        }
    }

    /// Closes the forward (`remote.forward_close`); the next attempt asks for a new one.
    func close() async {
        let (held, opening) = lock.withLock { () -> (Forward?, Task<UInt16, Error>?) in
            generation += 1
            defer { forward = nil; self.opening = nil }
            return (forward, self.opening)
        }
        opening?.cancel()
        if let held { await Self.closeOnEngine(held) }
    }

    /// The forward's port refused a connection: the local engine closed it under a live
    /// connection (its port stopped taking connections). The forward is forgotten, and closed
    /// in case the engine still lists it, so the next attempt asks for another. A refused port
    /// that is no longer this forward's (already replaced) changes nothing.
    func bridgeRefused(port: UInt16) async {
        let refused = lock.withLock { () -> Forward? in
            guard let forward, forward.port == port else { return nil }
            self.forward = nil
            return forward
        }
        guard let refused else { return }
        Logger.engine.info("Tailcat: the local forward\(self.tunnels ? " of tunnels" : "", privacy: .public) on port \(port, privacy: .public) refused; the next attempt asks for another")
        await Self.closeOnEngine(refused)
    }

    private static func closeOnEngine(_ forward: Forward) async {
        // Only on the connection that opened it: another one has none of that id, and the
        // engine already closed it with its connection.
        guard await forward.client.state.info?.clientID == forward.clientID else { return }
        do {
            _ = try await forward.client.call(RPCMethods.RemoteForwardClose.self, .init(forwardID: forward.id),
                                              timeout: rpcTimeout)
        } catch {
            Logger.engine.info("remote.forward_close failed")
        }
    }
}

/// How the Mac connects the shared client layer to a paired remote engine: its LAN hosts first
/// and, while the engine has a Tailcat address, the local engine's forward raced after them
/// (`EngineDialTransport`). Without a new interface: the entry comes from pairing with the
/// remote engine's link, as on the iPhone.
@MainActor
enum EngineRemoteForward {
    /// The app's identity for the local engine's forwards: the SHA-256 of the DER of the device
    /// certificate it presents to remote engines, in lower-case hex. A renewed certificate is a
    /// new identity, with a new key to register again over the LAN.
    nonisolated static func identity(of device: EngineDeviceIdentity) -> String? {
        device.certificateDER.map { SHA256.hash(data: $0).map { String(format: "%02x", $0) }.joined() }
    }

    /// The key the local engine's forwards for `device` present to remote engines, which a
    /// remote engine paired over the LAN needs registered (`remote.tailcat`) to let the forward
    /// in once the pairing window is closed: that identity's own (`remote.forward_key`), or the
    /// engine's single key (`remote.status`) for a device without a certificate. Nil: the local
    /// engine is not connected, or did not give it.
    static func forwardNodeKey(_ local: EngineClient, device: EngineDeviceIdentity) async -> String? {
        guard await local.state.info != nil else { return nil }
        do {
            if let identity = identity(of: device) {
                return try await local.call(RPCMethods.RemoteForwardKey.self, .init(identity: identity),
                                            timeout: EngineForwardTunnel.rpcTimeout).nodeKey
            }
            return try await local.call(RPCMethods.RemoteStatus.self, .init(),
                                        timeout: EngineForwardTunnel.rpcTimeout).status.forwardNodeKey
        } catch {
            Logger.engine.info("The local engine did not provide its forward key")
            return nil
        }
    }

    /// The gate over the entry's stored `tc`: each attempt reads it anew, so an address
    /// changed by `remote.tailcat` replaces the forward. `retire()` it when done with the engine.
    /// With `tunnels`, the gate of the engine's forward of loopback tunnels.
    static func gate(for mac: PairedMac, credentials: TailcatCredentialStore, device: EngineDeviceIdentity,
                     tunnels: Bool = false, local: @escaping EngineForwardTunnel.LocalEngine) -> EngineTunnelGate {
        let macId = mac.id
        let identity = identity(of: device)
        return EngineTunnelGate(source: {
            guard let address = credentials.address(for: macId) else { return nil }
            return (address, { EngineForwardTunnel(address: address, identity: identity, tunnels: tunnels, local: local) })
        })
    }

    /// The connection of a paired remote engine: its pin, its LAN host, the forward's gate and
    /// the gate of its forward of loopback tunnels (both to retire when done), and
    /// the registration of `forwardNodeKey` (`remote.tailcat`) after each welcome over the LAN,
    /// which also keeps the entry's `tc` up to date. Nil when the entry has no pin.
    /// `forwardNodeKey` is `forwardNodeKey(_:device:)` for this `identity`: a renewed certificate
    /// needs a new configuration with its own key.
    static func configuration(for mac: PairedMac, pins: CertificateService, credentials: TailcatCredentialStore,
                              identity: EngineDeviceIdentity, client: ClientInfo,
                              primary: EngineTCPEndpoint, fallback: EngineTCPEndpoint? = nil,
                              forwardNodeKey: String?,
                              local: @escaping EngineForwardTunnel.LocalEngine)
        -> (configuration: HostConnection.Configuration, gate: EngineTunnelGate, tunnelsGate: EngineTunnelGate)? {
        guard var configuration = HostConnection.Configuration(
            pairedMac: mac, pins: pins, identity: identity, client: client, primary: primary, fallback: fallback)
        else { return nil }
        let gate = gate(for: mac, credentials: credentials, device: identity, local: local)
        configuration.tunnel = gate
        let macId = mac.id
        configuration.hasTunnelAddress = { credentials.address(for: macId) != nil }
        let tunnelsGate = self.gate(for: mac, credentials: credentials, device: identity, tunnels: true, local: local)
        configuration.loopbackTunnelBridge = tunnelsGate
        if let forwardNodeKey {
            configuration.remoteAccess = HostRemoteAccess(nodeKey: { forwardNodeKey }, saveAddress: { address in
                credentials.setAddress(address, for: macId)
            })
        }
        configuration.forgetRemoteRoute = { credentials.removeAll(for: macId) }
        return (configuration, gate, tunnelsGate)
    }

    /// The pairing flow's tunnel: the local engine's forward to the link's `tc`, for the device
    /// certificate the flow pairs. The Mac's own node key for the entry is not used; the remote
    /// engine admits the forward's key while its window is open and keeps it for the device it
    /// pairs.
    static func makeTunnel(device: EngineDeviceIdentity, local: @escaping EngineForwardTunnel.LocalEngine)
        -> @Sendable (String, Data) -> (any EngineTunnel)? {
        let identity = identity(of: device)
        return { address, _ in EngineForwardTunnel(address: address, identity: identity, local: local) }
    }
}
