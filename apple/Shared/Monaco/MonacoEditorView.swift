// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Reusable component that embeds Monaco Editor via WKWebView
// Supports normal editor mode and diff mode to compare code
// Loads Monaco from local bundle resources

import os
import SwiftUI
import WebKit

/// Both editors are the same code on macOS and iOS; only SwiftUI's representable protocol changes.
/// The alias lets each be a single struct with thin make/update wrappers per platform.
#if os(macOS)
public typealias PlatformViewRepresentable = NSViewRepresentable
#else
public typealias PlatformViewRepresentable = UIViewRepresentable
#endif

public struct MonacoConfig {
    /// Language for the syntax highlighting, by Monaco's id (swift, javascript, python).
    public var language: String
    /// Monaco theme (vs-dark, vs-light, hc-black).
    public var theme: String
    public var lineNumbers: Bool
    public var minimap: Bool
    public var readOnly: Bool
    public var fontSize: Int
    /// The ruler beside the scrollbar, with the cursor's line and the decorations. Without a
    /// pointer (the iPhone) it is a strip nobody uses, and the cursor's mark shows as a stray bar.
    public var overviewRuler: Bool
    /// Space after the last line, in points: on the iPhone it takes the home indicator's area,
    /// which the editor reaches, so the last line can scroll clear of it.
    public var bottomPadding: Int

    public init(
        language: String = "plaintext",
        theme: String = "vs-dark",
        lineNumbers: Bool = true,
        minimap: Bool = false,
        readOnly: Bool = true,
        fontSize: Int = 13,
        overviewRuler: Bool = true,
        bottomPadding: Int = 8
    ) {
        self.language = language
        self.theme = theme
        self.lineNumbers = lineNumbers
        self.minimap = minimap
        self.readOnly = readOnly
        self.fontSize = fontSize
        self.overviewRuler = overviewRuler
        self.bottomPadding = bottomPadding
    }

    /// The configuration as JSON, to pass it to JavaScript.
    func toJSON() -> String {
        """
        {
            "language": "\(language)",
            "theme": "\(theme)",
            "lineNumbers": \(lineNumbers),
            "minimap": \(minimap),
            "readOnly": \(readOnly),
            "fontSize": \(fontSize),
            "overviewRuler": \(overviewRuler),
            "bottomPadding": \(bottomPadding)
        }
        """
    }

    public static func languageForFile(_ filename: String) -> String {
        let ext = (filename as NSString).pathExtension.lowercased()
        switch ext {
        case "swift": return "swift"
        case "js", "jsx": return "javascript"
        case "ts", "tsx": return "typescript"
        case "py": return "python"
        case "rb": return "ruby"
        case "go": return "go"
        case "rs": return "rust"
        case "java": return "java"
        case "kt", "kts": return "kotlin"
        case "c", "h": return "c"
        case "cpp", "cc", "cxx", "hpp": return "cpp"
        case "cs": return "csharp"
        case "php": return "php"
        case "html", "htm": return "html"
        case "css": return "css"
        case "scss", "sass": return "scss"
        case "json": return "json"
        case "xml", "plist": return "xml"
        case "yaml", "yml": return "yaml"
        case "md", "markdown": return "markdown"
        case "sql": return "sql"
        case "sh", "bash", "zsh": return "shell"
        case "dockerfile": return "dockerfile"
        default: return "plaintext"
        }
    }
}

/// Moves between the diff editor's changes from SwiftUI.
public final class DiffNavigator {
    weak var webView: WKWebView?

    struct DiffInfo {
        let index: Int
        let total: Int
    }

    @MainActor
    func next() async -> DiffInfo {
        await evaluate("navigateNextDiff()")
    }

    @MainActor
    func previous() async -> DiffInfo {
        await evaluate("navigatePrevDiff()")
    }

    @MainActor
    func reset() {
        webView?.evaluateJavaScript("resetDiffNavigation()", completionHandler: nil)
    }

