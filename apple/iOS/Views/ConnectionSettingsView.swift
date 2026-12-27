// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Connection settings shared between iPhone and iPad: the paired engines, all connected at once,
// each with its live state (tapping a connected one opens its detail, one without connection tries
// it again; the info button opens the detail), then those kept out of view without Pro, «Needs Pro»,
// never connected; adding another engine, and the sessions.

import SwiftUI

struct ConnectionSettingsView: View {
    @Environment(MacRegistry.self) var macRegistry
    @Environment(iOSServices.self) var services
    @Environment(AppState.self) var appState
    @Environment(CertificateService.self) var certificateService
    @Environment(\.phoneNavigation) private var phoneNavigation

    // MARK: - State

    @State private var showAddMac = false
    @Environment(\.settingsInIsland) private var inIsland
    @Environment(\.appNavigation) private var navigation
    @State private var detail: UUID?

    /// The shown engines, most recently connected first, then the ones out of view without Pro in
    /// the order they were paired: none disappears without a trace.
    private var sortedMacs: [PairedMac] {
        macRegistry.visibleMacs.sorted {
            ($0.lastConnectedAt ?? $0.addedAt) > ($1.lastConnectedAt ?? $1.addedAt)
        } + macRegistry.hiddenMacs
    }

    var body: some View {
        Form {
            // MARK: - Paired engines
            Section {
                ForEach(sortedMacs) { mac in
                    macRow(mac)
                }

                Button {
                    showAddMac = true
                } label: {
                    Label(L10n.addMac, systemImage: "plus")
                }
            } header: {
                Label(L10n.engineCardList, systemImage: "server.rack")
            } footer: {
                // «All connected at once» is not so while some need Pro.
                Text(macRegistry.hiddenMacs.isEmpty ? L10n.engineCardAuto : L10n.engineCardFree)
            }
        }
        .formStyle(.grouped)
        .sheet(isPresented: $showAddMac) {
            AddMacPairingView()
        }
        #if DEBUG
        .task {
            guard phoneNavigation == nil else { return }
            if ScreenshotDemo.scene == .engineNeedsPro {
                openDetail(DemoContent.Ids.otherMac)
                return
            }
            guard ScreenshotDemo.enginePage != nil else { return }
            try? await Task.sleep(for: .milliseconds(600))
            if !Task.isCancelled { openDetail(DemoContent.Ids.mac) }
        }
        #endif
        .navigationDestination(item: $detail) { id in
            MacDetailView(macId: id).pushedScreen()
        }
    }

    // MARK: - Rows

    /// A Wi-Fi settings style row: tapping tries an engine without connection again and opens a
    /// connected one's detail (`EngineLiveState.rowTap`), the (i) always opens it. Every engine shows
    /// its own connection's state.
    private func macRow(_ mac: PairedMac) -> some View {
        let state = EngineLiveState(services.activeHost.connections[mac.id], engine: mac.id, in: macRegistry)

        return Button {
            switch state.rowTap {
            case .openDetail: openDetail(mac.id)
            case .connect: services.connectEngine(mac.id)
            }
        } label: {
            HStack(spacing: 12) {
                // An engine out of view is dimmed: it is not one in use.
                Image(systemName: "desktopcomputer")
                    .foregroundStyle(state == .needsPro ? Color.secondary : Color.blue)
                    .font(.title3)

                VStack(alignment: .leading, spacing: 2) {
                    Text(mac.name)
                        .font(.body)
                        .foregroundStyle(state == .needsPro ? Color.secondary : Color.primary)
                    statusLine(for: mac, state: state)
                }

                Spacer()

                if state.isConnected {
                    Image(systemName: "checkmark.circle.fill")
                        .foregroundColor(.green)
                }

                Button {
                    openDetail(mac.id)
                } label: {
                    Image(systemName: "info.circle")
                        .foregroundColor(.blue)
                }
                .buttonStyle(.borderless)
                // Its own name, and not the row's hint: it always opens the page.
                .accessibilityLabel(L10n.engineDetails)
                .accessibilityHint("")
            }
        }
        .buttonStyle(.plain)
        .accessibilityHint(state.rowTapHint)
    }

    @ViewBuilder
    private func statusLine(for mac: PairedMac, state: EngineLiveState) -> some View {
        if state != .offline(nil) {
            // Offline with no reason (no attempt yet): when it last connected says more.
            EngineStatusLine(state: state)
        } else if let lastConnected = mac.lastConnectedAt {
            Text(L10n.lastConnected(when: lastConnected.formatted(.relative(presentation: .named))))
                .font(.caption)
                .foregroundColor(.secondary)
        } else {
            Text(L10n.neverConnected)
                .font(.caption)
                .foregroundColor(.secondary)
        }
    }

    // MARK: - Helpers

    /// Over the connection screen, Settings has its own NavigationStack.
    private func openDetail(_ macId: UUID) {
        if let phoneNavigation {
            phoneNavigation.open(.engine(macId))
        } else {
            if inIsland { navigation.openEngine(macId) } else { detail = macId }
        }
    }


}

extension AppNavigationModel {
    func openEngine(_ id: UUID) {
        stack.section(.engines)
        stack.push(.engine(id))
    }
}

// MARK: - Mac Detail

/// Also presented from the notice with its own sheet for pairing again.
struct MacDetailView: View {
    let macId: UUID

    var body: some View {
        MacDetailForm(macId: macId).modifier(WorkNoticeDestinations())
    }
}

private struct MacDetailForm: View {
    let macId: UUID

    @Environment(MacRegistry.self) var macRegistry
    @Environment(iOSServices.self) var services
    @Environment(CertificateService.self) var certificateService
    @Environment(\.dismiss) private var dismiss
    @Environment(\.appNavigation) private var navigation
    @Environment(\.settingsInIsland) private var settingsInIsland

