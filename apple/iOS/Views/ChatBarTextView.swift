// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The text of the chat bar's field on the iPhone and the iPad (`ChatBar`), the twin of the Mac's
// (macOS/Views/ChatBarTextView.swift). A `UITextView` rather than a SwiftUI `TextField`: a hardware
// keyboard's Return is a vertical `TextField`'s submit, which ends editing when the key goes up, so the
// field lost the keyboard after every message sent with Return. Here the bar owns Return.

import SwiftUI
import UIKit
import UniformTypeIdentifiers

/// The multi-line text of the chat bar's field: a hardware keyboard's Return sends, Shift+Return and
/// Option+Return break the line, the on-screen keyboard's Return breaks it, and it grows up to
/// `ChatComposerRules.maxVisibleLines` before it scrolls. Sending leaves the keyboard on it.
struct ChatBarTextView: UIViewRepresentable {
    @Binding var text: String
    /// The placeholder, for VoiceOver (the bar draws the visible one).
    let accessibilityLabel: String
    let onSubmit: () -> Void

    // UIKit rounds line fragments independently of UIFont.lineHeight. Measure an empty
    // field once per text size so the row can use the same height even with voice on.
    private static var lineHeights: [DynamicTypeSize: CGFloat] = [:]

    static func lineHeight(for size: DynamicTypeSize) -> CGFloat {
        if let height = lineHeights[size] { return height }
        let field = makeField(for: size)
        let height = field.sizeThatFits(CGSize(width: 100, height: CGFloat.greatestFiniteMagnitude)).height
        lineHeights[size] = height
        return height
    }

    private static func makeField(for size: DynamicTypeSize) -> FieldTextView {
        let traits = UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(size))
        let field = FieldTextView()
        field.font = .preferredFont(forTextStyle: .body, compatibleWith: traits)
        field.textContainerInset = .zero
        field.textContainer.lineFragmentPadding = 0
        field.isScrollEnabled = false
        return field
    }

    let lineHeight: CGFloat
    var imageDraft: ChatImageDraft?

    func makeCoordinator() -> Coordinator {
        Coordinator(self)
    }

    func makeUIView(context: Context) -> FieldTextView {
        let textView = Self.makeField(for: context.environment.dynamicTypeSize)
        textView.draft = imageDraft
        textView.addInteraction(UIDropInteraction(delegate: textView))
        textView.delegate = context.coordinator
        textView.adjustsFontForContentSizeCategory = true
        textView.textColor = .label
        textView.backgroundColor = .clear
        textView.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        textView.text = text
        textView.onReturn = { [coordinator = context.coordinator] in coordinator.parent.onSubmit() }
        return textView
    }

    func updateUIView(_ textView: FieldTextView, context: Context) {
        context.coordinator.parent = self
        textView.draft = imageDraft
        textView.accessibilityLabel = accessibilityLabel
        // Never replace the text under a composition in course: it would cut it short.
        if textView.text != text, textView.markedTextRange == nil {
            textView.text = text
        }
    }

    /// As wide as offered; as high as its lines, one at least and `maxVisibleLines` at most, scrolling past them.
    func sizeThatFits(_ proposal: ProposedViewSize, uiView textView: FieldTextView, context: Context) -> CGSize? {
        guard let width = proposal.width, width.isFinite, width > 0 else { return nil }
        let fitting = textView.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude)).height
        let maximum = lineHeight * CGFloat(ChatComposerRules.maxVisibleLines)
        textView.isScrollEnabled = fitting > maximum
        return CGSize(width: width, height: min(max(fitting, lineHeight), maximum))
    }

    final class Coordinator: NSObject, UITextViewDelegate {
        var parent: ChatBarTextView

        init(_ parent: ChatBarTextView) {
            self.parent = parent
        }

        func textViewDidChange(_ textView: UITextView) {
            parent.text = textView.text
        }
    }

    /// Takes a hardware keyboard's Return that sends (`ChatComposerRules.sendsOnReturn`), down and up, and
    /// leaves every other key to the text view: Shift or Option with it, or Return during a composition,
    /// breaks the line or ends the composition as usual.
    final class FieldTextView: UITextView, UIDropInteractionDelegate {
        var draft: ChatImageDraft?

        override func canPerformAction(_ action: Selector, withSender sender: Any?) -> Bool {
            if action == #selector(paste(_:)), draft != nil {
                let board = UIPasteboard.general
                // Inspect only declared types until the user actually chooses Paste.
                if board.contains(pasteboardTypes: [UTType.fileURL.identifier]) ||
                    (!board.hasStrings && board.hasImages) { return true }
            }
            return super.canPerformAction(action, withSender: sender)
        }

        override func paste(_ sender: Any?) {
            if let draft, let images = PastedImages(UIPasteboard.general) {
                draft.load(images)
                return
            }
            super.paste(sender)
        }

        func dropInteraction(_ interaction: UIDropInteraction, canHandle session: UIDropSession) -> Bool {
            draft != nil && session.hasItemsConforming(toTypeIdentifiers: [UTType.image.identifier])
        }

        func dropInteraction(_ interaction: UIDropInteraction, sessionDidUpdate session: UIDropSession) -> UIDropProposal {
            UIDropProposal(operation: .copy)
        }

        func dropInteraction(_ interaction: UIDropInteraction, performDrop session: UIDropSession) {
            draft?.receive(session.items.map(\.itemProvider))
        }

        var onReturn: (() -> Void)?
        /// The Returns this view took when they went down: theirs going up is never the text view's, whatever
        /// the modifiers held by then.
        private var taken: Set<UIPress> = []

        override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
            let returns = presses.filter(sendsOnReturn)
            taken.formUnion(returns)
            if !returns.isEmpty { onReturn?() }
            let rest = presses.subtracting(returns)
            if !rest.isEmpty, let event { super.pressesBegan(rest, with: event) }
        }

        override func pressesChanged(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
            let rest = presses.subtracting(taken)
            if !rest.isEmpty, let event { super.pressesChanged(rest, with: event) }
        }

        override func pressesEnded(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
            let rest = presses.subtracting(taken)
            taken.subtract(presses)
            if !rest.isEmpty, let event { super.pressesEnded(rest, with: event) }
        }

        override func pressesCancelled(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
            let rest = presses.subtracting(taken)
            taken.subtract(presses)
            if !rest.isEmpty, let event { super.pressesCancelled(rest, with: event) }
        }

        private func sendsOnReturn(_ press: UIPress) -> Bool {
            guard let key = press.key,
                  key.keyCode == .keyboardReturnOrEnter || key.keyCode == .keypadEnter else { return false }
            let flags = key.modifierFlags
            return ChatComposerRules.sendsOnReturn(
                shift: flags.contains(.shift), option: flags.contains(.alternate),
                control: flags.contains(.control), command: flags.contains(.command),
                isComposing: markedTextRange != nil)
        }
    }
}
