// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

/// A device paired with the engine, as Ajustes → Dispositivos and the sidebar show it.
nonisolated struct EngineDevice: Identifiable, Equatable, Sendable {
    let id: String
    let name: String
    let pairedAt: Date
    let lastSeen: Date?
    let connected: Bool
    /// How it is connected now (TCP, Tailcat direct or by relay); nil while it is not.
    let route: DeviceRoute?

    init(_ device: PairedDevice) {
        id = device.deviceID
        name = device.name
        lastSeen = device.lastSeenAt.map { Date(timeIntervalSince1970: TimeInterval($0) / 1000) }
        pairedAt = Date(timeIntervalSince1970: TimeInterval(device.pairedAt) / 1000)
        connected = device.connected
        route = device.connected ? device.route : nil
    }
}

extension DeviceRoute {
    /// The path's name under «Detalles». A TCP device is on the local network (or a VPN the
    /// user set up, which the engine cannot tell apart).
    var localizedName: String? {
        switch self {
        case .tcp: L10n.connectionPathLan
        case .tailcatDirect: L10n.connectionPathTailcatDirect
        case .tailcatRelay: L10n.connectionPathTailcatRelay
        case .unknown: nil
        }
    }
}

/// The devices paired with the engine: the list of Ajustes → Dispositivos,
/// its «Estado de conexión» and the sidebar's indicator, all from `device.list`, and
/// unpairing with `device.revoke`. Nothing here reads `CertificateService`
/// (`trusted_devices.json`).
///
/// The engine sends no event when a device pairs, connects or goes, so while a view shows the
/// model (`begin()`…`end()`) it asks `device.list` again every `pollInterval` (under
/// 5 s). One model for the app, so the sidebar and the settings share one poll.
@MainActor
@Observable
final class EngineDevicesModel {
    enum Load: Equatable {
        /// No answer yet.
        case loading
        /// The engine is not connected (or still starting), or `device.list` failed: no list,
        /// and no fallback to the app's devices.
        case noConnection
        case loaded
    }

    private(set) var load: Load = .loading
    /// The engine's devices at the last `device.list` (empty unless `.loaded`).
    private(set) var devices: [EngineDevice] = []
    /// The last unpairing that failed, until the next one.
    private(set) var failure: EnginePairingFailure?

    var isPaired: Bool { !devices.isEmpty }
    var connectedDevices: [EngineDevice] { devices.filter(\.connected) }

    /// The sidebar's indicator, and «Estado de conexión».
    var connectionState: DeviceConnectionState {
        let connected = connectedDevices
        switch connected.count {
        case 0: return load == .loaded && devices.isEmpty ? .notPaired : .disconnected
        case 1: return .connected(name: connected[0].name)
        default: return .connectedMultiple(count: connected.count)
        }
    }

    /// Tapping the indicator opens «Vincular dispositivo» when there is no device; otherwise it
    /// takes to Ajustes → Dispositivos.
    var indicatorOpensPairing: Bool { connectionState == .notPaired }

    @ObservationIgnored private let engine: @MainActor () async throws -> EngineClient
    @ObservationIgnored private let pollInterval: Duration
    @ObservationIgnored private let rpcTimeout: Duration = .seconds(10)
    @ObservationIgnored private var holders = 0
    @ObservationIgnored private var pollTask: Task<Void, Never>?
    /// Answers of `device.list` are applied in the order they were asked: a list asked after
    /// a revoke never loses to one asked before it.
    @ObservationIgnored private var nextRequest = 0
    @ObservationIgnored private var appliedRequest = -1
    @ObservationIgnored private var inFlight = 0

    /// `engine` gives the connection (the app's: `EngineService.engine()`).
    init(engine: @escaping @MainActor () async throws -> EngineClient,
         pollInterval: Duration = .seconds(2)) {
        self.engine = engine
        self.pollInterval = pollInterval
    }

    // MARK: Showing

    /// A view that shows the model appeared: the first one loads the list and starts the poll.
    func begin() {
        holders += 1
        guard holders == 1 else { return }
        pollTask?.cancel()
        let interval = pollInterval
        pollTask = Task { [weak self] in
            await self?.refresh()
            while !Task.isCancelled {
                try? await Task.sleep(for: interval)
                guard !Task.isCancelled, let self else { return }
                if self.inFlight == 0 { await self.refresh() }
            }
        }
    }

    /// A view went away; with the last one the poll stops.
    func end() {
        guard holders > 0 else { return }
        holders -= 1
        guard holders == 0 else { return }
        pollTask?.cancel()
        pollTask = nil
    }

    // MARK: Engine

    /// Asks `device.list` now.
    func refresh() async {
        let request = nextRequest
        nextRequest += 1
        inFlight += 1
        defer { inFlight -= 1 }
        do {
            let client = try await engine()
            let list = try await client.call(RPCMethods.DeviceList.self, .init(), timeout: rpcTimeout).devices
            guard request > appliedRequest else { return }
            appliedRequest = request
            devices = list.map(EngineDevice.init)
            load = .loaded
        } catch {
            guard request > appliedRequest else { return }
            appliedRequest = request
            if !EngineDataStatus.isUnreachable(error) {
                Logger.pairing.error("device.list on the engine failed: \(String(describing: error), privacy: .public)")
            }
            devices = []
            load = .noConnection
        }
    }

    /// «Desvincular» one device: one `device.revoke`, which also cuts its connections, then
    /// the list again, whether it worked or not (`not_found` when someone else revoked
    /// it first).
    func revoke(_ deviceID: String) async {
        failure = nil
        await revokeOne(deviceID)
        await refresh()
    }

    /// «Desvincular todos»: one `device.revoke` per device the engine has now. True
    /// when the engine answered and no revoke failed.
    @discardableResult
    func revokeAll() async -> Bool {
        failure = nil
        await refresh()
        guard load == .loaded else { return false }
        for device in devices {
            await revokeOne(device.id)
        }
        await refresh()
        return failure == nil && load == .loaded
    }

    private func revokeOne(_ deviceID: String) async {
        do {
            let client = try await engine()
            _ = try await client.call(RPCMethods.DeviceRevoke.self, .init(deviceID: deviceID), timeout: rpcTimeout)
        } catch {
            Logger.pairing.error("device.revoke on the engine failed: \(String(describing: error), privacy: .public)")
            failure = EnginePairingFailure(title: L10n.engineDeviceRevokeFailedTitle, error: error)
        }
    }
}
