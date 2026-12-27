// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import ServiceManagement
import SwiftUI

struct GeneralSettingsView: View {
    @AppStorage("sleepPreventionMode") private var sleepPreventionMode: SleepPreventionMode = .never
    @Environment(PowerManagementService.self) private var powerService
    @Environment(MacOpenPanels.self) private var openPanels
    @Environment(\.scenePhase) private var scenePhase
    @State private var loginStatus = SMAppService.mainApp.status
    @State private var loginFailed = false

    var body: some View {
        let settings = openPanels.engineHost?.agentSettings
        Form {
            SharedAppearanceSection()
            Section {
                Picker(selection: Binding(get: { powerService.activeMode }, set: setSleep)) {
                    ForEach(SleepPreventionMode.allCases) { mode in
                        Text(mode.localizedName).tag(mode)
                    }
                } label: {
                    VStack(alignment: .leading) {
                        Text(L10n.sleepPrevention)
                        Text(powerService.activeMode.localizedDescription)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }
                if powerService.failed {
                    Text(L10n.sleepPreventionFailed).foregroundStyle(.red)
                }
                SharedSettingToggleRow(
                    title: L10n.startAtLogin,
                    description: L10n.startAtLoginDescription,
                    isOn: Binding(get: { loginStatus == .enabled }, set: setLogin)
                )
                if loginFailed || loginStatus == .requiresApproval {
                    Text(L10n.startAtLoginFailed).foregroundStyle(.red)
                }
            } header: {
                Label(L10n.system, systemImage: "desktopcomputer")
            }

            Section {
                SessionDefaultViewPicker()
                SessionRestoreRows(settings: settings)
            } header: {
                Label(L10n.sessionsSection, systemImage: "rectangle.stack")
            }
        }
        .formStyle(.grouped)
        .scrollContentBackground(.hidden)
        .onChange(of: scenePhase) { _, phase in
            if phase == .active { loginStatus = SMAppService.mainApp.status }
        }
    }

    private func setSleep(_ mode: SleepPreventionMode) {
        powerService.updateMode(mode)
        sleepPreventionMode = powerService.activeMode
    }

    private func setLogin(_ enabled: Bool) {
        let service = SMAppService.mainApp
        do {
            if enabled {
                try service.register()
            } else {
                try service.unregister()
            }
            loginFailed = false
        } catch {
            loginFailed = true
        }
        loginStatus = service.status
    }
}
