// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

struct SettingsEngine: Identifiable {
    let id: UUID
    let name: String
    let state: EngineLiveState

    var title: String { state.isConnected ? name : name + " · " + state.text }

    func context(count: Int) -> String? {
        #if os(macOS)
        guard count > 1 else { return nil }
        if id == MacEngines.localKey { return L10n.agentsLocalContext }
        #endif
        return name
    }

    static func selected(_ saved: String, in engines: [Self]) -> Self? {
        engines.first { $0.id.uuidString == saved } ?? engines.first
    }
}

struct SettingsEnginePicker: View {
    let engines: [SettingsEngine]
    @Binding var selection: String
    var showUnavailable = false

    var body: some View {
        if engines.count > 1 {
            Section {
                Picker(L10n.settingsViewEngine, selection: $selection) {
                    ForEach(engines) { engine in
                        Text(engine.title).tag(engine.id.uuidString).selectionDisabled(!showUnavailable && !engine.state.isConnected)
                    }
                }
                .pickerStyle(.menu)
                .agentPickerRow(L10n.settingsViewEngine)
            } header: { Label(L10n.agentsEngine, systemImage: "server.rack") }
        }
    }
}

extension View {
    @ViewBuilder func agentMenu(selection: AgentChoice?) -> some View {
        #if os(iOS)
        if let selection {
            Menu {
                self.pickerStyle(.inline)
            } label: {
                HStack(spacing: 5) {
                    AgentIconView(icon: selection.icon, size: 16)
                    Text(selection.title).lineLimit(1)
                    Image(systemName: "chevron.up.chevron.down").font(.caption2)
                }
            }
        } else {
            self.pickerStyle(.menu)
        }
        #else
        self.pickerStyle(.menu)
        #endif
    }

    /// Keep long labels and hints on the leading side, even in a compact form.
    @ViewBuilder func agentPickerRow(_ title: String, detail: String? = nil) -> some View {
        #if os(iOS)
        HStack {
            VStack(alignment: .leading, spacing: 4) {
                Text(title)
                if let detail {
                    Text(detail).font(.caption).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            Spacer(minLength: 4)
            self.labelsHidden().imageScale(.small).layoutPriority(1)
        }
        #else
        self
        #endif
    }
}
