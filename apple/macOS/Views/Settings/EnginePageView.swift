// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import KoeWire

struct OwnEnginePage: View {
    @State private var showPairingSheet = false

    @Environment(EngineService.self) private var service

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Form {
                EngineSettingsSection()
                EngineConnectionSections(settings: service.settings) { .computer }
                EngineDevicesSections(showPairingSheet: $showPairingSheet)
            }
            .formStyle(.grouped)
            .scrollContentBackground(.hidden)
        }
        .sheet(isPresented: $showPairingSheet) { PairingSheetView() }
    }
}

/// The remote engine owns both the route history and the actions of this page.
struct RemoteEnginePage: View {
    let engines: MacEngines
    let engineKey: UUID
    /// The local engine's name, which a remote one with the same name is told apart from.
    let localName: String?

    @Environment(\.macNoticeRouter) private var router

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let mac = engines.entry(engineKey) {
                page(mac)
            }
        }
    }

    private func page(_ mac: PairedMac) -> some View {
        let connection = engines.connection(for: engineKey)
        let state = engines.state(of: engineKey)
        let name = engines.remoteRows(localName: localName).first { $0.id == engineKey }?.name
            ?? PairedMac.sanitizedName(mac.name)
        return Form {
            if state.isConnected, let connection, let info = connection.info {
                RemoteEngineFacts(connection: connection, info: info, fingerprint: engines.pinnedFingerprint(of: engineKey))
                EngineConnectionSections(settings: connection.settings) { connection.presentation.route }
            } else if let router {
                let actions = router.actions(engineKey, name: name)
                OfflineEngineSection(mac: mac, presentation: engines.remotePresentation(for: engineKey),
                                     actions: actions) {
                    engines.updateAdditional(of: engineKey, host: $0, port: $1)
                }
                .id(mac.deviceId)
            }
            UnlinkEngineSection(engines: engines, engineKey: engineKey, name: name)
        }
        .formStyle(.grouped)
        .scrollContentBackground(.hidden)
    }
}

private struct UnlinkEngineSection: View {
    let engines: MacEngines
    let engineKey: UUID
    let name: String
    @State private var showForget = false
    @State private var isForgetting = false

    var body: some View {
        Section {
            HStack {
                Button(role: .destructive) {
                    showForget = true
                } label: {
                    Text(L10n.engineCardUnlink).foregroundStyle(.red)
                }
                .disabled(isForgetting)
                if isForgetting {
                    ProgressView().controlSize(.small)
                }
            }
            .confirmationDialog(L10n.engineCardUnlinkTitle(name: name), isPresented: $showForget,
                                titleVisibility: .visible) {
                Button(L10n.unpair, role: .destructive) { forget() }
                Button(L10n.cancel, role: .cancel) {}
            } message: {
                Text(L10n.engineCardAgain)
            }
        }
    }

    private func forget() {
        isForgetting = true
        Task {
            await engines.forget(engineKey)
            isForgetting = false
        }
    }
}

/// The page of a remote engine out of view without Pro (`MacRegistry.hiddenMacs`): it is not
/// connected, so only what the Mac keeps of it, why it is not used, «Sign in» (Settings › Account)
/// and «Remove…». Nothing of it is edited while it needs Pro.
struct NeedsProEnginePage: View {
    let engines: MacEngines
    let engineKey: UUID
    /// The local engine's name, which a remote one with the same name is told apart from.
    let localName: String?

    @Environment(\.appNavigation) private var navigation

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let mac = engines.hiddenEntry(engineKey) {
                page(mac)
            }
        }
    }

    private func page(_ mac: PairedMac) -> some View {
        let name = engines.remoteRows(localName: localName).first { $0.id == engineKey }?.name
            ?? PairedMac.sanitizedName(mac.name)
        return Form {
            NeedsProEngineSection(mac: mac, name: name) {
                Button(L10n.enginesNeedsProSignIn) { navigation.stack.push(.section(.account)) }
            }
            UnlinkEngineSection(engines: engines, engineKey: engineKey, name: name)
        }
        .formStyle(.grouped)
        .scrollContentBackground(.hidden)
    }
}

/// An engine's live state: a dot and its text.
struct EngineStateBadge: View {
    let state: EngineLiveState

    var body: some View {
        HStack(spacing: 4) {
            Circle()
                .fill(state.color)
                .frame(width: 8, height: 8)
            Text(state.text)
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(1)
        }
    }
}
