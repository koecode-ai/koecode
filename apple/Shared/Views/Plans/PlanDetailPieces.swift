// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The pieces the views of a plan share: a word in a capsule, a titled block, a tinted note, the
// field where an answer is written and the alert of an action that failed.

import SwiftUI

/// A word in a capsule: a plan's status in its colour, or, without one, what something is
/// (a task's component, a step's type). It sets no line limit: a name someone wrote, like a
/// component's, wraps, and where it is one word of the app's own its user says `.lineLimit(1)`.
struct PlanBadge: View {
    let text: String
    var tint: Color?

    var body: some View {
        Text(text)
            .font(.caption.weight(.medium))
            .foregroundStyle(tint ?? Color.secondary)
            .padding(.horizontal, 8)
            .padding(.vertical, 2)
            .background(Capsule().fill(tint?.opacity(0.12) ?? Color.primary.opacity(0.07)))
    }
}

/// A block of a detail: a small heading with its icon over its content.
struct PlanDetailSection<Content: View>: View {
    let title: String
    let icon: String
    let tint: Color
    @ViewBuilder var content: Content

    init(_ title: String, icon: String, tint: Color = .secondary, @ViewBuilder content: () -> Content) {
        self.title = title
        self.icon = icon
        self.tint = tint
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label(title, systemImage: icon)
                .labelStyle(PlanFactLabelStyle())
                .font(.caption.weight(.semibold))
                .foregroundStyle(tint)
            content
                .font(.callout)
        }
    }
}

/// Something to notice, in a box of its tint: open questions, an error, what a verdict found.
struct PlanNote<Content: View>: View {
    let title: String
    let icon: String
    let tint: Color
    @ViewBuilder var content: Content

    init(_ title: String, icon: String, tint: Color, @ViewBuilder content: () -> Content) {
        self.title = title
        self.icon = icon
        self.tint = tint
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Label(title, systemImage: icon)
                .font(.caption.weight(.semibold))
                .foregroundStyle(tint)
            content
                .font(.callout)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 8).fill(tint.opacity(0.08)))
    }
}

/// Where the answer to what a plan asks is written, with the cursor in it.
struct PlanAnswerEditor: View {
    @Binding var text: String
    let placeholder: String

    @FocusState private var isFocused: Bool

    var body: some View {
        TextEditor(text: $text)
            .font(.callout)
            .scrollContentBackground(.hidden)
            .focused($isFocused)
            .onAppear { isFocused = true }
            .frame(minHeight: 60, maxHeight: 120)
            .fixedSize(horizontal: false, vertical: true)
            .overlay(alignment: .topLeading) {
                if text.isEmpty {
                    Text(placeholder)
                        .font(.callout)
                        .foregroundStyle(.tertiary)
                        .padding(.leading, 5)
                        .allowsHitTesting(false)
                }
            }
            .padding(6)
            .background(RoundedRectangle(cornerRadius: 8).fill(PlanBoardStyle.cardBackground))
            .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(Color.primary.opacity(0.15)))
    }
}

// MARK: - Actions and what they fail with

/// What an action of the Plan tab failed with, for the alert of the view that sent it.
struct PlanActionFailure: Equatable {
    /// In the user's words; nil when nothing failed, or the user saw it.
    var message: String?

    /// Runs an action the view does not wait for. What it throws at once (there is no engine
    /// to send it to) is kept to be shown; what the engine refuses comes later, as
    /// `PlanBoardData.remoteError`. True when it threw nothing.
    @discardableResult
    mutating func perform(_ action: () throws -> Void) -> Bool {
        do {
            try action()
            return true
        } catch {
            message = error.localizedDescription
            return false
        }
    }
}

extension View {
    /// The alert of an action of the Plan tab that failed: what the view got back itself
    /// (`failure`), or what the engine refused after the view had moved on (`remoteError`,
    /// which `dismissRemote` tells the source the user saw).
    func planActionAlert(_ failure: Binding<PlanActionFailure>, remoteError: String?,
                         dismissRemote: @escaping () -> Void) -> some View {
        alert(L10n.planActionFailed, isPresented: Binding(
            get: { failure.wrappedValue.message != nil || remoteError != nil },
            set: {
                guard !$0 else { return }
                if failure.wrappedValue.message != nil {
                    failure.wrappedValue.message = nil
                } else {
                    dismissRemote()
                }
            }
        )) {
            Button(L10n.close, role: .cancel) {}
        } message: {
            Text(failure.wrappedValue.message ?? remoteError ?? "")
        }
    }
}

/// An element that may not be there, such as a criterion a verdict refers to by its position.
extension Array {
    subscript(safe index: Int) -> Element? {
        indices.contains(index) ? self[index] : nil
    }
}
