// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// General settings view shared between macOS and iOS.
// The theme is stored locally per device, not synced via iCloud.

import KoeWire
import SwiftUI

// MARK: - App Theme

public enum AppTheme: String, CaseIterable {
    case system
    case light
    case dark

    public var displayName: String {
        switch self {
        case .system: return L10n.themeSystem
        case .light: return L10n.themeLight
        case .dark: return L10n.themeDark
        }
    }

    public var icon: String {
        switch self {
        case .system: return "rectangle.on.rectangle"
        case .light: return "sun.max"
        case .dark: return "moon"
        }
    }

    public var colorScheme: ColorScheme? {
        switch self {
        case .system: return nil
        case .light: return .light
        case .dark: return .dark
        }
    }
}

struct SharedAppearanceSection: View {
    @AppStorage("appTheme") private var appTheme: AppTheme = .dark

    var body: some View {
        // MARK: - Apariencia
        Section {
            // The section header already names it; the row is just the
            // segmented picker, stretched so the three labels never wrap
            HStack(spacing: 0) {
                ForEach(AppTheme.allCases, id: \.self) { theme in
                    SharedThemeButton(
                        theme: theme,
                        isSelected: appTheme == theme,
                        action: { appTheme = theme }
                    )
                    .frame(maxWidth: .infinity)
                }
            }
            .background(Color.primary.opacity(0.1))
            .cornerRadius(8)
            #if os(iOS)
            ScreenDurationPicker()
            #endif
        } header: {
            Label(L10n.appearance, systemImage: "paintbrush")
        }
    }
}

struct SessionDefaultViewPicker: View {
    @AppStorage(SessionDefaultView.key) private var selection = SessionDefaultView.own.rawValue

    private var description: String {
        #if os(macOS)
        L10n.openSessionsInComputerDescription
        #else
        L10n.openSessionsInDeviceDescription
        #endif
    }

    var body: some View {
        HStack {
            VStack(alignment: .leading) {
                Text(L10n.openSessionsIn)
                Text(description)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 4)
            Picker(L10n.openSessionsIn, selection: $selection) {
                #if os(macOS)
                Text(L10n.openSessionsInTerminal).tag(SessionView.terminal.rawValue)
                Text(L10n.openSessionsInChat).tag(SessionView.chat.rawValue)
                #else
                Text(L10n.openSessionsInChat).tag(SessionView.chat.rawValue)
                Text(L10n.openSessionsInTerminal).tag(SessionView.terminal.rawValue)
                #endif
            }
            .labelsHidden()
            .pickerStyle(.menu)
            .fixedSize()
        }
    }
}

struct SessionRestoreRows: View {
    let settings: EngineAgentSettings?

    var body: some View {
        SharedSettingToggleRow(
            title: L10n.restoreSessions, description: L10n.restoreSessionsDescription,
            isOn: Binding(get: { settings?.settings?.restoreSessions ?? true },
                          set: { settings?.update(.restoreSessions($0)) })
        )
        .disabled(settings?.settings?.restoreSessions == nil || settings?.status != .ready)
        if let settings, settings.settings?.restoreSessions == true, let on = settings.settings?.startOnUse {
            SharedSettingToggleRow(
                title: L10n.startOnUse, description: L10n.startOnUseDescription,
                isOn: Binding(get: { on }, set: { settings.update(.startOnUse($0)) })
            )
            .disabled(settings.status != .ready)
        }
        if let error = settings?.lastWriteError {
            Text(error).font(.caption).foregroundStyle(.red)
        }
    }
}

#if os(iOS)
struct SharedGeneralSettingsView: View {
    @Environment(MacRegistry.self) private var registry
    @Environment(iOSServices.self) private var services
    @AppStorage("agentsSettingsEngine") private var saved = ""

    @ViewBuilder private var restoration: some View {
        let paired = registry.visibleMacs
        let connections = services.activeHost.connections
        let engines = paired.map { mac in
            SettingsEngine(id: mac.id, name: paired.displayName(of: mac),
                           state: EngineLiveState(connections[mac.id], engine: mac.id, in: registry))
        }
        if let current = SettingsEngine.selected(saved, in: engines) {
            if engines.count > 1 {
                SettingsEnginePicker(engines: engines, selection: Binding(get: { current.id.uuidString }, set: { saved = $0 }))
            }
            SessionRestoreRows(settings: connections[current.id]?.agentSettings)
        }
    }

    var body: some View {
        Form {
            SharedAppearanceSection()
            Section {
                SessionDefaultViewPicker()
                #if DEBUG
                if ScreenshotDemo.scene == .settingsGeneral {
                    SessionRestoreRows(settings: AgentsSettingsDemo.general)
                } else {
                    restoration
                }
                #else
                restoration
                #endif
            } header: {
                Label(L10n.sessionsSection, systemImage: "rectangle.stack")
            }
        }
        .formStyle(.grouped)
    }
}
#endif

// MARK: - Setting Toggle Row

struct SharedSettingToggleRow: View {
    let title: String
    let description: String?
    @Binding var isOn: Bool

    var body: some View {
        Toggle(isOn: $isOn) {
            VStack(alignment: .leading, spacing: 4) {
                Text(title)
                if let description, !description.isEmpty {
                    Text(description)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }
}

// MARK: - Theme Button

struct SharedThemeButton: View {
    let theme: AppTheme
    let isSelected: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Image(systemName: theme.icon)
                    .font(.system(size: 13))
                Text(theme.displayName)
                    .font(.system(size: 13))
                    .lineLimit(1)
                    .fixedSize()
            }
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .frame(maxWidth: .infinity)
            .background(isSelected ? Color.accentColor : Color.clear)
            .foregroundColor(isSelected ? .white : .primary)
            .cornerRadius(6)
        }
        .buttonStyle(.plain)
    }
}

#if os(iOS)
#Preview {
    SharedGeneralSettingsView()
}
#endif
