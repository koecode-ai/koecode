// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import WebKit
import XCTest
@testable import KoeCode

/// What the user typed over a diff in Git and has not saved, on the real panel and its Monaco.
@MainActor
final class GitUnsavedEditsTests: XCTestCase {
    private static let repo = URL(fileURLWithPath: "/recetas", isDirectory: true)

    @Observable
    fileprivate final class Host {
        var isShown = true
        var connection: HostConnection?
    }

    private struct HostView: View {
        let host: Host
        let source: DiffSource
        let sessionId: UUID

        var body: some View {
            if host.isShown {
                GitDiffSplitView(repositoryPath: GitUnsavedEditsTests.repo, dataSource: source, sessionId: sessionId)
                    .environment(host.connection)
            }
        }
    }

    private let sessionId = UUID()
    private let source = DiffSource()
    private let host = Host()
    private var window: NSWindow!

    private var unsaved: [String] { EditorStateRegistry.shared.unsavedFiles(of: sessionId).map(\.lastPathComponent) }

    override func setUp() async throws {
        source.unstaged = ["menu.txt"]
        window = NSWindow(contentRect: CGRect(x: -30000, y: -30000, width: 1000, height: 500), styleMask: [.borderless],
                          backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView: HostView(host: host, source: source, sessionId: sessionId))
        window.orderBack(nil)
    }

    override func tearDown() async throws {
        window.contentView = nil
        window.orderOut(nil)
    }

    func testAnotherFileAndBackKeepsWhatWasTyped() async throws {
        try await waitForText("menu.txt disk")
        XCTAssertEqual(unsaved, [], "a text the panel gives the editor is no edit")
        try await type("mine ")
        XCTAssertEqual(unsaved, ["menu.txt"])

        source.show(unstaged: ["other.txt"])
        try await waitForText("other.txt disk")
        XCTAssertEqual(unsaved, ["menu.txt"])

        source.show(unstaged: ["menu.txt"])
        try await waitForText("mine menu.txt disk")
    }

    func testThePanelGoingAwayKeepsWhatWasTyped() async throws {
        try await waitForText("menu.txt disk")
        try await type("mine ")
        host.isShown = false
        try await wait("the panel to go") { webView == nil }
        host.isShown = true
        try await waitForText("mine menu.txt disk")
    }

    /// The editor still has the first file while the next one is read.
    func testWhatIsTypedWhileAnotherFileLoadsIsOfTheFirst() async throws {
        try await waitForText("menu.txt disk")
        source.hold()
        source.show(unstaged: ["other.txt"])
        try await wait("the read") { source.reads.contains("other.txt") }
        try await type("mine ")
        source.release()
        try await waitForText("other.txt disk")
        XCTAssertEqual(unsaved, ["menu.txt"])
        XCTAssertEqual(EditorStateRegistry.shared.edits(for: sessionId).text(of: Self.repo.appendingPathComponent("menu.txt")),
                       "mine menu.txt disk")
    }

    func testANewFileKeepsWhatWasTypedUntilItIsSaved() async throws {
        try await waitForText("menu.txt disk")
        source.show(unstaged: [], untracked: ["new.txt"])
        try await waitForText("new.txt disk")
        try await type("mine ")
        source.show(unstaged: ["other.txt"], untracked: [])
        try await waitForText("other.txt disk")
        source.show(unstaged: [], untracked: ["new.txt"])
        try await waitForText("mine new.txt disk")

        _ = try await webView?.evaluateJavaScript("save(); 0")
        try await wait("the save") { unsaved.isEmpty }
        XCTAssertEqual(source.saved, ["new.txt": "mine new.txt disk"])
    }

    /// The first file's read ends when the second is on screen.
    func testALateReadOfThePreviousFileIsDropped() async throws {
        try await waitForText("menu.txt disk")
        for (isNew, slow, next) in [(false, "slow.txt", "other.txt"), (true, "slow.new", "other.new")] {
            func show(_ path: String) {
                source.show(unstaged: isNew ? [] : [path], untracked: isNew ? [path] : [])
            }
            source.hold(slow)
            show(slow)
            try await wait("the slow read") { source.reads.contains(slow) }
            show(next)
            try await waitForText("\(next) disk")
            source.release()
            try await Task.sleep(for: .milliseconds(300))
            try await waitForText("\(next) disk")
            try await type("mine ")
            _ = try await webView?.evaluateJavaScript("save(); 0")
            try await wait("the save") { source.saved[next] != nil }
            XCTAssertEqual(source.saved[next], "mine \(next) disk")
            XCTAssertNil(source.saved[slow])
        }
    }

