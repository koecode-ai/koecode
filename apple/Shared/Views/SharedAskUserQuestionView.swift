// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The questions of Claude Code's AskUserQuestion tool.

import SwiftUI

/// A question with options to choose from.
struct SharedAskUserQuestionView: View {
    let questionData: AskUserQuestionData
    /// Who the engine gives the question to first, and Koe's note on it. While Koe has it the
    /// card says so, and the options stay answerable: the user may answer first.
    var routing = PendingRequestRouting()
    var onSelectOption: (Int) -> Void
    var onCancel: () -> Void

    /// The current question to display
    private var currentItem: AskUserQuestionItem? {
        questionData.currentQuestion
    }

    var body: some View {
        VStack(spacing: 12) {
            if let item = currentItem {
                // Progress indicator for multi-question
                if questionData.questions.count > 1 {
                    Text("\(questionData.currentIndex + 1)/\(questionData.questions.count)")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }

                // Header
                HStack {
                    Image(systemName: "questionmark.bubble")
                        .foregroundColor(.orange)
                    Text(item.header ?? L10n.question)
                        .font(.headline)
                }

                // Question text
                Text(item.question)
                    .font(.subheadline.weight(.semibold))
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)

                KoeRoutingView(routing: routing)

                // Options
                VStack(spacing: 8) {
                    ForEach(Array(item.options.enumerated()), id: \.offset) { index, option in
                        optionButton(index: index, option: option)
                    }
                }
            }

            // Cancel button (hidden when all questions answered, auto-submit in progress)
            if currentItem != nil {
                Button(action: onCancel) {
                    Text(L10n.cancel)
                        .font(.system(size: 14, weight: .medium))
                        .foregroundStyle(.red)
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 8)
                        #if os(iOS)
                        .modifier(GlassEffectCapsuleModifier(tint: .red.opacity(0.1)))
                        #else
                        .background(.regularMaterial, in: Capsule())
                        .overlay(
                            Capsule()
                                .stroke(Color.red.opacity(0.3), lineWidth: 1)
                        )
                        #endif
                        .contentShape(Capsule())
                }
                .buttonStyle(.plain)
            }
        }
        .padding()
        #if os(iOS)
        .modifier(GlassEffectRectModifier(tint: .orange.opacity(0.1), cornerRadius: 16))
        #else
        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 16))
        .overlay(
            RoundedRectangle(cornerRadius: 16)
                .stroke(Color.orange.opacity(0.3), lineWidth: 1)
        )
        .shadow(color: .black.opacity(0.15), radius: 8, y: 4)
        #endif
        .frame(maxWidth: 400)
        .padding(.horizontal)
        .frame(maxWidth: .infinity)
    }

    @ViewBuilder
    private func optionButton(index: Int, option: AskUserQuestionOption) -> some View {
        Button {
            onSelectOption(index)
        } label: {
            VStack(alignment: .leading, spacing: 2) {
                Text(option.label)
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(.primary)

                if let description = option.description, !description.isEmpty {
                    Text(description)
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            #if os(iOS)
            .modifier(GlassEffectRectModifier(tint: .blue.opacity(0.1), cornerRadius: 12))
            #else
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 12))
            .overlay(
                RoundedRectangle(cornerRadius: 12)
                    .stroke(Color.blue.opacity(0.3), lineWidth: 1)
            )
            #endif
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

/// «Koe is looking at it» while the engine holds a request for Koe, and Koe's note on it,
/// marked with Koe's fox. Both follow the session's patches; nothing shows for a request that
/// is the user's and has no note.
struct KoeRoutingView: View {
    let routing: PendingRequestRouting

    var body: some View {
        let note = routing.note
        if routing.isHeldForKoe || note != nil {
            HStack(alignment: .top, spacing: 8) {
                KoePixelView(fitting: 16, paws: false)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 3) {
                    if routing.isHeldForKoe {
                        Text(L10n.koeLookingAtIt)
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(.secondary)
                    }
                    if let note {
                        Text(L10n.koeNoteLead)
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(.indigo)
                        // The engine allows a long note: the card shows it whole, wrapped.
                        Text(note)
                            .font(.caption)
                            .foregroundStyle(.primary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
            .background(Color.indigo.opacity(0.08), in: RoundedRectangle(cornerRadius: 10))
            .accessibilityElement(children: .combine)
            .animation(.easeInOut(duration: 0.2), value: routing)
        }
    }
}
