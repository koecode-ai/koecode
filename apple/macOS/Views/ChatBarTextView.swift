// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The text of the chat bar's field on the Mac (`ChatBar`). An `NSTextView` rather than a SwiftUI
// `TextField`: only AppKit tells Return from Shift/Option+Return and knows
// whether an input method is still composing, which decides whether Return
// sends (`ChatComposerRules`).

import AppKit
import UniformTypeIdentifiers
import SwiftUI

/// The multi-line text of the chat bar's field: Return sends, Shift+Return and
/// Option+Return break the line, and it grows up to
/// `ChatComposerRules.maxVisibleLines` before it scrolls.
struct ChatBarTextView: NSViewRepresentable {
    @Binding var text: String
    @Binding var height: CGFloat
    let onSubmit: () -> Void
    var imageDraft: ChatImageDraft?

    final class Field: NSTextView {
        var draft: ChatImageDraft?

        func canReceive(_ board: NSPasteboard) -> Bool { draft != nil && ChatImagePaste(board) != .native }

        override func validateMenuItem(_ item: NSMenuItem) -> Bool {
            if item.action == #selector(paste(_:)), canReceive(.general) { return true }
            return super.validateMenuItem(item)
        }

        func receive(_ board: NSPasteboard) -> Bool {
            guard let draft, let images = PastedImages(board) else { return false }
            draft.load(images)
            return true
        }

        override func paste(_ sender: Any?) {
            if !receive(.general) { super.paste(sender) }
        }

        override func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation {
            if canReceive(sender.draggingPasteboard) { return .copy }
            return super.draggingEntered(sender)
        }

        override func draggingUpdated(_ sender: NSDraggingInfo) -> NSDragOperation {
            canReceive(sender.draggingPasteboard) ? .copy : super.draggingUpdated(sender)
        }

        override func prepareForDragOperation(_ sender: NSDraggingInfo) -> Bool {
            canReceive(sender.draggingPasteboard) || super.prepareForDragOperation(sender)
        }

        override func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
            receive(sender.draggingPasteboard) || super.performDragOperation(sender)
        }
    }

    static let font = NSFont.systemFont(ofSize: NSFont.systemFontSize)
    /// Horizontal: the text container's line fragment padding; vertical: the text view's inset.
    static let textInset = NSSize(width: 5, height: 3)
    private static let lineHeight = NSLayoutManager().defaultLineHeight(for: font)
    static let minimumHeight = lineHeight + textInset.height * 2
    static let maximumHeight = lineHeight * CGFloat(ChatComposerRules.maxVisibleLines) + textInset.height * 2

    func makeCoordinator() -> Coordinator {
        Coordinator(self)
    }

    func makeNSView(context: Context) -> NSScrollView {
        let scrollView = NSScrollView()
        let field = Field(frame: scrollView.bounds)
        field.isVerticallyResizable = true
        field.isHorizontallyResizable = false
        field.autoresizingMask = [.width]
        field.textContainer?.widthTracksTextView = true
        field.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        scrollView.documentView = field
        scrollView.drawsBackground = false
        scrollView.borderType = .noBorder
        scrollView.hasVerticalScroller = true
        scrollView.autohidesScrollers = true
        if let textView = scrollView.documentView as? NSTextView {
            (textView as? Field)?.draft = imageDraft
            textView.delegate = context.coordinator
            textView.isRichText = false
            textView.importsGraphics = false
            textView.allowsUndo = true
            textView.drawsBackground = false
            textView.font = Self.font
            textView.textContainerInset = NSSize(width: 0, height: Self.textInset.height)
            textView.textContainer?.lineFragmentPadding = Self.textInset.width
            // A prompt goes to the agent verbatim: no curly quotes or dashes.
            textView.isAutomaticQuoteSubstitutionEnabled = false
            textView.isAutomaticDashSubstitutionEnabled = false
            textView.isAutomaticTextReplacementEnabled = false
            textView.registerForDraggedTypes(textView.registeredDraggedTypes + [.fileURL, .png, .tiff])
            textView.string = text
        }
        return scrollView
    }

    func updateNSView(_ scrollView: NSScrollView, context: Context) {
        context.coordinator.parent = self
        guard let textView = scrollView.documentView as? NSTextView else { return }
        (textView as? Field)?.draft = imageDraft
        // Never replace the text under a composition in course: it would cut it short.
        if textView.string != text, !textView.hasMarkedText() {
            textView.string = text
        }
        context.coordinator.updateHeight(of: textView)
    }

    final class Coordinator: NSObject, NSTextViewDelegate {
        var parent: ChatBarTextView

        init(_ parent: ChatBarTextView) {
            self.parent = parent
        }

        func textDidChange(_ notification: Notification) {
            guard let textView = notification.object as? NSTextView else { return }
            parent.text = textView.string
            updateHeight(of: textView)
        }

        func textView(_ textView: NSTextView, doCommandBy commandSelector: Selector) -> Bool {
            // Option+Return arrives as `insertNewlineIgnoringFieldEditor:` and breaks the line as usual.
            guard commandSelector == #selector(NSResponder.insertNewline(_:)) else { return false }
            let flags = NSApp.currentEvent?.modifierFlags ?? []
            let sends = ChatComposerRules.sendsOnReturn(
                shift: flags.contains(.shift), option: flags.contains(.option),
                control: flags.contains(.control), command: flags.contains(.command),
                isComposing: textView.hasMarkedText())
            if sends {
                parent.onSubmit()
            } else {
                textView.insertNewlineIgnoringFieldEditor(nil)
            }
            return true
        }

        func updateHeight(of textView: NSTextView) {
            guard let layoutManager = textView.layoutManager,
                  let container = textView.textContainer else { return }
            layoutManager.ensureLayout(for: container)
            let used = layoutManager.usedRect(for: container).height + ChatBarTextView.textInset.height * 2
            let height = min(max(used, ChatBarTextView.minimumHeight), ChatBarTextView.maximumHeight)
            guard abs(height - parent.height) > 0.5 else { return }
            // Not during SwiftUI's update of the view.
            DispatchQueue.main.async { [parent] in
                parent.height = height
            }
        }
    }
}