    /// The editor still has the first file while the next one is read, or its page has not taken the next one yet.
    func testASaveOfTheTextBeforeGoesToItsFile() async throws {
        try await waitForText("menu.txt disk")
        for (isNew, first, next) in [(false, "first.txt", "other.txt"), (true, "first.new", "other.new")] {
            func show(_ path: String) {
                source.show(unstaged: isNew ? [] : [path], untracked: isNew ? [path] : [])
            }
            show(first)
            try await waitForText("\(first) disk")
            try await type("mine ")
            source.hold(next)
            show(next)
            try await wait("the read") { source.reads.contains(next) }
            _ = try await webView?.evaluateJavaScript("save(); 0")
            try await wait("the save") { source.saved[first] == "mine \(first) disk" }

            _ = try await webView?.evaluateJavaScript(
                "window.\(isNew ? "setContent" : "setDiffContent") = function() { window.isBehind = true }; 0")
            try await type("again ")
            source.release()
            try await waitInPage("window.isBehind === true")
            _ = try await webView?.evaluateJavaScript("save(); 0")
            try await wait("the save") { source.saved[first] == "again mine \(first) disk" }
            XCTAssertNil(source.saved[next])
            XCTAssertEqual(unsaved, [])
        }
    }

    /// The file is shown again while its save is on its way, and that read brings the text from before it.
    func testAReadFromBeforeASaveIsNotShown() async throws {
        try await waitForText("menu.txt disk")
        for (isNew, saved, other) in [(false, "saved.txt", "other.txt"), (true, "saved.new", "other.new")] {
            func show(_ path: String) {
                source.show(unstaged: isNew ? [] : [path], untracked: isNew ? [path] : [])
            }
            show(saved)
            try await waitForText("\(saved) disk")
            try await type("mine ")
            show(other)
            try await waitForText("\(other) disk")
            let reads = source.reads.count
            source.hold(saved, readingFirst: true)
            show(saved)
            try await wait("the read") { source.reads.count > reads }

            let file = GitWorkingFile(path: saved, repo: Self.repo, edits: EditorStateRegistry.shared.edits(for: sessionId),
                                      source: source)
            file.edits.save(file.url) { [source] text, version in
                await source.saveFileContent(path: saved, repo: Self.repo, content: text, replacing: version)
            }
            try await wait("the save") { unsaved.isEmpty }
            source.release()
            try await waitForText("mine \(saved) disk")
            try await type("more ")
            _ = try await webView?.evaluateJavaScript("save(); 0")
            try await wait("the save") { unsaved.isEmpty }
            XCTAssertEqual(source.saved[saved], "more mine \(saved) disk")
        }
    }

    /// The save ends once the file was read, with the text of HEAD still on its way.
    func testASaveThatEndsWhileHeadIsReadIsShown() async throws {
        try await waitForText("menu.txt disk")
        try await type("mine ")
        source.show(unstaged: ["other.txt"])
        try await waitForText("other.txt disk")
        let reads = source.reads.count
        source.hold("menu.txt", headOnly: true)
        source.show(unstaged: ["menu.txt"])
        try await wait("both reads") { source.reads.count >= reads + 2 }
        try await Task.sleep(for: .milliseconds(100))
        let file = GitWorkingFile(path: "menu.txt", repo: Self.repo, edits: EditorStateRegistry.shared.edits(for: sessionId),
                                  source: source)
        file.edits.save(file.url) { [source] text, version in
            await source.saveFileContent(path: "menu.txt", repo: Self.repo, content: text, replacing: version)
        }
        try await wait("the save") { unsaved.isEmpty }
        source.release()
        try await waitForText("mine menu.txt disk")
    }

    // MARK: Another program's changes

