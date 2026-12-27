// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

/// Controls inside an expanded agent row.
struct AgentPageSections: View {
    let page: AgentPage
    let catalog: EngineAgentCatalog
    let settings: EngineAgentSettings
    let isConnected: Bool
    let onRemoved: () -> Void

    @State private var confirmsRemoval = false
    @State private var removeError: String?
    @State private var isRemoving = false

    var body: some View {
        #if os(macOS)
        VStack(spacing: 0) {
            ForEach(subviews: fields) { field in
                Divider()
                field.padding(.vertical, 9)
            }
        }
        .padding(.leading, 32)
        #else
        fields
        #endif
    }

    @ViewBuilder private var fields: some View {
        if let error = page.lastError { Text(error).font(.caption).foregroundStyle(.red) }
        if let limitations = page.limitations { Text(limitations).font(.caption).foregroundStyle(.secondary) }
        if page.unavailableReason == nil && settings.settings != nil {
            Group {
                if let models = page.models { modelPicker(models) }
                if let efforts = page.efforts { effortPicker(efforts) }
                if let modes = page.modes { modePicker(modes) }
                if let value = page.newSession {
                    switchRow(L10n.agentShowInNewSession, value) { settings.update(.newSession(agent: page.id, $0)) }
                }
                if let value = page.plans {
                    switchRow(L10n.agentUseInPlans, value) { settings.update(.plans(agent: page.id, $0)) }
                }
            }
            .disabled(!isConnected || !settings.status.isReady)
        }
        if let command = page.userCommand {
            userCommandSection(command)
        }
    }

    // MARK: Mode, model, switches

    private func modePicker(_ modes: [AgentPage.ModeOption]) -> some View {
        let selected = modes.first(where: { $0.mode == page.selectedMode })
        return Picker(selection: Binding(
                get: { page.selectedMode?.rawValue ?? "" },
                set: { raw in
                    if let option = modes.first(where: { $0.id == raw }) {
                        settings.update(.permissionMode(agent: page.id, option.mode))
                    }
                }
            )) {
                ForEach(modes) { option in
                    Text(option.name).tag(option.id)
                }
            }
        label: {
            Text(L10n.agentsPermissionsLabel)
            if let detail = selected?.detail { Text(detail) }
        }
        .pickerStyle(.menu)
        .accessibilityValue(selected?.name ?? "")
        .agentPickerRow(L10n.agentsPermissionsLabel, detail: selected?.detail)
    }

    private func modelPicker(_ models: [AgentPage.ModelOption]) -> some View {
        let selected = models.first(where: { $0.value == page.selectedModel })
        return Picker(L10n.agentsModelLabel, selection: Binding(
            get: { page.selectedModel ?? "" },
            set: { id in
                let value = models.first(where: { $0.id == id })?.value
                settings.update(.model(agent: page.id, value))
            }
        )) {
            ForEach(models) { option in
                Text(option.name)
                    .lineLimit(1)
                    .help(option.name)
                    .tag(option.id)
            }
        }
        .pickerStyle(.menu)
        .accessibilityValue(selected?.name ?? page.selectedModel ?? "")
    }

    private func effortPicker(_ efforts: [AgentPage.ModelOption]) -> some View {
        let selected = efforts.first(where: { $0.value == page.selectedEffort })
        return Picker(L10n.agentsEffort, selection: Binding(
            get: { page.selectedEffort ?? "" },
            set: { id in
                let value = efforts.first(where: { $0.id == id })?.value
                settings.update(.effort(agent: page.id, value))
            }
        )) {
            ForEach(efforts) { option in
                Text(option.name)
                    .lineLimit(1)
                    .help(option.name)
                    .tag(option.id)
            }
        }
        .pickerStyle(.menu)
        .accessibilityValue(selected?.name ?? page.selectedEffort ?? "")
    }

    private func switchRow(_ title: String, _ value: AgentPage.Switch,
                           set: @escaping (Bool) -> Void) -> some View {
        Toggle(isOn: Binding(get: { value.isOn }, set: set)) {
            Text(title)
            if let reason = value.disabledReason { Text(reason) }
        }
        .disabled(!value.isEnabled)
        .help(value.disabledReason ?? title)
    }

    // MARK: The user's own agent

    private func userCommandSection(_ command: String) -> some View {
        Group {
            LabeledContent(L10n.agentUserCommand) {
                Text(command)
                    .font(.body.monospaced())
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .help(command)
                    .textSelection(.enabled)
            }
            Button(role: .destructive) {
                removeError = nil
                confirmsRemoval = true
            } label: {
                HStack(spacing: 6) {
                    if isRemoving { ProgressView().controlSize(.small) }
                    Text(L10n.agentsRemoveAction)
                }
            }
            .disabled(isRemoving || !isConnected)
            .alert(L10n.agentRemoveConfirm(agent: page.row.name), isPresented: $confirmsRemoval) {
                Button(L10n.agentsRemoveButton, role: .destructive) { remove() }
                Button(L10n.cancel, role: .cancel) {}
            } message: { Text(L10n.agentsRemoveDetail) }
            if let removeError {
                Text(removeError).font(.caption).foregroundStyle(.red)
            }
        }
    }

    private func remove() {
        isRemoving = true
        let id = page.id
        Task {
            let refusal = await catalog.remove(id: id)
            isRemoving = false
            if let refusal {
                removeError = refusal
            } else {
                onRemoved()
            }
        }
    }
}
