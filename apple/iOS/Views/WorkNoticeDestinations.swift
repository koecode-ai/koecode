// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// The sheet belongs to the window (or the open form), so closing the
/// notice or recovering its connection cannot take the destination with it.
enum WorkNoticeSheet: Identifiable {
    case details(UUID)
    case repair(PairingRepair)

    var id: UUID {
        switch self {
        case .details(let id): id
        case .repair(let repair): repair.id
        }
    }
}

@MainActor
struct WorkNoticeRouter {
    let visible: (UUID) -> PairedMac?
    let connection: (UUID) -> HostConnection?
    let retry: (UUID) -> Void
    var push: ((PhoneRoute) -> Void)?
    let present: (WorkNoticeSheet) -> Void
    let openURL: (URL) -> Void

    func perform(_ id: UUID, _ action: EngineConnectionNotice.Action) {
        guard let mac = visible(id) else { return }
        switch action {
        case .retry: retry(id)
        case .details:
            if let push { push(.engine(id)) } else { present(.details(id)) }
        case .pairAgain:
            // The tunnel's loopback endpoint cannot accept a PIN.
            let routes = mac.routes.snapshot
            let last = connection(id)?.currentHost
            let host = routes.first { $0.host == last } ?? routes.first
            present(.repair(PairingRepair(mac: mac, host: host?.host ?? "")))
        case .updateApp:
            // Same listing as assets/mobile-apps, in the device's storefront.
            openURL(URL(string: "https://apps.apple.com/app/id6758522991")!)
        }
    }
}

struct WorkNoticeAction: Sendable {
    let perform: @MainActor @Sendable (UUID, EngineConnectionNotice.Action) -> Void

    func actions(id: UUID, name: String) -> EngineNoticeActions {
        EngineNoticeActions(id: id, name: name) { id, action in perform(id, action) }
    }
}

extension EnvironmentValues {
    @Entry var workNoticeAction = WorkNoticeAction { _, _ in }
}

struct WorkNoticeDestinations: ViewModifier {
    var push: ((PhoneRoute) -> Void)?
    @Environment(iOSServices.self) private var services
    @Environment(\.openURL) private var openURL
    @State private var sheet: WorkNoticeSheet?

    func body(content: Content) -> some View {
        let router = WorkNoticeRouter(
            visible: { id in services.macRegistry.visibleMacs.first { $0.id == id } },
            connection: { services.activeHost.connections[$0] },
            retry: services.connectEngine, push: push,
            present: { sheet = $0 }, openURL: { openURL($0) })
        content
            .environment(\.workNoticeAction, WorkNoticeAction { router.perform($0, $1) })
            .sheet(item: $sheet) { destination in
                switch destination {
                case .details(let id): MacDetailView(macId: id)
                case .repair(let repair): AddMacPairingView(repairing: repair)
                }
            }
    }
}
