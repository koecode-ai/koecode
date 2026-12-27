// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import WebKit
import XCTest
@testable import KoeCode

/// What the window shows: the session of the panel, whether the panel is there, and which one.
@MainActor
@Observable
final class FilesPanelHost {
    var sessionId = UUID()
    var isShown = true
    var mount = 0
}

private struct FilesPanelHostView: View {
    let host: FilesPanelHost
    let files: ScriptedFiles

    var body: some View {
        if host.isShown {
            FileExplorerView(sessionId: host.sessionId, workingDirectory: URL(fileURLWithPath: "/recetas", isDirectory: true),
                             dataSource: files)
                .id(host.mount)
        } else {
            Color.clear
        }
    }
}

/// Files in a window off screen, with its editor driven as the user does.
@MainActor
final class FilesPanelRig {
    let files: ScriptedFiles
    let host = FilesPanelHost()
    var sessionId: UUID { host.sessionId }
    let hosting: NSView
    private let window: NSWindow

    init(files: ScriptedFiles, opening file: URL, sessionId: UUID = UUID()) {
        self.files = files
        host.sessionId = sessionId
        EditorStateRegistry.shared.setPendingOpen(sessionId: host.sessionId,
                                                  request: OpenFileRequest(sessionId: host.sessionId, fileURL: file))
        hosting = NSHostingView(rootView: FilesPanelHostView(host: host, files: files))
        window = NSWindow(contentRect: CGRect(x: -30000, y: -30000, width: 900, height: 500), styleMask: [.borderless],
                          backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        window.orderBack(nil)
    }

    func close() {
        window.contentView = nil
        window.orderOut(nil)
    }

    func agentOpens(_ file: URL) {
        NotificationCenter.default.post(name: .openFileRequested, object: nil,
                                        userInfo: ["request": OpenFileRequest(sessionId: sessionId, fileURL: file)])
    }

    /// The engine says that something under the folder changed (as it also does once it is
    /// connected again), and the panel has read its file.
    func engineChanged() async throws {
        let reads = files.reads
        files.onChange?([])
        try await wait("the file to be read again") { files.reads > reads }
        await settle()
    }

    /// Types at the start of the text, through Monaco's own input.
    func type(_ text: String, settling: Bool = true) async throws {
        let webView = try XCTUnwrap(webView)
        _ = try await webView.evaluateJavaScript(
            "editor.setPosition({lineNumber: 1, column: 1}); editor.trigger('keyboard', 'type', {text: '\(text)'}); 0")
        if settling { await settle() }
    }

    /// Saves as Monaco's own ⌘S does.
    func save() async throws {
        let webView = try XCTUnwrap(webView)
        _ = try await webView.evaluateJavaScript("save(); 0")
        await settle()
    }

    /// The buttons of the question over the panel, if there is one.
    var question: [String]? {
        window.attachedSheet.map { sheet in buttons(of: sheet).map(\.title) }
    }

    func waitForQuestion(line: UInt = #line) async throws {
        try await wait("the question") { question != nil }
        await settle()
    }

    func answer(_ title: String, line: UInt = #line) async throws {
        let sheet = try XCTUnwrap(window.attachedSheet, "no question", line: line)
        let button = try XCTUnwrap(buttons(of: sheet).first { $0.title == title }, title, line: line)
        button.performClick(nil)
        try await wait("the question to go") { window.attachedSheet !== sheet }
        await settle()
    }

    private func buttons(of sheet: NSWindow) -> [NSButton] {
        func find(in view: NSView) -> [NSButton] {
            ((view as? NSButton).map { [$0] } ?? []) + view.subviews.flatMap(find)
        }
        return sheet.contentView.map(find)?.filter { !$0.title.isEmpty } ?? []
    }

    /// Closes the tab on screen.
    func closeTab() throws { try press(L10n.close) }

    func press(_ name: String, line: UInt = #line) throws {
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { AccessibilityProbe.setAssistiveAppAttached(false) }
        let button = try XCTUnwrap(AccessibilityProbe.element(named: name, in: hosting), name, line: line)
        _ = button.accessibilityPerformPress?()
    }

    // MARK: Over the editor

    /// The editor's place, which is the whole panel under the tabs.
    var editorFrame: CGRect? { webView.map { $0.convert($0.bounds, to: hosting) } }

    /// The place of the formatted document over the editor, while there is one.
    var documentFrame: CGRect? {
        guard let editor = editorFrame else { return nil }
        return views(NSScrollView.self).map { $0.convert($0.bounds, to: hosting) }
            .first { editor.contains(CGPoint(x: $0.midX, y: $0.midY)) }
    }

    var showsProgress: Bool { !views(NSProgressIndicator.self).isEmpty }

    var editorHasKeyboard: Bool {
        guard let webView, let responder = window.firstResponder as? NSView else { return false }
        return responder.isDescendant(of: webView)
    }

    func focusEditor() throws { XCTAssertTrue(window.makeFirstResponder(try XCTUnwrap(webView))) }

    private func views<Kind: NSView>(_ kind: Kind.Type) -> [Kind] {
        func find(in view: NSView) -> [Kind] {
            if view is WKWebView { return [] }
            return ((view as? Kind).map { [$0] } ?? []) + view.subviews.flatMap(find)
        }
        return find(in: hosting)
    }

    /// Lets the panel take what just arrived.
    func settle() async {
        try? await Task.sleep(for: .milliseconds(300))
    }

    func waitForText(_ expected: String, line: UInt = #line) async throws {
        let deadline = Date().addingTimeInterval(20)
        while await text() != expected, Date() < deadline { try await Task.sleep(for: .milliseconds(50)) }
        try await expectText(expected, "in the end", line: line)
    }

    /// Monaco has `expected`, and it is the file the panel shows as open.
    func expectText(_ expected: String, _ when: String, line: UInt = #line) async throws {
        let text = await text()
        XCTAssertEqual(text, expected, when, line: line)
        XCTAssertTrue(hasOpenFile, "no file is open \(when)", line: line)
        XCTAssertFalse(says(L10n.filesUnreadable), "the panel says it cannot be read \(when)", line: line)
    }

    /// Whether the panel has a file's tab.
    var hasOpenFile: Bool { says(".md") }

    func says(_ text: String) -> Bool {
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { AccessibilityProbe.setAssistiveAppAttached(false) }
        return AccessibilityProbe.contains(text: text, in: hosting)
    }

    func wait(_ what: String, _ condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(10)
        while !condition() {
            guard Date() < deadline else { return XCTFail("timed out waiting for \(what)") }
            try await Task.sleep(for: .milliseconds(20))
        }
    }

    func text() async -> String? {
        try? await webView?.evaluateJavaScript("typeof editor !== 'undefined' && editor ? editor.getValue() : null") as? String
    }

    private var webView: WKWebView? {
        func find(in view: NSView) -> WKWebView? {
            (view as? WKWebView) ?? view.subviews.lazy.compactMap(find).first
        }
        return find(in: hosting)
    }
}

/// The engine's files: `texts` are the ones it serves now, and any other is refused.
@MainActor
final class ScriptedFiles: FileExplorerDataSource {
    var texts: [URL: String]
    /// Files that are no text.
    var others: [URL: FileReadOutcome] = [:]
    var writeOutcome = FileWriteOutcome.saved()
    /// An engine that cannot follow a file nor give the version of its text.
    var isOlderEngine = false
    private(set) var reads = 0
    /// What each write sent, in the order they came.
    private(set) var writes: [String] = []
    private var watches: [UUID: (url: URL, onChange: @MainActor () -> Void)] = [:]
    private(set) var onChange: (@MainActor ([URL]) -> Void)?
    private var held = false
    private var writesHeld = false
    private var waiting: [CheckedContinuation<Void, Never>] = []