    @Environment(\.workNoticeAction) private var action
    #if DEBUG
    @State private var demoSettings: EngineConnectionSettings?
    #endif
    @State private var showUnpairAlert = false

    private var details: EngineConnectionInfo? {
        #if DEBUG
        if let demo = ScreenshotDemo.engineDetails { return demo }
        #endif
        return connection?.info
    }

    private func settings(for connection: HostConnection) -> EngineConnectionSettings {
        #if DEBUG
        if let demoSettings { return demoSettings }
        #endif
        return connection.settings
    }

    private var mac: PairedMac? {
        macRegistry.macs.first { $0.id == macId }
    }

    /// Out of view without Pro: never connected, so nothing of its connection is shown or edited.
    private var needsPro: Bool {
        EngineLiveState(connection, engine: macId, in: macRegistry) == .needsPro
    }

    /// This engine's own connection: every paired engine has one.
    private var connection: HostConnection? {
        services.activeHost.connections[macId]
    }

    var body: some View {
        AdaptiveScreen(mac?.name ?? L10n.engineFallbackName, closePlacement: .navigationBarTrailing) {
            #if DEBUG
            ScrollViewReader { reader in
                engineForm
                    .task {
                        guard ScreenshotDemo.engineDetails != nil, let connection else { return }
                        demoSettings = ScreenshotDemo.connectionSettings(connection.client)
                        guard ScreenshotDemo.enginePage == .connections else { return }
                        try? await Task.sleep(for: .seconds(1))
                        reader.scrollTo("unlink", anchor: .bottom)
                    }
            }
            #else
            engineForm
            #endif
        }
        .modifier(UnpairConfirmation(mac: mac, isPresented: $showUnpairAlert, leave: leave))
    }

    private func fingerprint(for mac: PairedMac) -> String? {
        #if DEBUG
        if ScreenshotDemo.engineDetails != nil { return String(repeating: "7f42bc81fe2915c3", count: 4) }
        #endif
        return certificateService.pinnedCertificate(for: mac.id)
            .flatMap(PairingLink.spkiFingerprint(ofCertificateDER:))
    }

    private var engineForm: some View {
        Form {
            if let mac, !needsPro {
                if let connection, connection.presentation.liveState.isConnected, let info = details {
                    RemoteEngineFacts(connection: connection, info: info, fingerprint: fingerprint(for: mac))
                    let settings = settings(for: connection)
                    EngineConnectionSections(settings: settings) { connection.presentation.route }
                        .id(ObjectIdentifier(settings))
                } else {
                    OfflineEngineSection(mac: mac, presentation: connection?.presentation ?? EnginePresentation(),
                                         actions: action.actions(id: macId, name: mac.name), save: saveAddress)
                        .id(mac.deviceId)
                }
            } else if let mac {
                NeedsProEngineSection(mac: mac, name: mac.name) {
                    SettingsPageLink(route: .section(.account)) {
                        ProAccountSettingsView()
                            .navigationTitle(SettingsCategory.account.displayName)
                    } label: {
                        Text(L10n.enginesNeedsProSignIn)
                    }
                }
            }
            // MARK: - Unpair
            Section {
                Button(role: .destructive) {
                    showUnpairAlert = true
                } label: {
                    Text(L10n.engineCardUnlink)
                }
            }
            .id("unlink")
        }
        .formStyle(.grouped)
    }

    private func saveAddress(_ host: String, _ port: UInt16) -> Bool {
        let endpoint = host.isEmpty ? nil : EngineTCPEndpoint(host: host, port: port)
        guard !needsPro, macRegistry.setAdditional(endpoint, for: macId), let mac else { return false }
        connection?.setEndpoints(mac.routes.snapshot, reconnect: true)
        if connection == nil { services.connectEngine(macId) }
        return true
    }

    /// Back from the page, where the island's back leads on the iPad. Only from this page: the
    /// user may have left it while the engine was being forgotten.
    private func leave() {
        guard settingsInIsland else { return dismiss() }
        if navigation.stack.enginePage == macId { navigation.stack.back() }
    }
}

struct UnpairConfirmation: ViewModifier {
    let mac: PairedMac?
    @Binding var isPresented: Bool
    let leave: () -> Void
    @Environment(MacRegistry.self) private var macRegistry
    @Environment(iOSServices.self) private var services
    @Environment(CertificateService.self) private var certificateService

    func body(content: Content) -> some View {
        content
        .alert(L10n.engineCardUnlinkTitle(name: mac?.name ?? L10n.engineFallbackName), isPresented: $isPresented) {
            Button(L10n.cancel, role: .cancel) { }
            Button(L10n.unpair, role: .destructive) {
                Task { await unpairAndDismiss() }
            }
        } message: {
            Text(L10n.engineCardAgain)
        }
    }

    private func unpairAndDismiss() async {
        // The active Mac gets `device.unpair` and its connection stops for good; the next
        // Mac, if any, becomes the active one and connects.
        guard let mac else { return }
        await services.forgetMac(mac.id)
        if !macRegistry.isPaired {
            try? certificateService.deleteIdentity()
            services.resetMacSyncedState()
            services.appState.isLoadingSessions = false
            UserDefaults.clearPairingData()
        }
        leave()
    }
}

private extension UserDefaults {
    /// Clears the setup to go back to onboarding. Only for when no paired engine is left: their
    /// hosts live in MacRegistry, and the older keys here belong to earlier versions.
    static func clearPairingData() {
        let keys = ["localHost", "remoteHost", "linkedMacName", "onboardingResumeStep", "activeMacId"]
        for key in keys {
            standard.removeObject(forKey: key)
        }
        standard.set(false, forKey: "setupComplete")
    }
}
