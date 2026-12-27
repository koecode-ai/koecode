// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What a stopped step asks, in its detail, and the answers to it: those the engine takes
// (`PlanStop.offer`), whoever owns the plan. Orange when it waits for the person; grey, with the
// fox, when it waits for Koe. What is sent and when is the form's (`PlanStopForm`).

import KoeWire
import SwiftUI

/// What the step waits for and why. A contract is asked about, with what approving it does;
/// anything else is said in the engine's words.
struct PlanStopBox<Answers: View>: View {
    let stop: PlanStop
    /// nil in a plan that is not launched, whose stops wait for nobody.
    let waitsFor: PlanStopWaiter?
    /// The contract to approve, once it is read.
    let contract: PlanContract?
    /// The step that starts once it is approved.
    let next: PlanStep?
    @ViewBuilder var answers: Answers

    private var tint: Color { waitsFor == .person ? .orange : .secondary }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Group {
                    if waitsFor == .koe {
                        PlanKoeIcon(size: 16)
                            .alignmentGuide(.firstTextBaseline) { $0[.bottom] - 3 }
                    } else {
                        Image(systemName: "pause.circle.fill")
                            .foregroundStyle(tint)
                            .accessibilityHidden(true)
                    }
                }
                Text(stop.approvesContract ? L10n.planStepApproveQuestion : L10n.planStepStopReason(stop))
                    .font(.body.weight(.semibold))
                    .foregroundStyle(waitsFor == .person ? Color.orange : .primary)
            }
            Group {
                if !stop.approvesContract {
                    Text(EngineText.display(stop.text))
                        .textSelection(.enabled)
                } else if let contract {
                    Text(L10n.planContractApproval(stop, criteria: contract.criteria.count, next: next))
                }
            }
            .font(.callout)
            answers
                .padding(.top, 2)
        }
        .fixedSize(horizontal: false, vertical: true)
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 10).fill(tint.opacity(0.1)))
        .overlay(RoundedRectangle(cornerRadius: 10).strokeBorder(tint.opacity(0.45)))
    }
}

/// The buttons of a stop or, once one that takes a text is pressed, the field to write it in.
/// A button is enabled when it sends something now (`PlanStopForm.send`): none is while an
/// answer is on its way, once the engine took one, or before a contract is shown.
struct PlanStopAnswers: View {
    let stop: PlanStop
    let waitsFor: PlanStopWaiter?
    let contract: PlanContract?
    /// In the bar at the bottom of a phone's screen: the buttons take its whole width.
    let inBar: Bool
    @Binding var form: PlanStopForm
    let submit: (PlanStopAnswer) -> Void

    /// What a person is asked is answered with a text first; the rest goes on with a click.
    private var textGoesFirst: Bool { stop.offer.plain == nil || stop.offer.plain == .retryUnanswered }

    var body: some View {
        if form.isWriting(for: stop) {
            VStack(alignment: .leading, spacing: 8) {
                PlanAnswerEditor(text: $form.draft, placeholder: stop.approvesContract
                    ? L10n.planStepContractPlaceholder : L10n.planStepAnswerPlaceholder)
                    .disabled(form.inFlight)
                Text(L10n.planStepAnswerDoes(stop))
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                buttons {
                    sendButton(L10n.planStepSendAnswer(stop), .text)
                    otherButton(L10n.cancel, enabled: !form.inFlight) { form.stopWriting() }
                }
            }
        } else {
            buttons {
                if textGoesFirst {
                    writeButton(isFirst: true)
                    plainButton(isFirst: false)
                } else {
                    plainButton(isFirst: true)
                    writeButton(isFirst: false)
                }
            }
        }
    }

    @ViewBuilder
    private func buttons<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        if inBar {
            VStack(spacing: 8) { content() }
                .controlSize(.large)
        } else {
            PlanWrappingLine(spacing: 8) {
                content()
                if form.inFlight { ProgressView().controlSize(.small) }
            }
        }
    }

    @ViewBuilder
    private func plainButton(isFirst: Bool) -> some View {
        if let plain = stop.offer.plain {
            if isFirst {
                sendButton(L10n.planStepPlainAnswer(plain), .asIs, icon: plain == .retry ? nil : "checkmark")
            } else {
                otherButton(L10n.planStepPlainAnswer(plain), enabled: sends(.asIs)) { submit(.asIs) }
            }
        }
    }

    @ViewBuilder
    private func writeButton(isFirst: Bool) -> some View {
        if stop.offer.text {
            let enabled = form.canWrite(for: stop, showing: contract)
            let open = { form.write(for: stop, showing: contract) }
            if isFirst {
                firstButton(L10n.planStepWriteAnswer(stop), enabled: enabled, action: open)
            } else {
                otherButton(L10n.planStepWriteAnswer(stop), enabled: enabled, action: open)
            }
        }
    }

    private func sends(_ answer: PlanStopAnswer) -> Bool { form.send(answer, for: stop, showing: contract) != nil }

    private func sendButton(_ title: String, _ answer: PlanStopAnswer, icon: String? = nil) -> some View {
        firstButton(title, icon: icon, enabled: sends(answer)) { submit(answer) }
    }

    private func firstButton(_ title: String, icon: String? = nil, enabled: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 6) {
                if inBar, form.inFlight {
                    ProgressView().controlSize(.small)
                } else if let icon {
                    Image(systemName: icon)
                        .fontWeight(.semibold)
                        .accessibilityHidden(true)
                }
                Text(title)
            }
            .frame(maxWidth: inBar ? .infinity : nil)
        }
        .modifier(PlanAnswerButton(isFirst: true, inBar: inBar))
        .tint(waitsFor == .person ? .orange : .accentColor)
        .disabled(!enabled)
    }

    private func otherButton(_ title: String, enabled: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title)
                .frame(maxWidth: inBar ? .infinity : nil)
        }
        .modifier(PlanAnswerButton(isFirst: false, inBar: inBar))
        .disabled(!enabled)
    }
}

/// The answer that comes first stands out. In a phone's bar, which floats over the page, the
/// buttons are of the system's glass.
private struct PlanAnswerButton: ViewModifier {
    let isFirst: Bool
    let inBar: Bool

    func body(content: Content) -> some View {
        switch (inBar, isFirst) {
        case (true, true): content.buttonStyle(.glassProminent)
        case (true, false): content.buttonStyle(.glass)
        case (false, true): content.buttonStyle(.borderedProminent)
        case (false, false): content.buttonStyle(.bordered)
        }
    }
}