    @MainActor
    private func evaluate(_ js: String) async -> DiffInfo {
        guard let webView else { return DiffInfo(index: -1, total: 0) }
        do {
            if let result = try await webView.evaluateJavaScript(js) as? String,
               let data = result.data(using: .utf8),
               let json = try JSONSerialization.jsonObject(with: data) as? [String: Any],
               let index = json["index"] as? Int,
               let total = json["total"] as? Int {
                return DiffInfo(index: index, total: total)
            }
        } catch {}
        return DiffInfo(index: -1, total: 0)
    }
}

/// Monaco's diff editor, loaded from the bundle.
public struct MonacoDiffView: PlatformViewRepresentable {
    let original: String
    let modified: String
    /// Identifies the texts, which the editor gets when it changes.
    let revision: Int
    let config: MonacoConfig
    var navigator: DiffNavigator?
    /// The whole text to save, and the revision it was made on.
    var onSave: ((String, Int) -> Void)?
    /// The whole modified text after each edit by the user, and the revision they edited.
    var onModified: ((String, Int) -> Void)?

    public init(original: String, modified: String, revision: Int, config: MonacoConfig = MonacoConfig(),
                navigator: DiffNavigator? = nil, onSave: ((String, Int) -> Void)? = nil,
                onModified: ((String, Int) -> Void)? = nil) {
        self.onModified = onModified
        self.original = original
        self.modified = modified
        self.revision = revision
        self.config = config
        self.navigator = navigator
        self.onSave = onSave
    }

    #if os(macOS)
    public func makeNSView(context: Context) -> WKWebView { makeWebView(context: context) }
    public func updateNSView(_ webView: WKWebView, context: Context) { updateWebView(webView, context: context) }
    #else
    public func makeUIView(context: Context) -> WKWebView { makeWebView(context: context) }
    public func updateUIView(_ webView: WKWebView, context: Context) {
        updateWebView(webView, context: context)
        (webView as? MonacoWebView)?.receive(context.environment.panelKeyboardRequest)
    }
    #endif

    private func makeWebView(context: Context) -> WKWebView {
        let webView = createWebView(context: context)
        context.coordinator.webView = webView
        context.coordinator.pendingOriginal = original
        context.coordinator.pendingModified = modified
        context.coordinator.revision = revision
        context.coordinator.config = config
        context.coordinator.navigator = navigator
        context.coordinator.onSave = onSave
        context.coordinator.onModified = onModified

        loadLocalHTML(webView: webView)

        return webView
    }

    private func updateWebView(_ webView: WKWebView, context: Context) {
        let contentChanged = context.coordinator.revision != revision
        let previous = context.coordinator.config
        context.coordinator.config = config

        context.coordinator.onSave = onSave
        context.coordinator.onModified = onModified

        if contentChanged {
            context.coordinator.revision = revision
            context.coordinator.pendingOriginal = original
            context.coordinator.pendingModified = modified
            if context.coordinator.isReady {
                context.coordinator.setDiffContent(original: original, modified: modified)
            }
        } else if context.coordinator.pendingOriginal != original {
            context.coordinator.pendingOriginal = original
            if context.coordinator.isReady { context.coordinator.setOriginal(original) }
        }

        guard context.coordinator.isReady else { return }
        if previous.language != config.language { context.coordinator.setLanguage(config.language) }
        if previous.theme != config.theme { context.coordinator.setTheme(config.theme) }
        if previous.readOnly != config.readOnly { context.coordinator.setReadOnly(config.readOnly) }
    }

    public func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    private func createWebView(context: Context) -> WKWebView {
        MonacoBridge.makeWebView(delegate: context.coordinator)
    }

    private func loadLocalHTML(webView: WKWebView) {
        MonacoBridge.loadBundledHTML("monaco-diff", into: webView)
    }

    public class Coordinator: NSObject, WKNavigationDelegate, WKScriptMessageHandler {
        var webView: WKWebView?
        var pendingOriginal: String = ""
        var pendingModified: String = ""
        var revision = 0
        var config: MonacoConfig = MonacoConfig()
        var isReady = false
        var navigator: DiffNavigator?
        var onSave: ((String, Int) -> Void)?
        var onModified: ((String, Int) -> Void)?

