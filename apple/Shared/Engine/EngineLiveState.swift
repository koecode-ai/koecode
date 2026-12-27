// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// An engine's live state for the views: the iPhone's and iPad's status strip and Settings,
// and the Mac's Settings › Engines; and the name of the path a connection takes.

import SwiftUI

/// An engine's live state, as its connection last said.
enum EngineLiveState: Equatable {
    case connected
    case connecting
    case reconnecting
    /// Not connected; the reason of the last failed attempt, when there is one.
    case offline(String?)
    /// Paired, but out of view without Pro (`ProEngines.hiddenEngines`): never connected.
    case needsPro

    @MainActor
    init(_ connection: HostConnection?) {
        guard let connection else {
            self = .offline(nil)
            return
        }
        #if DEBUG
        if connection.showsConnectedForScreenshots { self = .connected; return }
        #endif
        self = connection.presentation.liveState
    }

    var isAttempting: Bool { self == .connecting || self == .reconnecting }

    var isConnected: Bool { self == .connected }

    var color: Color {
        switch self {
        case .connected: .green
        case .connecting, .reconnecting: .gray
        case .offline(let reason): reason == nil ? .gray : .red
        case .needsPro: .purple
        }
    }

    var text: String {
        switch self {
        case .connected: L10n.connected
        case .connecting: L10n.engineNoticeConnecting
        case .reconnecting: L10n.engineNoticeReconnecting
        case .offline(let reason): reason.map(L10n.engineOfflineReason) ?? L10n.engineOffline
        case .needsPro: L10n.enginesStateNeedsPro
        }
    }
}

extension EngineLiveState {
    /// A paired engine's state as the engine lists show it: «Needs Pro» while it is out of view without Pro
    /// (`MacRegistry.hiddenMacs`), otherwise its connection's. The one mapping the Mac's Settings › Engines and
    /// the phones' connection settings read.
    @MainActor
    init(_ connection: HostConnection?, engine id: UUID, in registry: MacRegistry) {
        self = registry.hiddenMacs.contains { $0.id == id } ? .needsPro : EngineLiveState(connection)
    }
}

extension EngineLiveState {
    /// What a tap on an engine's row in the iPhone's and iPad's Settings › Connection does.
    enum RowTap: Equatable {
        /// Opens the engine's page, as its (i) does.
        case openDetail
        /// Tries to connect again, as a Wi-Fi network's row does.
        case connect
    }

    /// A connected engine has nothing to try again, and one out of view without Pro is never dialled (its
    /// page says why): both open their page. Any other tries again; while its first attempt is on its way
    /// (`connecting`) that try never steps on it, and the row stays the one that connects.
    var rowTap: RowTap {
        switch self {
        case .connected, .needsPro: .openDetail
        case .connecting, .reconnecting, .offline: .connect
        }
    }

    /// The row's VoiceOver hint: what a tap does in this state.
    var rowTapHint: String {
        switch rowTap {
        case .openDetail: L10n.engineRowOpensDetailsHint
        case .connect: L10n.engineRowConnectsHint
        }
    }
}

extension EngineConnectionPath {
    /// The path's name in the engine's details.
    var localizedName: String {
        switch self {
        case .computer: L10n.enginesThisComputer
        case .direct: L10n.localNetworkTitle
        case .tailcat: L10n.remoteAccess
        case .lan: L10n.connectionPathLan
        case .tailscale: L10n.connectionPathVpn(vpn: L10n.connectionPathTailscale)
        case .tailcatDirect: L10n.connectionPathTailcatDirect
        case .tailcatRelay: L10n.connectionPathTailcatRelay
        }
    }
}

/// Semantic identity for announcements includes the specific refusal, never the retry count.
enum EngineConnectionNotice: Equatable {
    case attempting(returning: Bool)
    case failed(HostConnectionStatus)

    enum Action: String {
        case retry
        case pairAgain = "pair_again"
        case updateApp = "update_app"
        case details = "engine_details"

        var title: String {
            switch self {
            case .retry: L10n.retry
            case .pairAgain: L10n.hostRepairAction
            case .updateApp: L10n.update
            case .details: L10n.engineDetails
            }
        }
    }