    init(texts: [URL: String]) { self.texts = texts }

    /// From now on the reads wait for `release`.
    func hold() { held = true }

    /// From now on the writes wait for `release`.
    func holdWrites() { writesHeld = true }

    func release() {
        held = false
        writesHeld = false
        waiting.forEach { $0.resume() }
        waiting = []
    }

    func children(of directory: URL, depth: Int) async -> [FileExplorerNode] { [] }

    func readFile(at url: URL) async -> FileReadOutcome {
        reads += 1
        if held { await withCheckedContinuation { waiting.append($0) } }
        if let other = others[url] { return other }
        return texts[url].map { .text($0, version: isOlderEngine ? nil : $0) } ?? .unreadable
    }

    func writeFile(at url: URL, content: String, replacing version: String?) async -> FileWriteOutcome {
        writes.append(content)
        if writesHeld { await withCheckedContinuation { waiting.append($0) } }
        guard writeOutcome.isSaved else { return writeOutcome }
        if let version, texts[url] != version { return .changed }
        texts[url] = content
        return .saved(version: isOlderEngine ? nil : content)
    }

    func watchFile(_ url: URL, onChange: @escaping @MainActor () -> Void) async -> FileExplorerWatchToken? {
        guard !isOlderEngine else { return nil }
        let id = UUID()
        watches[id] = (url, onChange)
        return Token { [weak self] in MainActor.assumeIsolated { self?.watches[id] = nil } }
    }

    /// The files followed now.
    var watched: [URL] { watches.values.map(\.url) }

    /// Another program writes `url` (or removes it, with nil), and the engine tells who follows it.
    func change(_ url: URL, to text: String?) {
        texts[url] = text
        others[url] = nil
        tell(url)
    }

    func tell(_ url: URL) {
        for watch in Array(watches.values) where watch.url == url { watch.onChange() }
    }

    func gitStatus(workingDirectory: URL, invalidate: Bool) async -> [URL: KoeCode.GitFileStatus]? { [:] }

    func watchChanges(workingDirectory: URL, onChange: @escaping @MainActor ([URL]) -> Void) -> FileExplorerWatchToken? {
        self.onChange = onChange
        return Token {}
    }

    private final class Token: FileExplorerWatchToken {
        private let onStop: () -> Void
        init(_ onStop: @escaping () -> Void) { self.onStop = onStop }
        func stop() { onStop() }
    }
}
