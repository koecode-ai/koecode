// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A remote engine without connection where the Mac would offer its projects, agents or folders:
// the explanation the iPhone shows too (`EngineOfflineExplanation`) and the way out, so a form
// never offers what an unreachable engine said last.

import SwiftUI

/// The window owns the sheet so dismissing the originating popover cannot dismiss it.
@MainActor
struct MacNoticeRouter {
    let engines: MacEngines
    let navigation: AppNavigationModel
    let repair: (PairedMac) -> Void
    let download: (URL) -> Void

    func actions(_ id: UUID, name: String) -> EngineNoticeActions {
        EngineNoticeActions(id: id, name: name) { key, action in
            let local = key == MacEngines.localKey
            let entry = engines.entry(key)
            guard local || entry != nil else { return }
            switch action {
            case .details: navigation.stack.push(.engine(key))
            case .pairAgain:
                if let entry { repair(entry) }
            case .retry:
                if local {
                    Task { _ = try? await engines.localEngine?() }
                } else {
                    engines.retry(key)
                }
            case .updateApp: download(URL(string: "https://get.koecode.ai/desktop/mac/KoeCode.dmg")!)
            }
        }
    }
}

extension EnvironmentValues {
    @Entry var macNoticeRouter: MacNoticeRouter?
}

struct MacNoticeDestinations: ViewModifier {
    let engines: MacEngines
    @Environment(\.appNavigation) private var navigation
    @Environment(\.openURL) private var openURL
    @State private var repairing: PairedMac?

    func body(content: Content) -> some View {
        content
            .environment(\.macNoticeRouter, MacNoticeRouter(
                engines: engines, navigation: navigation, repair: { repairing = $0 },
                download: { openURL($0) }))
            .sheet(item: $repairing) { mac in
                AddEngineSheet(flow: engines.pairingFlow, repairing: mac)
            }
    }
}

/// «New session» and «New project» on a remote engine that is not connected: why, what to do,
/// «Reintentar» or «Volver a emparejar», and that another engine can be chosen.
struct MacEngineOfflineSection: View {
    let engine: MacOfflineEngine
    let engines: MacEngines
    /// The engine picker is on screen, so the footer says another engine can be chosen.
    let showsPicker: Bool

    var body: some View {
        MacCreateNotice(engine: engine, engines: engines, showsPicker: showsPicker)
            .modifier(MacNoticeDestinations(engines: engines))
    }
}

private struct MacCreateNotice: View {
    let engine: MacOfflineEngine
    let engines: MacEngines
    let showsPicker: Bool
    @Environment(\.macNoticeRouter) private var router

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let notice = engine.notice, let router {
                EngineOfflineExplanation(notice: notice, actions: router.actions(engine.key, name: engine.name),
                                         showsDetails: false)
            } else {
                EngineOfflineExplanation(name: engine.name, state: engine.state, status: engine.status)
                Button(L10n.retry) { router?.actions(engine.key, name: engine.name)(.retry) }
            }
            Text(showsPicker ? L10n.newSessionEngineOfflineOther : L10n.newSessionEngineOffline)
                .font(.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
