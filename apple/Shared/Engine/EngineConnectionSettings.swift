// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation

/// One per client. Only the frame reader publishes confirmed values. Draft text
/// and confirmation dialogs belong to the form, never to the connection.
@MainActor @Observable
final class EngineConnectionSettings {
    nonisolated enum Role: Sendable {
        case unavailable
        case local
        case paired(@MainActor @Sendable (String) -> Bool)
    }

    nonisolated enum Edit: Sendable, Equatable {
        case direct(Bool), additional(String), remote(Bool), relay(Relay), rotate

        var isDirect: Bool {
            switch self {
            case .direct, .additional: true
            default: false
            }
        }
    }

    /// What the form reads apart: the local network, and the tunnel.
    nonisolated enum Area: Sendable { case direct, remote }

    private let role: Role
    @ObservationIgnored private weak var client: EngineClient?
    private var generation: UInt64 = 0
    private var identity: String?
    private var directFresh = false
    private var remoteFresh = false
    private(set) var online = false
    private(set) var direct: LocalNetworkStatus?
    private(set) var remote: RemoteStatus?
    private(set) var pending: Edit?
    private(set) var failure: String?
    private(set) var readFailures = Set<Area>()
    private var denied = Set<String>()

    nonisolated init(role: Role = .unavailable) { self.role = role }

    nonisolated var enabled: Bool {
        if case .unavailable = role { return false }
        return true
    }

    /// An engine answered at least once.
    var hasConnected: Bool { identity != nil }

    private var current: Bool {
        guard online, let identity else { return false }
        switch role {
        case .unavailable: return false
        case .local: return true
        case .paired(let matches): return matches(identity)
        }
    }

    func connected(_ client: EngineClient, generation: UInt64, id: String) {
        guard generation > self.generation else { return }
        self.generation = generation
        self.client = client
        online = true
        if identity != id {
            direct = nil
            remote = nil
            failure = nil
        }
        identity = id
        directFresh = false
        remoteFresh = false
        pending = nil
        denied.removeAll()
        readFailures.removeAll()
    }

    func disconnected(_ number: UInt64) {
        guard number == generation else { return }
        online = false
        // The reply may have been delivered just before close. Only the
        // suspended call knows whether it was lost.
    }

    func confirm(_ status: LocalNetworkStatus, generation: UInt64) {
        guard current, generation == self.generation else { return }
        var snapshot = status
        if snapshot.addresses == nil { snapshot.addresses = direct?.addresses }
        direct = snapshot
        directFresh = true
        readFailures.remove(.direct)
    }

    func confirm(_ status: RemoteStatus, generation: UInt64) {
        guard current, generation == self.generation else { return }
        var snapshot = status
        // Pairing material belongs to the route registry, never the form.
        snapshot.address = nil
        snapshot.forwardNodeKey = ""
        remote = snapshot
        remoteFresh = true
        readFailures.remove(.remote)
    }

    func readFailed(_ area: Area, generation: UInt64) {
        guard current, generation == self.generation else { return }
        readFailures.insert(area)
        if area == .direct { directFresh = false }
        if area == .remote { remoteFresh = false }
    }

    var privateConnection: Bool {
        direct?.enabled == true && (remote?.relay?.kind == .own || remote?.relay?.kind == RelayKind.none)
    }

    /// Check the combination after a proposed edit, including the saved
    /// preference when switching away from "none".
    func localOnly(after edit: Edit? = nil) -> Bool {
        guard let network = self.direct, let tunnel = self.remote else { return false }
        var direct = network.enabled
        var remote = tunnel.enabled
        var relay = tunnel.relay?.kind
        switch edit {
        case .direct(let value): direct = value
        case .remote(let value): remote = value
        case .relay(let value): relay = value.kind
        default: break
        }
        return !direct && (!remote || relay == RelayKind.none)
    }

    func interrupts(_ path: EngineConnectionPath?, edit: Edit) -> Bool {
        guard let path, path != .computer else { return false }
        switch edit {
        case .direct(false): return !path.isTailcat
        case .remote(false), .relay, .rotate: return path.isTailcat
        default: return false
        }
    }

    func canEdit(_ edit: Edit) -> Bool {
        guard current, pending == nil, !denied.contains(edit.method) else { return false }
        // A destructive change needs both sides of the local-only warning.
        switch edit {
        case .direct(false) where !remoteFresh: return false
        case .remote(false), .relay:
            if !directFresh { return false }
        default: break
        }
        switch edit {
        case .direct, .additional: return directFresh
        case .relay: return remoteFresh && remote?.relayFixed != true
        case .remote, .rotate: return remoteFresh
        }
    }

    func refresh() async {
        guard current, pending == nil else { return }
        await client?.refreshSettings(generation)
    }

    @discardableResult
    func apply(_ edit: Edit) async -> Bool {
        guard canEdit(edit), let client else { return false }
        if case .relay(let relay) = edit, relay.kind == .own {
            guard let url = relay.url.flatMap({ URLComponents(string: $0) }),
                  url.scheme?.lowercased() == "https", url.host?.isEmpty == false,
                  url.user == nil, url.password == nil else {
                failure = L10n.remoteAccessUrlInvalid
                return false
            }
        }
        let number = generation
        pending = edit
        failure = nil
        defer { if generation == number { pending = nil } }
        do {
            try await client.changeSettings(edit, generation: number)
            return generation == number
        } catch {
            guard generation == number else { return false }
            if case EngineRPCError.engine(let rejection) = error {
                if rejection.code == .unauthorized {
                    denied.insert(edit.method)
                    failure = L10n.connectionSettingsDenied
                } else {
                    switch edit {
                    case .relay: failure = L10n.remoteAccessRelayFailed
                    case .rotate: failure = L10n.remoteAccessRotateFailed
                    case .remote: failure = L10n.remoteAccessSetFailed
                    case .additional: failure = L10n.localNetworkAddressInvalid
                    case .direct: failure = L10n.localNetworkSetFailed
                    }
                }
            } else {
                failure = L10n.connectionSettingsLost
                if edit.isDirect { directFresh = false } else { remoteFresh = false }
                await client.refreshSettings(number)
            }
            return false
        }
    }
}

extension EngineConnectionSettings.Edit {
    var method: String {
        switch self {
        case .direct, .additional: RPCMethods.LocalNetworkSet.name
        case .remote, .relay: RPCMethods.RemoteSet.name
        case .rotate: RPCMethods.RemoteRotate.name
        }
    }
}
