// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import Sparkle

struct HelpSettingsView: View {
    @Environment(\.sparkleUpdater) private var updater
    @State private var canCheck = false
    @State private var showLicenses = false

    var body: some View {
        Form {
            Section {
                SettingsVersionRow()
                if let updater {
                    Toggle(L10n.autoUpdateCheck, isOn: Binding(
                        get: { updater.automaticallyChecksForUpdates },
                        set: { updater.automaticallyChecksForUpdates = $0 }
                    ))
                    Button(L10n.updateCheckButton) { updater.checkForUpdates() }
                        .buttonStyle(.bordered)
                        .disabled(!canCheck)
                        .onReceive(updater.publisher(for: \.canCheckForUpdates)) { canCheck = $0 }
                } else {
                    Text(L10n.updateOffNotPackaged).foregroundStyle(.secondary)
                }
            } header: {
                Label("KoeCode", systemImage: "info.circle")
            }

            Section {
                SettingsNavigationRow(open: { GuideNavigation.shared.open() }) { Text(L10n.guideOpen) }
                SettingsNavigationRow(open: { GuideNavigation.shared.open(.whatsNew) }) { Text(L10n.whatsNewMenu) }
                SettingsNavigationRow(open: { showLicenses = true }) { Text(L10n.settingsLicenses) }
                PrivacyPolicyLink()
            } header: {
                Label(L10n.help, systemImage: "questionmark.circle")
            }

        }
        .sheet(isPresented: $showLicenses) {
            NavigationStack {
                LicensesView()
                    .toolbar {
                        ToolbarItem(placement: .confirmationAction) {
                            Button(L10n.close) { showLicenses = false }
                        }
                    }
            }
            .frame(width: 560, height: 520)
        }
        .formStyle(.grouped)
        .scrollContentBackground(.hidden)
    }
}

#Preview {
    HelpSettingsView()
        .frame(width: 500)
        .padding()
}
