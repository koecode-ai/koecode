// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The permission card of the chat's work thread and the plan-mode card, shared between iOS and
// macOS

import struct KoeWire.CatalogAgent
import SwiftUI

/// The pending permission's card, in the chat's work thread where its call is, the same on the Mac, the iPad and the iPhone: an orange border
/// and shield, a title by the call's kind with the command, the edit's diff or the tool and the
/// agent's message, Koe's note, and the agent's options in their order and with their names. The
/// first one is filled with the accent and a rejection is red; on a narrow screen they stack. What
/// it says comes from `ThreadPermissionPrompt` and its buttons from `PermissionCard`.
struct SharedPermissionPromptView: View {
    let prompt: ThreadPermissionPrompt
    /// The buttons, what each answers and the one the voice chose.
    let card: PermissionCard
    /// Koe's note on the request, when the engine sends one (a permission is always the user's).
    var routing = PendingRequestRouting()
    var onAnswer: (PermissionAnswer) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: "exclamationmark.shield")
                    .foregroundStyle(.orange)
                    .accessibilityHidden(true)
                Text(prompt.title)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(.primary)
            }
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isHeader)

            subject

            KoeRoutingView(routing: routing)

            // Side by side when they fit, else one under the other (the iPhone).
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 8) { buttons(fill: false) }
                VStack(spacing: 8) { buttons(fill: true) }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.threadBox)
        .clipShape(RoundedRectangle(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).stroke(Color.orange.opacity(0.5), lineWidth: 1))
    }

    /// What the agent asks to do: the command, the edit's diff, or the tool and its message.
    @ViewBuilder
    private var subject: some View {
        if let command = prompt.command {
            Text(Self.commandLine(command))
                .font(.system(.caption, design: .monospaced))
                .fixedSize(horizontal: false, vertical: true)
                .macTextSelection()
                .padding(.horizontal, 10)
                .padding(.vertical, 7)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.secondary.opacity(0.1), in: RoundedRectangle(cornerRadius: 8))
            WholeItemLoad(items: [prompt.clippedItem].compactMap(\.self))
        } else if let diff = prompt.diff {
            DiffView(diff: diff, thread: DiffThreadHeader(
                path: diff.filePath, truncatedNotice: diff.truncated ? L10n.threadDiffTruncated : nil))
        } else if let tool = prompt.tool {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(verbatim: tool)
                    .font(.subheadline.weight(.medium))
                    .foregroundStyle(.primary)
                if let message = prompt.message, !message.isEmpty, message != tool {
                    Text(verbatim: message)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                        .macTextSelection()
                }
            }
        }
    }

    /// «$ orden», the prompt in grey.
    private static func commandLine(_ command: String) -> AttributedString {
        var prompt = AttributedString("$ ")
        prompt.foregroundColor = .secondary
        return prompt + AttributedString(command)
    }

    private func buttons(fill: Bool) -> some View {
        ForEach(card.buttons) { button in
            PermissionOptionButton(button: button, isVoiceSelected: card.voiceHighlightedId == button.id,
                                   fill: fill) { onAnswer(button.answer) }
        }
    }
}

/// One option of the permission card: filled with the accent for the first one, red text for a
/// rejection, and outlined in the accent with a check while the voice has chosen it.
private struct PermissionOptionButton: View {
    let button: PermissionCard.Button
    let isVoiceSelected: Bool
    /// Takes the card's width (the options stacked).
    let fill: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 4) {
                if isVoiceSelected {
                    Image(systemName: "checkmark.circle.fill")
                        .transition(.scale.combined(with: .opacity))
                }
                Text(button.title)
                    .lineLimit(1)
            }
            .font(.subheadline.weight(button.isPrimary ? .semibold : .regular))
            .foregroundStyle(foreground)
            .padding(.horizontal, 12)
            .frame(minHeight: 32)
            .frame(maxWidth: fill ? .infinity : nil)
            .background(background, in: RoundedRectangle(cornerRadius: 8))
            .overlay(
                RoundedRectangle(cornerRadius: 8)
                    .stroke(isVoiceSelected ? Color.accentColor : Color.secondary.opacity(button.isPrimary ? 0 : 0.3),
                            lineWidth: isVoiceSelected ? 2 : 0.5)
            )
            .contentShape(RoundedRectangle(cornerRadius: 8))
        }
        .buttonStyle(.plain)
        .fixedSize(horizontal: !fill, vertical: false)
        .animation(.easeInOut(duration: 0.2), value: isVoiceSelected)
    }

    private var foreground: Color {
        if button.isPrimary { return .white }
        return button.isReject ? .red : .primary
    }

    private var background: Color {
        button.isPrimary ? .accentColor : Color.secondary.opacity(0.12)
    }
}