        public func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            let js = "initEditor(\(config.toJSON()));"
            webView.evaluateJavaScript(js, completionHandler: nil)
        }

        public func userContentController(_ userContentController: WKUserContentController,
                                         didReceive message: WKScriptMessage) {
            if message.name == MonacoBridge.Message.ready.rawValue {
                isReady = true
                // What changed while the page was starting.
                setLanguage(config.language)
                setTheme(config.theme)
                setReadOnly(config.readOnly)
                navigator?.webView = webView
                setDiffContent(original: pendingOriginal, modified: pendingModified)
                #if os(iOS)
                (webView as? MonacoWebView)?.panelFocusScript = "diffEditor.getModifiedEditor().focus()"
                #endif
            } else if let save = MonacoBridge.text(in: message, .save) {
                onSave?(save.text, save.revision)
            } else if let edit = MonacoBridge.text(in: message, .modified) {
                onModified?(edit.text, edit.revision)
            }
        }

        func setDiffContent(original: String, modified: String) {
            let escapedOriginal = MonacoBridge.escapeForJS(original)
            let escapedModified = MonacoBridge.escapeForJS(modified)

            let js = "setDiffContent(`\(escapedOriginal)`, `\(escapedModified)`, \(revision));"
            webView?.evaluateJavaScript(js, completionHandler: nil)
        }

        /// The text to compare with alone: the one the user edits stays as it is.
        func setOriginal(_ original: String) {
            webView?.evaluateJavaScript("setOriginal(`\(MonacoBridge.escapeForJS(original))`);", completionHandler: nil)
        }

        func setReadOnly(_ readOnly: Bool) {
            webView?.evaluateJavaScript("setReadOnly(\(readOnly));", completionHandler: nil)
        }

        func setTheme(_ theme: String) {
            let js = "setTheme('\(theme)');"
            webView?.evaluateJavaScript(js, completionHandler: nil)
        }

        func setLanguage(_ language: String) {
            let js = "setLanguage('\(language)');"
            webView?.evaluateJavaScript(js, completionHandler: nil)
        }

    }
}

/// State of the Monaco editor: cursor, selection and selected text. The agent's `get_editor_state`
/// reads it through `MonacoEditorController.getEditorState`.
public struct MonacoEditorState: Codable, Sendable {
    public let line: Int
    public let column: Int
    public let selectionStartLine: Int
    public let selectionStartColumn: Int
    public let selectionEndLine: Int
    public let selectionEndColumn: Int
    public let selectedText: String
    public let language: String

    public var hasSelection: Bool {
        selectionStartLine != selectionEndLine || selectionStartColumn != selectionEndColumn
    }

    enum CodingKeys: String, CodingKey {
        case line, column
        case selectionStartLine = "selection_start_line"
        case selectionStartColumn = "selection_start_column"
        case selectionEndLine = "selection_end_line"
        case selectionEndColumn = "selection_end_column"
        case selectedText = "selected_text"
        case language
    }
}

/// Reveals lines in the editor from SwiftUI and reads what it shows. Connected to the web view after
/// `monacoReady`; the last reveal asked for before that waits and runs once the editor is ready.
public final class MonacoEditorController {
    weak var webView: WKWebView?
    var isReady: Bool = false
    private var pendingStartLine: Int?
    private var pendingStartColumn: Int?
    private var pendingEndLine: Int?
    private var pendingEndColumn: Int?

    public init() {}

    @MainActor
    public func reveal(line: Int, column: Int = 1) {
        reveal(startLine: line, startColumn: column, endLine: nil, endColumn: nil)
    }

    /// Selects a range and centers it. Without an end, it is `reveal(line:column:)`.
    @MainActor
    public func reveal(startLine: Int, startColumn: Int = 1, endLine: Int?, endColumn: Int?) {
        guard startLine > 0 else { return }
        if isReady, let webView {
            let sL = startLine
            let sC = max(1, startColumn)
            let eL = endLine ?? 0
            let eC = endColumn ?? 0
            let js = "revealRange(\(sL), \(sC), \(eL), \(eC));"
            webView.evaluateJavaScript(js, completionHandler: nil)
        } else {
            pendingStartLine = startLine
            pendingStartColumn = max(1, startColumn)
            pendingEndLine = endLine
            pendingEndColumn = endColumn
        }
    }

