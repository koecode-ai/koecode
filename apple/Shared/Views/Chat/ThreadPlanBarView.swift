// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The agent's plan, fixed above the composer while its turn works: one line with the progress, «N de M» and the step in course, that unfolds with every step.
// One view for the Mac, the iPad and the iPhone; what it says is `ThreadPlanBar`'s.

import SwiftUI

struct ThreadPlanBarView: View {
    /// Where the bar stands: a strip across the chat's foot (the Mac and the iPad), or a card that
    /// floats over the iPhone's voice bar.
    enum Style { case strip, card }

    let bar: ThreadPlanBar
    var style: Style = .strip

    /// The user's own open or close; folded until then, but in a capture scene that unfolds all.
    @State private var toggled: Bool?
    @Environment(\.chatUnfoldsMessages) private var unfoldsMessages
    private var isOpen: Bool { toggled ?? unfoldsMessages }
    /// A long plan scrolls inside the bar instead of pushing the chat away.
    @ScaledMetric(relativeTo: .subheadline) private var listMaxHeight: CGFloat = 240

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            if isOpen {
                ScrollView {
                    entries
                }
                .scrollBounceBehavior(.basedOnSize)
                // As tall as its steps, up to the limit.
                .frame(maxHeight: listMaxHeight)
                .fixedSize(horizontal: false, vertical: true)
                .transition(.opacity)
            }
        }
        .modifier(PlanBarSurface(style: style))
        // Each revision changes the steps in place; the bar comes and goes with the turn.
        .animation(.easeOut(duration: 0.2), value: bar)
    }

    // MARK: The line

    private var header: some View {
        Button {
            withAnimation(.easeOut(duration: 0.2)) { toggled = !isOpen }
        } label: {
            HStack(spacing: 10) {
                Image(systemName: "list.bullet")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                Text(bar.title)
                    .fontWeight(.semibold)
                    .fixedSize()
                PlanProgress(fraction: bar.fraction)
                    .frame(width: style == .card ? 44 : 64)
                    .accessibilityHidden(true)
                Text(bar.progress)
                    .monospacedDigit()
                    .foregroundStyle(.secondary)
                    .fixedSize()
                Text(verbatim: bar.current ?? "")
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .frame(maxWidth: .infinity, alignment: .leading)
                ThreadChevron(isOpen: isOpen)
                    .accessibilityHidden(true)
            }
            .font(.subheadline)
            .padding(.horizontal, 14)
            .padding(.vertical, style == .card ? 9 : 7)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityHint(Text(ThreadFormat.disclosureLabel(isOpen: isOpen)))
    }

    // MARK: The steps

    private var entries: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(Array(bar.entries.enumerated()), id: \.offset) { _, entry in
                PlanEntryRow(entry: entry)
            }
        }
        .padding(.horizontal, 14)
        .padding(.top, 2)
        .padding(.bottom, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// The progress, a thin capsule filled with the accent: the Mac's own linear indicator turns grey
/// whenever the window is not the key one, and the bar's one colour is the accent.
private struct PlanProgress: View {
    let fraction: Double

    var body: some View {
        Capsule()
            .fill(Color.secondary.opacity(0.2))
            .overlay(alignment: .leading) {
                GeometryReader { proxy in
                    Capsule()
                        .fill(Color.accentColor)
                        .frame(width: proxy.size.width * min(max(fraction, 0), 1))
                }
            }
            .frame(height: 4)
    }
}

/// One step of the plan: ✓ in green when done, a spinner in course, an empty circle pending, and
/// «Prioridad alta» in orange.
private struct PlanEntryRow: View {
    let entry: ThreadPlanBar.Entry

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 9) {
            mark
            Text(verbatim: entry.content)
                .foregroundStyle(entry.state == .done ? .secondary : .primary)
                .frame(maxWidth: .infinity, alignment: .leading)
            if let priority = entry.priority {
                Text(priority)
                    .font(.caption)
                    .foregroundStyle(.orange)
                    .fixedSize()
            }
        }
        .font(.subheadline)
        .accessibilityElement(children: .combine)
    }

    /// Every state takes the empty circle's place, so the spinner sits on the text's line as the
    /// symbols do.
    private var mark: some View {
        Image(systemName: "circle")
            .hidden()
            .overlay {
                switch entry.state {
                case .done:
                    Image(systemName: "checkmark.circle.fill")
                        .foregroundStyle(.green)
                case .inProgress:
                    ChatToolSpinnerView()
                        .frame(width: ChatToolSpinnerView.size.width, height: ChatToolSpinnerView.size.height)
                case .pending:
                    Image(systemName: "circle")
                        .foregroundStyle(.tertiary)
                }
            }
            .font(.footnote)
            .accessibilityLabel(Text(entry.stateLabel))
    }
}

/// The strip's line over the chat's foot, or the iPhone's floating card of glass, as its voice bar.
private struct PlanBarSurface: ViewModifier {
    let style: ThreadPlanBarView.Style

    func body(content: Content) -> some View {
        switch style {
        case .strip:
            VStack(spacing: 0) {
                Divider()
                content
            }
            .background(.bar)
        case .card:
            let shape = RoundedRectangle(cornerRadius: 18, style: .continuous)
            content
                .clipShape(shape)
                #if os(iOS)
                .glassEffect(.regular, in: shape)
                #else
                .background(.regularMaterial, in: shape)
                #endif
                .padding(.horizontal, 12)
                .padding(.bottom, 6)
        }
    }
}
