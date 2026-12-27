// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Settings › Agents › Koe's agent: the agent of the catalogue
// Koe runs on, among those the engine says could run it (`koe.agent`). A change starts a new
// conversation with a handoff, so it is confirmed first; the engine may still refuse it
// (`koe.update_agent`), and then the field goes back with the engine's reason.

import SwiftUI

struct KoeAgentSettingsSection: View {
    let koe: KoeAutonomySettings
    /// The agent chosen in the picker, waiting for the user to confirm it.
    @State private var pending: AgentChoice?

    var body: some View {
        Group {
            if let summary = koe.koeAgent {
                picker(summary, isReady: koe.koeAgentStatus == nil && !koe.isChangingKoeAgent)
                if summary.isBlocked {
                    blockedNote(summary)
                }
                if let message = koe.koeAgentStatus?.message {
                    Text(message).font(.caption).foregroundStyle(.secondary)
                }
            } else if let message = koe.koeAgentStatus?.message {
                #if DEBUG && os(iOS)
                if ScreenshotDemo.initialSettingsCategory == .agent {
                    picker(AgentsSettingsDemo.koe, isReady: true)
                } else {
                    Text(message).foregroundStyle(.secondary)
                }
                #else
                Text(message).foregroundStyle(.secondary)
                #endif
            }
        }
        .confirmationDialog(
            pending.map { L10n.koeAgentConfirmTitle(agent: $0.name) } ?? "",
            isPresented: Binding(get: { pending != nil }, set: { if !$0 { pending = nil } }),
            presenting: pending
        ) { choice in
            Button(L10n.koeAgentConfirmChange) {
                koe.setKoeAgent(choice.id)
                pending = nil
            }
            Button(L10n.cancel, role: .cancel) { pending = nil }
        } message: { choice in
            Text(L10n.koeAgentConfirmMessage(agent: choice.name))
        }
        .alert(L10n.koeAgentChangeFailed, isPresented: Binding(
            get: { koe.koeAgentWriteError != nil },
            set: { if !$0 { koe.clearKoeAgentWriteError() } }
        )) {
            Button(L10n.ok, role: .cancel) { koe.clearKoeAgentWriteError() }
        } message: {
            Text(koe.koeAgentWriteError ?? "")
        }
    }

    private func picker(_ summary: KoeAgentSummary, isReady: Bool) -> some View {
        let choices = summary.pickerChoices
        // The picker always shows the engine's agent: choosing another only asks to confirm,
        // so «Cancel» leaves it where it was without sending anything.
        return Picker(selection: Binding(
            get: { summary.agent ?? "" },
            set: { id in
                if let choice = Self.confirmation(picking: id, in: summary) { pending = choice }
            }
        )) {
            if summary.agent == nil {
                Text(L10n.koeAgentNone).tag("")
            }
            ForEach(choices) { choice in
                Label {
                    Text(choice.title).lineLimit(1).truncationMode(.tail)
                } icon: {
                    choice.icon.menuImage()
                }
                .tag(choice.id)
                .selectionDisabled(!choice.isSelectable)
                .accessibilityLabel(choice.title)
            }
        } label: {
            Text(L10n.koeAgentField)
            Text(L10n.agentsKoeHint)
        }
        .agentMenu(selection: choices.first { $0.id == summary.agent })
        .disabled(!isReady)
        .agentPickerRow(L10n.koeAgentField, detail: L10n.agentsKoeHint)
        .accessibilityValue(summary.pickerChoices.first(where: { $0.id == summary.agent })?.title ?? "")
    }

    /// What picking `id` asks the user to confirm; nil when there is nothing to change (the
    /// agent Koe has, or one that cannot run it). Picking sends nothing by itself.
    static func confirmation(picking id: String, in summary: KoeAgentSummary) -> AgentChoice? {
        guard id != summary.agent else { return nil }
        return summary.choices.first { $0.id == id && $0.isSelectable }
    }

    /// The saved agent cannot run Koe here: what it is and what to do.
    private func blockedNote(_ summary: KoeAgentSummary) -> some View {
        let name = summary.pickerChoices.first(where: { $0.id == summary.agent })?.name ?? summary.agent ?? ""
        let state = summary.state?.label ?? ""
        return Label {
            Text(L10n.koeAgentBlocked(agent: name, state: state))
                .fixedSize(horizontal: false, vertical: true)
        } icon: {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
        }
        .font(.callout)
    }
}