    /// Nothing of the list moves with it: neither file has hunks here, and git has none of a new one.
    func testAnOpenFileFollowsTheAgentUntilTheUserTypes() async throws {
        try await waitForText("menu.txt disk")
        for (isNew, path) in [(false, "live.txt"), (true, "live.new")] {
            source.show(unstaged: isNew ? [] : [path], untracked: isNew ? [path] : [])
            try await waitForText("\(path) disk")
            source.write(path, "first")
            source.repositoryChanged()
            try await waitForText("first")

            // A change of something else leaves the editor alone, cursor included.
            _ = try await webView?.evaluateJavaScript("\(editor).setPosition({lineNumber: 1, column: 4}); 0")
            let reads = source.reads.count
            source.repositoryChanged()
            try await wait("the read") { source.reads.count > reads }
            try await Task.sleep(for: .milliseconds(200))
            let column = try await webView?.evaluateJavaScript("\(editor).getPosition().column") as? Int
            XCTAssertEqual(column, 4)

            try await type("mine ")
            source.write(path, "second")
            source.repositoryChanged()
            if !isNew { try await waitInPage("diffEditor.getOriginalEditor().getValue() === 'second'") }
            try await Task.sleep(for: .milliseconds(500))
            try await waitForText("mine first")
            _ = try await webView?.evaluateJavaScript("save(); 0")
            try await wait("the question") { window.attachedSheet != nil }
            XCTAssertEqual(source.saved[path], "second")
            let sheet = try XCTUnwrap(window.attachedSheet)
            window.endSheet(sheet)
            EditorStateRegistry.shared.edits(for: sessionId).discard(Self.repo.appendingPathComponent(path))
            try await wait("the question to go") { window.attachedSheet == nil }
        }
    }

    func testWhatWasTypedIsNotSavedOverWhatTheAgentWroteMeanwhile() async throws {
        try await waitForText("menu.txt disk")
        try await type("mine ")
        source.show(unstaged: ["other.txt"])
        try await waitForText("other.txt disk")
        source.write("menu.txt", "the agent's")
        source.show(unstaged: ["menu.txt"])
        try await waitForText("mine menu.txt disk")

        _ = try await webView?.evaluateJavaScript("save(); 0")
        try await wait("the question") { window.attachedSheet != nil }
        XCTAssertEqual(source.saved, ["menu.txt": "the agent's"])
        XCTAssertEqual(unsaved, ["menu.txt"])
    }

    func testWhatWasTypedInGitIsNotSavedFromFilesOverWhatTheAgentWrote() async throws {
        source.show(unstaged: ["menu.md"])
        try await waitForText("menu.md disk")
        try await type("mine ")
        host.isShown = false
        let menu = Self.repo.appendingPathComponent("menu.md")
        let panel = FilesPanelRig(files: ScriptedFiles(texts: [menu: "the agent's"]), opening: menu, sessionId: sessionId)
        defer { panel.close() }
        try await panel.waitForText("mine menu.md disk")

        try await panel.save()
        try await panel.waitForQuestion()
        XCTAssertEqual(panel.files.texts, [menu: "the agent's"])
        try await panel.answer(L10n.filesOverwrite)
        XCTAssertEqual(panel.files.texts, [menu: "mine menu.md disk"])
        XCTAssertEqual(unsaved, [])
    }

    /// Git read a later version than the text Files still has.
    func testFilesComesBackWithTheVersionOfItsText() async throws {
        source.show(unstaged: ["menu.md"])
        host.isShown = false
        let menu = Self.repo.appendingPathComponent("menu.md")
        let panel = FilesPanelRig(files: ScriptedFiles(texts: [menu: "menu.md disk"]), opening: menu, sessionId: sessionId)
        defer { panel.close() }
        try await panel.waitForText("menu.md disk")
        panel.host.isShown = false
        await panel.settle()

        panel.files.texts = [menu: "the agent's"]
        source.write("menu.md", "the agent's")
        host.isShown = true
        try await waitForText("the agent's")
        host.isShown = false

        panel.files.hold()
        panel.host.isShown = true
        try await panel.waitForText("menu.md disk")
        try await panel.type("mine ")
        panel.files.release()
        await panel.settle()
        try await panel.save()
        try await panel.waitForQuestion()
        XCTAssertEqual(panel.files.texts, [menu: "the agent's"])
    }

    // MARK: Git and Files at once, on the same file

    private let menu = URL(fileURLWithPath: "/recetas/menu.md")