    /// Called when the editor says `monacoReady`: runs the pending reveal, if any, and forgets it.
    @MainActor
    func flushPendingReveal() {
        guard let start = pendingStartLine, let webView else { return }
        let sC = pendingStartColumn ?? 1
        let eL = pendingEndLine ?? 0
        let eC = pendingEndColumn ?? 0
        webView.evaluateJavaScript("revealRange(\(start), \(sC), \(eL), \(eC));", completionHandler: nil)
        pendingStartLine = nil
        pendingStartColumn = nil
        pendingEndLine = nil
        pendingEndColumn = nil
    }

    /// The editor's current state. `nil` rather than default values while it is not ready, so the caller
    /// knows there is nothing to report.
    @MainActor
    public func getEditorState() async -> MonacoEditorState? {
        guard isReady, let webView else { return nil }
        guard let json = try? await webView.evaluateJavaScript("getEditorState()") as? String,
              let data = json.data(using: .utf8) else {
            return nil
        }
        return try? JSONDecoder().decode(MonacoEditorState.self, from: data)
    }

    /// The cursor, the selection and the scroll as JSON, to restore them on coming back to the file.
    @MainActor
    public func saveViewState() async -> String? {
        guard isReady, let webView else { return nil }
        let result = try? await webView.evaluateJavaScript("getViewState()")
        return result as? String
    }
}

/// Monaco's editor for one text, loaded from the bundle.
public struct MonacoEditorView: PlatformViewRepresentable {
    let content: String
    /// Identifies the content the editor must have. The editor gets it only when this changes, so what
    /// the user has typed stays when `content` is updated by a save. Without it, `content` decides.
    var revision: Int?
    let config: MonacoConfig
    var onSave: ((String, Int) -> Void)?
    /// The whole text after each edit by the user, and the revision of the content they edited.
    var onModified: ((String, Int) -> Void)?
    var controller: MonacoEditorController?
    /// Serialized editor state (cursor, selection, scroll) applied right after the content, to restore
    /// the position in a file seen before.
    var viewStateJSON: String?

    public init(
        content: String,
        revision: Int? = nil,
        config: MonacoConfig = MonacoConfig(),
        controller: MonacoEditorController? = nil,
        viewStateJSON: String? = nil,
        onSave: ((String, Int) -> Void)? = nil,
        onModified: ((String, Int) -> Void)? = nil
    ) {
        self.content = content
        self.revision = revision
        self.config = config
        self.controller = controller
        self.viewStateJSON = viewStateJSON
        self.onSave = onSave
        self.onModified = onModified
    }

    #if os(macOS)
    public func makeNSView(context: Context) -> WKWebView { makeWebView(context: context) }
    public func updateNSView(_ webView: WKWebView, context: Context) { updateWebView(webView, context: context) }
    #else
    public func makeUIView(context: Context) -> WKWebView { makeWebView(context: context) }
    public func updateUIView(_ webView: WKWebView, context: Context) {
        updateWebView(webView, context: context)
        (webView as? MonacoWebView)?.receive(context.environment.panelKeyboardRequest)
    }
    #endif

    private func makeWebView(context: Context) -> WKWebView {
        let webView = createWebView(context: context)
        context.coordinator.webView = webView
        context.coordinator.pendingContent = content
        context.coordinator.revision = revision ?? 0
        context.coordinator.pendingViewState = viewStateJSON
        context.coordinator.config = config
        context.coordinator.onSave = onSave
        context.coordinator.onModified = onModified
        context.coordinator.controller = controller
        controller?.webView = webView

        loadLocalHTML(webView: webView)

        return webView
    }