    enum Reason: String {
        case unreachable
        case pairAgain = "pair_again"
        case updateEngine = "update_engine"
        case updateApp = "update_app"
        case localStartFailed = "local_start_failed"
    }

    var reason: Reason? {
        guard case .failed(let status) = self else { return nil }
        switch status {
        case .notPaired, .certificateRejected, .revoked: return .pairAgain
        case .macNeedsUpdate: return .updateEngine
        case .updateRequired: return .updateApp
        case .localStartFailed: return .localStartFailed
        case .unreachable: return .unreachable
        default: return nil
        }
    }

    var autoRetry: Bool { reason == .unreachable }

    var icon: String? {
        switch reason {
        case .unreachable: "bolt.horizontal.circle"
        case .pairAgain: "lock.trianglebadge.exclamationmark"
        case .updateEngine, .updateApp: "arrow.up.circle"
        case .localStartFailed: "power"
        case nil: nil
        }
    }

    var actions: [Action] {
        switch reason {
        case nil: [.details]
        case .pairAgain: [.pairAgain, .details]
        case .updateApp: [.updateApp, .details]
        default: [.retry, .details]
        }
    }

    var title: String {
        switch self {
        case .attempting(let returning): returning ? L10n.engineNoticeReconnecting : L10n.engineNoticeConnecting
        case .failed(let status): status.message ?? L10n.engineOffline
        }
    }

    var detail: String? {
        if case .failed(let status) = self { return status.detail }
        return nil
    }

    var displayDetail: String? {
        self == .failed(.notPaired) ? nil : detail
    }

    var advice: String {
        switch self {
        case .attempting: L10n.engineNoticeQueue
        case .failed(let status): status.remedy ?? L10n.engineRemedyUnreachable
        }
    }

    func label(engine: String) -> String {
        let reason = displayDetail.map { L10n.engineNoticeDetail(reason: title, detail: $0) } ?? title
        return L10n.engineStatusLabel(engine: engine, status: self.reason == nil ? title : L10n.engineNoticeFailed(reason: reason))
    }
}

/// Reduced at the owner, even when no session or settings page is on screen.
struct EnginePresentation: Equatable {
    private(set) var status: HostConnectionStatus = .disconnected
    private(set) var everConnected = false
    private(set) var route: EngineConnectionPath?
    private(set) var lostAt: Date?

    var notice: EngineConnectionNotice? {
        if status.isFailure { return .failed(status) }
        return status == .connecting ? .attempting(returning: everConnected) : nil
    }

    var liveState: EngineLiveState {
        switch status {
        case .connected: .connected
        case .connecting: everConnected ? .reconnecting : .connecting
        case .disconnected: .offline(nil)
        default: .offline(status.message)
        }
    }

    /// A deliberate suspension ends the physical route but leaves the last presentation alone.
    mutating func receive(_ signal: HostConnectionStatus, path: EngineConnectionPath? = nil, now: Date = .now) {
        if signal == .connected {
            everConnected = true
            route = path
            lostAt = nil
        } else {
            if route != nil && lostAt == nil { lostAt = now }
            if signal == .disconnected || (signal == .connecting && status.isFailure) { return }
        }
        status = signal
    }

    /// Only changes to the underlying signal can change the notice or announce recovery.
    func notifyChange(from previous: HostConnectionStatus,
                      to observer: ((EngineLiveState, EngineConnectionNotice?) -> Void)?) {
        guard previous != status else { return }
        observer?(liveState, notice)
    }

    mutating func abandon() {
        if !status.isFailure { receive(.unreachable) }
    }

    func lastRoute(at now: Date = .now) -> String? {
        guard let route, let lostAt else { return nil }
        let seconds = Int(now.timeIntervalSince(lostAt))
        let duration: String
        switch seconds {
        case ...0: return L10n.connectionPathRecent(route: route.localizedName)
        case 1..<60: duration = L10n.engineDurationSeconds(seconds: String(seconds))
        case 60..<3600: duration = L10n.engineDurationMinutes(minutes: String(seconds / 60))
        case 3600..<86400: duration = L10n.engineDurationHours(hours: String(seconds / 3600))
        default: duration = L10n.engineDurationDays(days: String(seconds / 86400))
        }
        return L10n.connectionPathLast(route: route.localizedName, duration: duration)
    }
}