    /// Both panels on `menu.md`, which Git calls `menu.md disk`.
    private func bothPanels() async throws -> FilesPanelRig {
        try await waitForText("menu.txt disk")
        source.show(unstaged: ["menu.md"])
        try await waitForText("menu.md disk")
        let panel = FilesPanelRig(files: ScriptedFiles(texts: [menu: "menu.md disk"]), opening: menu, sessionId: sessionId)
        addTeardownBlock { @MainActor in panel.close() }
        try await panel.waitForText("menu.md disk")
        return panel
    }

    private func agentWrites(_ text: String, in panel: FilesPanelRig) async throws {
        source.write("menu.md", text)
        panel.files.change(menu, to: text)
        try await panel.waitForText(text)
    }

    /// Files read the agent's version; Git still shows the one before.
    func testGitDoesNotSaveItsOlderTextOverTheVersionFilesRead() async throws {
        let panel = try await bothPanels()
        try await agentWrites("the agent's", in: panel)
        try await waitForText("menu.md disk")

        _ = try await webView?.evaluateJavaScript("save(); 0")
        await panel.settle()
        XCTAssertEqual(source.saved, ["menu.md": "the agent's"], "nothing typed is nothing to save")
        XCTAssertNil(window.attachedSheet)

        try await type("mine ")
        try await panel.waitForText("mine menu.md disk")
        _ = try await webView?.evaluateJavaScript("save(); 0")
        try await wait("the question") { window.attachedSheet != nil }
        XCTAssertEqual(source.saved, ["menu.md": "the agent's"])
        XCTAssertEqual(unsaved, ["menu.md"])
    }

    func testEachPanelGoesOnFromWhatTheOtherLeftUnsaved() async throws {
        let panel = try await bothPanels()
        try await panel.type("one ")
        try await waitForText("one menu.md disk")
        try await type("two ")
        try await panel.waitForText("two one menu.md disk")
        try await panel.type("three ")
        try await waitForText("three two one menu.md disk")

        _ = try await webView?.evaluateJavaScript("save(); 0")
        try await wait("the save") { unsaved.isEmpty }
        XCTAssertEqual(source.saved, ["menu.md": "three two one menu.md disk"])

        // Files goes on from what Git saved.
        panel.files.texts = [menu: "three two one menu.md disk"]
        try await panel.type("four ")
        try await panel.save()
        XCTAssertNil(panel.question)
        XCTAssertEqual(panel.files.texts, [menu: "four three two one menu.md disk"])
    }

    func testClosingTheTabInFilesReadsTheFileAgainInGit() async throws {
        let panel = try await bothPanels()
        try await panel.type("mine ")
        try await waitForText("mine menu.md disk")
        source.write("menu.md", "the agent's")
        try panel.closeTab()
        try await wait("the question") { panel.question != nil }
        try await panel.answer(L10n.filesDiscard)
        try await waitForText("the agent's")
        try await type("mine ")
        _ = try await webView?.evaluateJavaScript("save(); 0")
        try await wait("the save") { unsaved.isEmpty }
        XCTAssertEqual(source.saved, ["menu.md": "mine the agent's"])
    }

    /// The file is staged too, so it stays on screen once its changes are discarded.
    func testADiscardedFileStillOnScreenIsReadAgain() async throws {
        let panel = try await bothPanels()
        try await type("mine ")
        source.write("menu.md", "staged")
        panel.files.texts = [menu: "staged"]
        source.unstaged = []
        await EditorStateRegistry.shared.edits(for: sessionId)
            .discard(["menu.md"], of: Self.repo, by: .discardFile(path: "menu.md"), in: source)
        try await waitForText("staged")
        try await panel.waitForText("staged")
        try await type("mine ")
        _ = try await webView?.evaluateJavaScript("save(); 0")
        try await wait("the save") { unsaved.isEmpty }
        XCTAssertEqual(source.saved, ["menu.md": "mine staged"])
    }

