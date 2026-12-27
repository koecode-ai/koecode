// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// The agent menu of the forms that start a session: «New session», and «New project» for its
/// project. What is offered, shown and sent is `SessionAgentForm`'s; this is how it looks: the
/// installed agents with their logos, «More agents…» at the end when offered, and below it why
/// «Create» is off for the agent shown.
struct AgentChoicePicker: View {
    let form: SessionAgentForm
    @Binding var selection: AgentSelection
    /// «More agents…», at the end of the menu; nil leaves it out.
    var onMoreAgents: (() -> Void)?

    private var agent: Binding<String?> {
        Binding(get: { form.agent?.id }, set: { id in
            if let id { selection.choose(agent: id) }
        })
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Picker(L10n.agent, selection: formMenuSelection(agent) { onMoreAgents?() }) {
                if let unnamed = form.unnamedAgent {
                    Text(unnamed).tag(FormMenuItem.value(String?.none))
                }
                ForEach(form.offered) { choice in
                    // An installed agent that cannot run (signed out…) stays listed with its
                    // state; choosing one says why below and keeps «Create» off.
                    Label {
                        Text(choice.title)
                            .lineLimit(1)
                            .truncationMode(.tail)
                    } icon: {
                        choice.icon.menuImage()
                    }
                    .accessibilityLabel(choice.accessibilityLabel)
                    .tag(FormMenuItem.value(Optional(choice.id)))
                }
                if onMoreAgents != nil {
                    Divider()
                    Text(L10n.newSessionMoreAgents).tag(FormMenuItem<String?>.action)
                }
            }
            .labelsHidden()
            .pickerStyle(.menu)
            .buttonSizing(.flexible)
            .accessibilityLabel(L10n.agent)
            .accessibilityValue(form.agent?.accessibilityLabel ?? form.unnamedAgent ?? "")
            // One agent and nothing else in the menu: shown, not chosen.
            .disabled(form.offered.count < 2 && onMoreAgents == nil)

            if let reason = form.blockReason {
                Self.reasonLabel(reason)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// Why «Create» is off, under the agent.
    static func reasonLabel(_ reason: String) -> some View {
        Label(reason, systemImage: "exclamationmark.circle")
            .font(.caption)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// The model menu of the same forms, «Default» first; only for an agent that offers models
/// (`SessionAgentForm.modelOptions`).
struct ModelChoicePicker: View {
    let form: SessionAgentForm
    @Binding var selection: AgentSelection

    var body: some View {
        Picker(L10n.usageModel, selection: Binding(get: { form.model }, set: { model in
            if let agent = form.agent?.id { selection.choose(model: model, of: agent) }
        })) {
            ForEach(form.modelOptions) { option in
                Text(option.name).lineLimit(1).tag(option.value)
            }
        }
        .labelsHidden()
        .pickerStyle(.menu)
        .buttonSizing(.flexible)
        .frame(maxWidth: .infinity)
        .accessibilityLabel(L10n.usageModel)
    }
}
