// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Bottom buttons of the sidebar: iOS indicator and settings button.

import SwiftUI

struct SidebarBottomView: View {
    @Environment(MacOSServices.self) private var macOSServices
    @Binding var showPairingSheet: Bool
    @Environment(\.appNavigation) private var navigation
    var onSettingsTapped: () -> Void
    let isSettingsMode: Bool

    var body: some View {
        VStack(spacing: 4) {
            let engine = macOSServices.engineService.presentation
            if let notice = engine.notice {
                DeviceConnectionIndicator(
                    state: .engine(name: macOSServices.openPanels.actions.localEngineDisplayName,
                                   status: notice.title, color: engine.liveState.color,
                                   attempting: engine.liveState.isAttempting),
                    icon: "desktopcomputer",
                    onTap: { navigation.stack.push(.engine(MacEngines.localKey)) })
            } else {
                EngineDeviceIndicator(model: macOSServices.engineDevices, onTap: handleEngineIndicatorTap)
                    .sheet(isPresented: $showPairingSheet) { PairingSheetView() }
            }

            Button(action: onSettingsTapped) {
                HStack {
                    Image(systemName: "gearshape")
                    Text(L10n.settings)
                    Spacer()
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(isSettingsMode ? Color.accentColor.opacity(0.2) : Color.clear)
                .cornerRadius(6)
            }
            .buttonStyle(SidebarButtonStyle())
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 8)
    }

    private func handleEngineIndicatorTap() {
        if macOSServices.engineDevices.indicatorOpensPairing {
            showPairingSheet = true
        } else {
            // A link: back returns to what was on screen.
            navigation.stack.push(.engine(MacEngines.localKey))
        }
    }
}

/// The devices indicator: the engine's `device.list`, polled while it is shown.
private struct EngineDeviceIndicator: View {
    let model: EngineDevicesModel
    let onTap: () -> Void

    var body: some View {
        DeviceConnectionIndicator(state: model.connectionState, icon: "iphone", onTap: onTap)
            .onAppear { model.begin() }
            .onDisappear { model.end() }
    }
}