    /// Discarded in Git while Files was away, in another tab or on another session.
    func testADiscardedTextIsNotEditableOnComingBackToFiles() async throws {
        for anotherSession in [false, true] {
            let panel = FilesPanelRig(files: ScriptedFiles(texts: [menu: "menu.md disk"]), opening: menu)
            defer { panel.close() }
            let session = panel.sessionId
            func leave() { if anotherSession { panel.host.sessionId = UUID() } else { panel.host.isShown = false } }
            func comeBack() { if anotherSession { panel.host.sessionId = session } else { panel.host.isShown = true } }
            try await panel.waitForText("menu.md disk")
            try await panel.type("mine ")
            leave()
            await panel.settle()
            let edits = EditorStateRegistry.shared.edits(for: session)
            edits.discard(menu)

            panel.files.hold()
            // The second time, the read of the first one never came.
            for _ in 0..<2 {
                comeBack()
                await panel.settle()
                try? await panel.type("late ")
                XCTAssertEqual(edits.files, [], "nothing is typed over a text that is gone")
                leave()
                await panel.settle()
            }
            comeBack()
            panel.files.release()
            try await panel.waitForText("menu.md disk")
            try await panel.type("mine ")
            XCTAssertEqual(edits.text(of: menu), "mine menu.md disk")
        }
    }

    func testEveryEditReachesTheOtherEditorsOfTheFile() {
        let edits = UnsavedEdits()
        var (typing, following) = (edits.mount(menu, text: "", version: "v"), edits.mount(menu, text: "", version: "later"))
        for turn in 1...20 {
            let revisions = (typing.revision, following.revision)
            edits.edit(typing, text: "\(turn)")
            XCTAssertEqual(following.text, "\(turn)")
            XCTAssertEqual(following.version, "v", "the one it was typed over")
            XCTAssertEqual(typing.revision, revisions.0, "its editor already has it")
            XCTAssertNotEqual(following.revision, revisions.1)
            if turn.isMultiple(of: 7) { swap(&typing, &following) }
        }
        edits.discard(menu)
        XCTAssertTrue(typing.isDiscarded && following.isDiscarded)
        edits.edit(typing, text: "late")
        XCTAssertNil(edits.text(of: menu))
    }

    func testATextOfAnUnknownVersionIsNotWrittenWithoutAsking() async throws {
        let edits = UnsavedEdits()
        edits.edit(edits.mount(menu, text: "disk", version: nil), text: "mine")
        var writes: [String?] = []
        func save(overwrites: Bool) async -> FileWriteOutcome {
            await withCheckedContinuation { answer in
                edits.save(menu, overwrites: overwrites) { _, version in
                    writes.append(version)
                    return .saved(version: "mine")
                } ended: { answer.resume(returning: $0) }
            }
        }
        let refused = await save(overwrites: false)
        XCTAssertEqual(refused, .changed)
        XCTAssertEqual(writes, [])
        XCTAssertEqual(edits.conflicts, [menu])
        let written = await save(overwrites: true)
        XCTAssertEqual(written, .saved(version: "mine"))
        XCTAssertEqual(writes, [nil])
        XCTAssertEqual(edits.files, [])
    }

    func testAFileThatCannotBeReadSaysSoAndIsNotEdited() async throws {
        try await waitForText("menu.txt disk")
        for isNew in [false, true] {
            let (bad, good) = isNew ? ("bad.new", "good.new") : ("bad.txt", "good.txt")
            func show(_ path: String) {
                source.show(unstaged: isNew ? [] : [path], untracked: isNew ? [path] : [])
            }
            source.unreadable = [bad]
            show(bad)
            try await wait("the notice") { says(L10n.filesUnreadable) }
            // The page refuses it.
            try? await type("mine ")
            XCTAssertEqual(unsaved.filter { $0 == bad }, [])
            try await waitForText("")
            show(good)
            try await waitForText("\(good) disk")
            XCTAssertFalse(says(L10n.filesUnreadable))
            try await type("mine ")
            XCTAssertEqual(unsaved.contains(good), true)
        }
    }

