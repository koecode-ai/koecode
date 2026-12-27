// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// The agent's and the model's rows of «New session» and «New project» on the iPhone and iPad
/// (`SessionAgentForm`). The model's is there only for an agent that offers models.
struct SessionAgentRows: View {
    let form: SessionAgentForm
    @Binding var selection: AgentSelection

    var body: some View {
        FormMenuRow(title: L10n.agent) {
            Picker(L10n.agent, selection: Binding(get: { form.agent?.id }, set: { id in
                if let id { selection.choose(agent: id) }
            })) {
                ForEach(form.offered) { choice in
                    Label {
                        Text(choice.title)
                    } icon: {
                        choice.icon.menuImage()
                    }
                    .accessibilityLabel(choice.accessibilityLabel)
                    .tag(Optional(choice.id))
                }
            }
            .pickerStyle(.inline)
        } value: {
            if let agent = form.agent {
                AgentIconView(icon: agent.icon, size: 20)
                Text(agent.title)
                    .accessibilityLabel(agent.accessibilityLabel)
            } else if let unnamed = form.unnamedAgent {
                Text(unnamed)
            }
        }
        if let agent = form.agent, let shown = form.modelOptions.first(where: { $0.value == form.model }) {
            FormMenuRow(title: L10n.usageModel) {
                Picker(L10n.usageModel, selection: Binding(get: { form.model }, set: { model in
                    selection.choose(model: model, of: agent.id)
                })) {
                    ForEach(form.modelOptions) { option in
                        Text(option.name).tag(option.value)
                    }
                }
                .pickerStyle(.inline)
            } value: {
                Text(shown.name)
            }
        }
    }
}

/// A form's row whose value opens a menu. Not a menu picker: its closed field is drawn by UIKit,
/// which takes an image's pixels as points and puts it against the title; and a menu may also
/// hold an action that is no choice («New project…»).
struct FormMenuRow<Items: View, Value: View>: View {
    let title: String
    @ViewBuilder let items: Items
    @ViewBuilder let value: Value

    var body: some View {
        LabeledContent(title) {
            Menu {
                items
            } label: {
                HStack(spacing: 6) {
                    value
                        .lineLimit(1)
                    Image(systemName: "chevron.up.chevron.down")
                        .font(.footnote.weight(.medium))
                        .accessibilityHidden(true)
                }
                .foregroundStyle(.secondary)
                .accessibilityElement(children: .combine)
            }
            .tint(.secondary)
        }
    }
}