/// The plan-mode card, for a session quiet in plan mode whose agent switches modes while open
/// (`SessionSnapshot.offersPlanApproval`). Its button asks the engine to leave plan mode and go
/// on; the engine's answer moves the session out of `plan`, which hides the card. While the
/// request runs the button waits; a refusal is said by the caller in the session's chat, and
/// the card stays as long as the session still offers it.
struct PlanApprovalCard: View {
    let onApprove: () async -> Void

    @State private var isApplying = false

    var body: some View {
        VStack(spacing: 12) {
            HStack {
                Image(systemName: "list.bullet.clipboard")
                    .foregroundColor(.blue)
                Text(L10n.planModeCardTitle)
                    .font(.headline)
            }

            Text(L10n.planModeCardDetail)
                .font(.subheadline)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)

            Button {
                guard !isApplying else { return }
                isApplying = true
                Task { @MainActor in
                    await onApprove()
                    isApplying = false
                }
            } label: {
                HStack(spacing: 6) {
                    if isApplying {
                        ProgressView()
                            .controlSize(.small)
                    }
                    Text(L10n.planModeApprove)
                        .font(.system(size: 15, weight: .medium))
                        .foregroundStyle(.white)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 12)
                #if os(iOS)
                .modifier(GlassEffectCapsuleModifier(tint: .blue.opacity(0.3)))
                #else
                .background(Color.accentColor, in: Capsule())
                #endif
            }
            .buttonStyle(.plain)
            .disabled(isApplying)
        }
        .sessionPromptStyle()
    }
}

struct AgentSignInCard: View {
    let agentID: String
    let catalog: EngineAgentCatalogList
    let computer: String?
    let connected: Bool
    let retry: () async -> Void
    @State private var starting = false

    var body: some View {
        let agent = catalog.agents.first { $0.id == agentID }
        let name = agent?.name ?? agentID
        let command = agent?.loginCommand.flatMap { $0.isEmpty ? nil : $0 }
        let instructions = if command != nil {
            computer.map { L10n.sessionSignInCommand(computer: $0) } ?? L10n.sessionSignInCommandLocal
        } else {
            computer.map { L10n.sessionSignInHost(agent: name, computer: $0) } ?? L10n.sessionSignInLocal(agent: name)
        }
        VStack(spacing: 12) {
            Label(L10n.sessionSignIn(agent: name), systemImage: "person.crop.circle.badge.exclamationmark")
                .font(.headline)
            Text(instructions)
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
            if let command {
                HStack {
                    Text(command).monospaced().textSelection(.enabled)
                    Button(L10n.editCopy, systemImage: "doc.on.doc") {
                        #if os(macOS)
                        NSPasteboard.general.clearContents()
                        NSPasteboard.general.setString(command, forType: .string)
                        #else
                        UIPasteboard.general.string = command
                        #endif
                    }
                }
            }
            Button(L10n.retry) {
                starting = true
                Task { @MainActor in
                    await retry()
                    starting = false
                }
            }
            .buttonStyle(.borderedProminent)
            .disabled(!connected || starting)
        }
        .sessionPromptStyle()
    }
}

private extension View {
    func sessionPromptStyle() -> some View {
        self.padding()
        #if os(iOS)
        .modifier(GlassEffectRectModifier(tint: .blue.opacity(0.1), cornerRadius: 16))
        #else
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 16))
        .overlay(
            RoundedRectangle(cornerRadius: 16)
                .stroke(Color.blue.opacity(0.3), lineWidth: 1)
        )
        .shadow(color: .black.opacity(0.15), radius: 8, y: 4)
        #endif
        .frame(maxWidth: 400)
        .padding(.horizontal)
        .frame(maxWidth: .infinity)
    }
}