    func testAFileUnreadableOfflineIsReadOnceTheEngineIsBack() async throws {
        let engine = FakeEngine()
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("koe-git-\(UUID())", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        var configuration = HostConnection.Configuration(primary: EngineTCPEndpoint(host: "mac.local", port: 1),
                                                         identity: identity.device, trust: .pinned(identity.certificateDER),
                                                         client: IOSClientScenarios.phoneInfo())
        let factory = engine.factory
        configuration.wrapTransport = { _ in factory() }
        let connection = HostConnection(configuration: configuration, appState: nil)
        addTeardownBlock {
            await connection.stop()
            try? FileManager.default.removeItem(at: root)
        }
        let connected = await connection.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")
        host.connection = connection
        try await waitForText("menu.txt disk")

        for (isNew, path) in [(false, "far.txt"), (true, "far.new")] {
            source.unreadable = [path]
            source.show(unstaged: isNew ? [] : [path], untracked: isNew ? [path] : [])
            try await wait("the notice") { says(L10n.filesUnreadable) }
            await connection.disconnect()
            try await wait("offline") { !connection.isConnected }
            try await Task.sleep(for: .milliseconds(100))
            source.unreadable = []
            _ = await connection.connect()
            try await waitForText("\(path) disk")
            XCTAssertFalse(says(L10n.filesUnreadable))
            try await type("mine ")
            XCTAssertTrue(unsaved.contains(path))

            // The engine is back before the read that it cut says that it failed.
            let late = "late-\(path)"
            source.unreadable = [late]
            source.hold(late, readingFirst: true)
            source.show(unstaged: isNew ? [] : [late], untracked: isNew ? [late] : [])
            try await wait("the read") { source.reads.contains(late) }
            await connection.disconnect()
            try await wait("offline") { !connection.isConnected }
            try await Task.sleep(for: .milliseconds(100))
            source.unreadable = []
            _ = await connection.connect()
            source.release()
            try await waitForText("\(late) disk")
            XCTAssertFalse(says(L10n.filesUnreadable))
        }
    }

    func testDiscardingAFilesChangesTakesWhatWasUnsavedOfItUnlessGitKeepsThem() async {
        let edits = UnsavedEdits()
        let (menu, kept) = (Self.repo.appendingPathComponent("menu.txt"), Self.repo.appendingPathComponent("kept.txt"))
        for file in [menu, kept] { edits.edit(edits.mount(file, text: "disk", version: "disk"), text: "mine") }
        source.show(unstaged: ["kept.txt"])
        await edits.discard(["menu.txt", "kept.txt"], of: Self.repo, by: .discardAll(pathspec: nil), in: source)
        XCTAssertEqual(edits.files, [kept])
    }

    func testASaveThatFailsSaysWhyAndKeepsWhatWasTyped() async throws {
        let edits = EditorStateRegistry.shared.edits(for: sessionId)
        try await waitForText("menu.txt disk")
        try await type("mine ")
        source.saveFailure = "the disk is full"
        _ = try await webView?.evaluateJavaScript("save(); 0")
        try await wait("the reason") { edits.saveErrors[Self.repo.appendingPathComponent("menu.txt")] == "the disk is full" }
        XCTAssertEqual(unsaved, ["menu.txt"])
        try await waitForText("mine menu.txt disk")

        source.saveFailure = nil
        _ = try await webView?.evaluateJavaScript("save(); 0")
        try await wait("the save") { unsaved.isEmpty }
        XCTAssertEqual(edits.saveErrors, [:])
    }

    // MARK: Helpers

    private func waitInPage(_ condition: String) async throws {
        let deadline = Date().addingTimeInterval(10)
        while (try? await webView?.evaluateJavaScript(condition)) as? Bool != true {
            guard Date() < deadline else { return XCTFail("timed out waiting for \(condition)") }
            try await Task.sleep(for: .milliseconds(20))
        }
    }

    private func says(_ text: String) -> Bool {
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { AccessibilityProbe.setAssistiveAppAttached(false) }
        return window.contentView.map { AccessibilityProbe.contains(text: text, in: $0) } ?? false
    }

    private var webView: WKWebView? {
        func find(in view: NSView) -> WKWebView? { (view as? WKWebView) ?? view.subviews.lazy.compactMap(find).first }
        return window.contentView.flatMap(find)
    }

    /// The editor of whichever page the panel shows: the diff's or the new file's.
    private let editor = "(typeof diffEditor !== 'undefined' ? diffEditor.getModifiedEditor() : editor)"

    private func type(_ text: String) async throws {
        _ = try await XCTUnwrap(webView).evaluateJavaScript(
            "\(editor).setPosition({lineNumber: 1, column: 1}); \(editor).trigger('keyboard', 'type', {text: '\(text)'}); 0")
        try await Task.sleep(for: .milliseconds(300))
    }

    private func waitForText(_ expected: String, line: UInt = #line) async throws {
        var text: String?
        let deadline = Date().addingTimeInterval(20)
        repeat {
            text = try? await webView?.evaluateJavaScript("\(editor).getValue()") as? String
            if text == expected { return }
            try await Task.sleep(for: .milliseconds(50))
        } while Date() < deadline
        XCTFail("the editor has \(text ?? "nothing"), not \(expected)", line: line)
    }

    private func wait(_ what: String, _ condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(10)
        while !condition() {
            guard Date() < deadline else { return XCTFail("timed out waiting for \(what)") }
            try await Task.sleep(for: .milliseconds(20))
        }
    }
}

/// A repository whose files hold their name and «disk».
@MainActor
final class DiffSource: GitDiffDataSource {
    var unstaged: [String] = []
    private var untracked: [String] = []
    private(set) var reads: [String] = []
    private(set) var saved: [String: String] = [:]
    /// The files whose reads fail.
    var unreadable: Set<String> = []
    private var status = 0
    private var onChange: (@MainActor () -> Void)?
    /// Reading the changes, or writing a file, fails with this.
    var readFailure: String?
    var saveFailure: String?
    private var isHeld = false
    /// The one file whose reads wait; nil is every file.
    private var heldPath: String?
    /// Only the reads of the text in HEAD wait.
    private var holdsHeadOnly = false
    /// The held reads already have the text of when they were asked for.
    private var readsFirst = false
    private var waiting: [CheckedContinuation<Void, Never>] = []