    private func updateWebView(_ webView: WKWebView, context: Context) {
        context.coordinator.onSave = onSave
        context.coordinator.onModified = onModified
        context.coordinator.controller = controller
        controller?.webView = webView
        if context.coordinator.isReady {
            controller?.isReady = true
        }

        let isNew = revision.map { $0 != context.coordinator.revision } ?? (context.coordinator.pendingContent != content)
        if isNew {
            context.coordinator.pendingContent = content
            context.coordinator.revision = revision ?? 0
            context.coordinator.pendingViewState = viewStateJSON
            if context.coordinator.isReady {
                context.coordinator.setContent(content, viewState: viewStateJSON)
            }
        }

        let previous = context.coordinator.config
        context.coordinator.config = config
        guard context.coordinator.isReady else { return }
        // Opening a file of another type reuses the editor, so Monaco's model must get the new
        // language for the highlighting to follow.
        if previous.language != config.language { context.coordinator.setLanguage(config.language) }
        if previous.theme != config.theme { context.coordinator.setTheme(config.theme) }
        if previous.readOnly != config.readOnly { context.coordinator.setReadOnly(config.readOnly) }
        // The bottom safe area changes with the orientation.
        if previous.bottomPadding != config.bottomPadding { context.coordinator.setBottomPadding(config.bottomPadding) }
    }

    public func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    private func createWebView(context: Context) -> WKWebView {
        MonacoBridge.makeWebView(delegate: context.coordinator)
    }

    private func loadLocalHTML(webView: WKWebView) {
        MonacoBridge.loadBundledHTML("monaco-editor", into: webView)
    }

    public class Coordinator: NSObject, WKNavigationDelegate, WKScriptMessageHandler {
        var webView: WKWebView?
        var pendingContent: String = ""
        var revision = 0
        var pendingViewState: String?
        var config: MonacoConfig = MonacoConfig()
        var isReady = false
        var onSave: ((String, Int) -> Void)?
        var onModified: ((String, Int) -> Void)?
        weak var controller: MonacoEditorController?

        public func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            let js = "initEditor(\(config.toJSON()));"
            webView.evaluateJavaScript(js, completionHandler: nil)
        }

        public func userContentController(_ userContentController: WKUserContentController,
                                         didReceive message: WKScriptMessage) {
            if message.name == MonacoBridge.Message.ready.rawValue {
                isReady = true
                // What changed while the page was starting.
                setLanguage(config.language)
                setTheme(config.theme)
                setReadOnly(config.readOnly)
                setContent(pendingContent, viewState: pendingViewState)
                #if os(iOS)
                (webView as? MonacoWebView)?.panelFocusScript = "editor.focus()"
                #endif
                if let controller {
                    controller.webView = webView
                    controller.isReady = true
                    Task { @MainActor in controller.flushPendingReveal() }
                }
            } else if let save = MonacoBridge.text(in: message, .save) {
                onSave?(save.text, save.revision)
            } else if let edit = MonacoBridge.text(in: message, .modified) {
                onModified?(edit.text, edit.revision)
            }
        }

        /// Applies the content and, optionally, an editor state. Both go in one JavaScript call, so the
        /// editor does not jump to the start before the saved position is applied.
        func setContent(_ content: String, viewState: String? = nil) {
            let escapedContent = MonacoBridge.escapeForJS(content)
            let escapedState = MonacoBridge.escapeForJS(viewState ?? "")
            let js = "setContent(`\(escapedContent)`, `\(escapedState)`, \(revision));"
            webView?.evaluateJavaScript(js, completionHandler: nil)
        }

        func setReadOnly(_ readOnly: Bool) {
            webView?.evaluateJavaScript("setReadOnly(\(readOnly));", completionHandler: nil)
        }

        func setTheme(_ theme: String) {
            let js = "setTheme('\(theme)');"
            webView?.evaluateJavaScript(js, completionHandler: nil)
        }

        func setLanguage(_ language: String) {
            let js = "setLanguage('\(language)');"
            webView?.evaluateJavaScript(js, completionHandler: nil)
        }

        func setBottomPadding(_ points: Int) {
            webView?.evaluateJavaScript("setBottomPadding(\(points));", completionHandler: nil)
        }
    }
}
