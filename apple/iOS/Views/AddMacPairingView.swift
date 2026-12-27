// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// A saved Mac to pair again, and the host to reach it by.
struct PairingRepair: Identifiable {
    let mac: PairedMac
    let host: String
    var id: UUID { mac.id }

    /// Pairing `mac` again towards the host its connection last used, else its saved local or
    /// remote host; nil when it has none.
    init?(mac: PairedMac, connection: HostConnection?) {
        let host = connection?.currentHost ?? (mac.localHost.isEmpty ? mac.remoteHost : mac.localHost) ?? ""
        guard !host.isEmpty else { return nil }
        self.init(mac: mac, host: host)
    }

    init(mac: PairedMac, host: String) {
        self.mac = mac
        self.host = host
    }
}

struct AddMacPairingView: View {
    var repairing: PairingRepair? = nil

    var body: some View {
        OnboardingView(adding: repairing)
    }
}

struct EngineLimitNotice: View {
    @Environment(MacRegistry.self) private var registry
    @Environment(\.dismiss) private var dismiss
    @State private var signingIn = false
    @State private var unlinking = false

    var body: some View {
        VStack(spacing: 16) {
            Text(L10n.engineCardWindowOne).font(.title2.bold())
            Text(L10n.engineMobileLimit).foregroundStyle(.secondary)
            Button { signingIn = true } label: {
                Text(L10n.accountSignIn).frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent).controlSize(.large)
            if let mac = registry.visibleMacs.first {
                Button(L10n.engineCardUnlink, role: .destructive) { unlinking = true }
                    .modifier(UnpairConfirmation(mac: mac, isPresented: $unlinking) { dismiss() })
            }
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: 430)
        .padding(24)
        .sheet(isPresented: $signingIn) {
            NavigationStack {
                ProAccountSettingsView()
                    .navigationTitle(SettingsCategory.account.displayName)
                    .toolbar {
                        ToolbarItem(placement: .confirmationAction) {
                            Button(L10n.done) { signingIn = false }
                        }
                    }
            }
        }
    }
}