    /// The repository's changes are these now; the panel goes to the first one when its own left.
    func show(unstaged: [String], untracked: [String] = []) {
        self.unstaged = unstaged
        self.untracked = untracked
        status += 1
        onChange?()
    }

    func hold(_ path: String? = nil, headOnly: Bool = false, readingFirst: Bool = false) {
        holdsHeadOnly = headOnly
        isHeld = true
        readsFirst = readingFirst
        heldPath = path
    }

    /// The repository is as it was at first: git says nothing of it.
    func clean() {
        show(unstaged: [])
        status = 0
    }

    func repositoryChanged() {
        status += 1
        onChange?()
    }

    /// The agent writes `path`.
    func write(_ path: String, _ text: String) { saved[path] = text }

    func release() {
        isHeld = false
        waiting.forEach { $0.resume() }
        waiting = []
    }

    func fileContent(_ kind: GitFileContentKind, path: String, repo: URL) async -> GitFileContent {
        reads.append(path)
        let before = saved[path] ?? "\(path) disk"
        var wasHeld = isHeld && (heldPath == nil || heldPath == path)
        if holdsHeadOnly { if case .head = kind {} else { wasHeld = false } }
        let failed = unreadable.contains(path)
        if wasHeld { await withCheckedContinuation { waiting.append($0) } }
        if readsFirst && wasHeld ? failed : unreadable.contains(path) { return .unreadable }
        let text = readsFirst && wasHeld ? before : saved[path] ?? "\(path) disk"
        return .text(text, version: text)
    }

    func saveFileContent(path: String, repo: URL, content: String, replacing version: String?) async -> FileWriteOutcome {
        if let saveFailure { return .failed(message: saveFailure) }
        guard version == saved[path] ?? "\(path) disk" else { return .changed }
        saved[path] = content
        return .saved(version: content)
    }

    func loadAllChanges(repo: URL) async throws -> GitChanges {
        if let readFailure { throw EngineCallError(message: readFailure) }
        return GitChanges(staged: [], unstaged: unstaged.map { DiffFile(path: $0, oldPath: nil, status: .modified, hunks: []) },
                   untracked: untracked.map { GitUntrackedFile(path: $0) })
    }

    func statusFingerprint(repo: URL) async -> String { status == 0 || readFailure != nil ? "" : "\(status)" }

    func watchChanges(repo: URL, onChange: @escaping @MainActor () -> Void) -> GitDiffWatchToken? {
        self.onChange = onChange
        return Token()
    }

    func repositories(workingDirectory: URL) async -> [WorkspaceRepo] { [] }
    func currentBranch(repo: URL) async -> String? { "main" }
    func loadCommitChanges(sha: String, repo: URL) async -> [DiffFile] { [] }
    func commitSubject(sha: String, repo: URL) async -> String? { nil }
    func perform(_ action: GitDiffAction, repo: URL) async {}
    func commit(message: String, repo: URL) async throws -> String { "" }

    private final class Token: GitDiffWatchToken {
        func stop() {}
    }
}
