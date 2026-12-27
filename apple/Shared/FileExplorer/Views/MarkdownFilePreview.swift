// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import WebKit

/// A Markdown file's text with its blocks, ready to be drawn.
struct MarkdownFileDocument {
    struct Source: Equatable {
        let url: URL
        let text: String
    }

    let source: Source
    let blocks: [MarkdownBlock]

    /// Parses off the main actor: a long file takes a while.
    static func prepare(_ source: Source) async -> MarkdownFileDocument {
        let blocks = await Task.detached(priority: .userInitiated) { MarkdownBlock.parse(source.text) }.value
        return MarkdownFileDocument(source: source, blocks: blocks)
    }
}

/// A prepared document over the editor, which it covers whole.
struct MarkdownFilePreview: View {
    let document: MarkdownFileDocument
    let editor: MonacoEditorController

    static func supports(_ url: URL) -> Bool {
        ["md", "markdown"].contains(url.pathExtension.lowercased())
    }

    static func webLink(_ url: URL) -> Bool {
        ["http", "https"].contains(url.scheme?.lowercased() ?? "") && url.host?.isEmpty == false
    }

    var body: some View {
        ScrollView {
            let view = MarkdownDocumentView(text: document.source.text)
            LazyVStack(alignment: .leading, spacing: 10) {
                ForEach(document.blocks.indices, id: \.self) { index in
                    view.blockView(document.blocks[index], at: index)
                }
            }
            .textSelection(.enabled)
            .padding()
            // A scroll view is as wide as its content, and an empty document has none.
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .environment(\.openURL, OpenURLAction { Self.webLink($0) ? .systemAction : .discarded })
        .onAppear {
            // A covered web view can still own the keyboard.
            #if os(macOS)
            if let web = editor.webView, let responder = web.window?.firstResponder as? NSView,
               responder === web || responder.isDescendant(of: web) {
                web.window?.makeFirstResponder(nil)
            }
            #else
            editor.webView?.endEditing(true)
            #endif
        }
    }
}
