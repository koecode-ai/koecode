// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import UIKit
import WebKit
import XCTest
@testable import iOS

/// The app's whole window while answers arrive, with and without the system's on-screen keyboard:
/// following the chat's end, the last text stays right above the chat bar; reading higher up,
/// nothing moves. Measured on the scroll view itself: at every frame while answers stream
/// (`EndMeter`), and against the bar's field once still.
@MainActor
final class ChatFollowTests: XCTestCase {
    /// Kept to the end of the process, as the app keeps its own (`ScreenshotDemoStorageTests.kept`).
    private static var kept: [Any] = []
    private var window: UIWindow!
    private var state: AppState!
    private let session = DemoContent.Ids.recipes

    override func tearDown() async throws {
        window?.endEditing(true)
        window?.isHidden = true
        window = nil
    }

    func testPhonePageOrder() {
        let a = UUID(), b = UUID(), c = UUID(), d = UUID()
        var order = PhoneSessionOrder()
        func pages(_ active: [UUID]) -> [UUID] { order.pages(active) { $0.uuidString } }
        XCTAssertEqual(pages([a, b, c]), [a, b, c])
        order.record(a.uuidString)
        order.record(b.uuidString)
        XCTAssertEqual(pages([a, b, c]), [c, a, b])
        order.record(a.uuidString)
        XCTAssertEqual(pages([a, b, c]), [c, b, a])
        XCTAssertEqual(pages([b, c]), [c, b])
        XCTAssertEqual(pages([b, c, d]), [c, d, b])
    }

    func testPhonePageOrderKeepsSessionsWithTheSameKey() {
        let a = UUID(), b = UUID(), c = UUID()
        var order = PhoneSessionOrder()
        func pages() -> [UUID] { order.pages([a, b, c]) { $0 == b ? "other" : "shared" } }
        XCTAssertEqual(pages(), [a, b, c])
        order.record("shared")
        XCTAssertEqual(pages(), [b, a, c])
    }

    func testSwipeAcrossProjectsAndSend() async throws {
        let detach = try AccessibilityProbe.attachAssistiveApp()
        defer { detach() }
        let defaults = UserDefaults.standard
        let saved = defaults.object(forKey: "recentPhoneSessions")
        let filter = defaults.object(forKey: "sessionListFilter")
        defer {
            defaults.set(saved, forKey: "recentPhoneSessions")
            defaults.set(filter, forKey: "sessionListFilter")
        }
        defaults.removeObject(forKey: "recentPhoneSessions")
        defaults.set(SharedSessionListFilter.projects.rawValue, forKey: "sessionListFilter")
        let api = DemoContent.Ids.recipesApi, shop = DemoContent.Ids.shop
        var selections: [UUID?] = []
        let host = try await show([], initial: shop) { selections.append($0) }
        func visiblePage(_ index: Int, of count: Int) throws -> UIScrollView {
            let pager = try XCTUnwrap(views(UIScrollView.self).first { $0.contentSize.width > 2 * self.window.bounds.width })
            XCTAssertEqual(pager.contentSize.width, CGFloat(count) * pager.bounds.width, accuracy: 1)
            XCTAssertEqual(pager.contentOffset.x, CGFloat(index) * pager.bounds.width, accuracy: 1)
            let input = try XCTUnwrap(field)
            let frame = input.convert(input.bounds, to: window)
            XCTAssertTrue(window.bounds.contains(CGPoint(x: frame.midX, y: frame.midY)))
            return pager
        }
        // Cold mount on the third page. Removing and restoring a page to its left moves its index.
        _ = try visiblePage(2, of: 5)
        for running in [false, true] {
            state.updateSession(session) { $0.isRunning = running }
            try await settled()
            _ = try visiblePage(running ? 2 : 1, of: running ? 5 : 4)
        }
        XCTAssertEqual(selections, [shop])
        host.userWantsSessionList = true
        for name in [DemoText.Names.recipes, DemoText.Names.recipesApi] {
            func row() -> NSObject? {
                AccessibilityProbe.elements(window).first {
                    $0.accessibilityTraits.contains(.button) && $0.accessibilityLabel?.contains(name) == true
                }
            }
            try await waitUntil(name) { row() != nil && self.field == nil }
            XCTAssertTrue(try XCTUnwrap(row()).accessibilityActivate())
        }
        try await waitUntil("project chat") { self.state.activeSessionId == api && self.field != nil }
        try await settled()
        let pager = try visiblePage(1, of: 5)
        XCTAssertEqual(selections, [shop, api])
        let width = pager.bounds.width
        func swipe(_ step: CGFloat, to id: UUID) async throws {
            pager.delegate?.scrollViewWillBeginDragging?(pager)
            pager.setContentOffset(CGPoint(x: pager.contentOffset.x + step * width, y: 0), animated: false)
            pager.delegate?.scrollViewDidEndDragging?(pager, willDecelerate: false)
            try await waitUntil("swipe to \(id)") { self.state.activeSessionId == id }
            try await settled()
        }
        func sendAndStay(_ id: UUID) async throws {
            let before = selections
            let input = try XCTUnwrap(field)
            XCTAssertNotNil(host.sendPrompt("Hello", isVoice: false))
            try await settled()
            XCTAssertEqual(state.activeSessionId, id)
            XCTAssertTrue(input === field)
            XCTAssertEqual(selections, before)
            _ = try visiblePage(4, of: 5)
        }
        try await swipe(1, to: shop)
        try await swipe(-1, to: api)
        try await sendAndStay(api)
        try await swipe(-1, to: DemoContent.Ids.koe)
        try await swipe(-1, to: DemoContent.Ids.travel)
        try await swipe(-1, to: shop)
        try await sendAndStay(shop)
        try await swipe(-1, to: api)
        try await sendAndStay(api)
        try await swipe(-1, to: shop)
    }

    func testNewSessionFromProjectTitle() async throws {
        try await withIPadSession { try await self.openNewSession() }
    }

    func testUsageFromChat() async throws {
        try await withIPadSession { try await self.openUsage() }
    }

    func testSessionSheetsInSequence() async throws {
        try await withIPadSession {
            defer { GuideNavigation.shared.close() }
            try await self.openNewSession()
            try await self.dismissSheet()
            try await self.openUsage()
            try await self.dismissSheet()
            GuideNavigation.shared.open()
            try await self.waitForSheet(L10n.guideTitle)
            GuideNavigation.shared.close()
            try await self.waitUntil("guide closed") { self.sheet == nil }
            self.state.pendingLinkPreview = .init(url: try XCTUnwrap(URL(string: "http://localhost:38471/")))
            try await self.waitUntil("link preview") { self.sheet?.isBeingPresented == false && !self.views(PreviewWebView.self).isEmpty }
            try await self.dismissSheet()
            try await self.openNewSession()
        }
    }

    private func withIPadSession(_ check: () async throws -> Void) async throws {
        let detach = try AccessibilityProbe.attachAssistiveApp()
        defer { detach() }
        try await show(ChatConversation.rows(2), regular: true)
        try await check()
        XCTAssertEqual(state.activeSessionId, session)
    }

    private var sheet: UIViewController? { window.rootViewController?.presentedViewController }

    private func dismissSheet() async throws {
        window.rootViewController?.dismiss(animated: true)
        try await waitUntil("sheet closed") { self.sheet == nil }
    }

    private func waitForSheet(_ title: String) async throws {
        try await waitUntil(title) {
            guard let sheet = self.sheet, !sheet.isBeingPresented, !sheet.isBeingDismissed,
                  sheet.popoverPresentationController == nil else { return false }
            return AccessibilityProbe.elements(sheet.view).contains { $0.accessibilityLabel == title }
        }
    }

    private func openNewSession() async throws {
        func activate(_ label: String, in view: UIView) throws {
            let button = try XCTUnwrap(AccessibilityProbe.elements(view).first {
                $0.accessibilityLabel == label && $0.accessibilityTraits.contains(.button)
            }, label)
            XCTAssertFalse(button.accessibilityTraits.contains(.notEnabled), label)
            XCTAssertTrue(button.accessibilityActivate())
        }
        try activate(L10n.projectActions, in: window)
        try await waitUntil("project menu") { self.sheet?.isBeingPresented == false }
        try activate(L10n.newSession, in: try XCTUnwrap(sheet?.view))
        try await waitForSheet(L10n.newSession)
    }

    private func openUsage() async throws {
        let field = try XCTUnwrap(field)
        field.insertText("/usage")
        try await settled()
        field.onReturn?()
        try await waitForSheet(L10n.usageSheetTitle)
    }

    func testProcessPage() async throws {
        let engine = try await show(ChatConversation.rows(2))
        let project = try XCTUnwrap(state.sessions[session]?.projectId)
        let actions = RemoteProjectProcessActions.make(projectId: project, host: engine, appState: state)
        actions.openURL("http://localhost:38471/")
        try await waitUntil("the process preview appears over the active session") {
            self.state.pendingLinkPreview == nil && !self.views(PreviewWebView.self).isEmpty
        }
    }

    func testChatLinkLeavesAgentPreviewAlone() async throws {
        let host = try await show(ChatConversation.rows(2))
        let page = try XCTUnwrap(URL(string: "http://localhost:38471/agent"))
        state.updateSession(session) { $0.webViewURL = page }
        let agent = state.observedSession(for: session).preview(on: host)
        agent.state.requestedURL = page
        let link = try XCTUnwrap(URL(string: "http://localhost:38471/link"))
        EngineLinkOpener.action(engine: host, appState: state)(link)
        try await waitUntil("chat link visible") {
            self.state.pendingLinkPreview == nil && !self.views(PreviewWebView.self).isEmpty
        }
        let visible = try XCTUnwrap(views(PreviewWebView.self).first)
        XCTAssertFalse(visible === agent.view)
        XCTAssertEqual(agent.state.requestedURL, page)
        XCTAssertNil(WebViewRegistry.shared.state(for: session))
    }

    func testAgentNavigationKeepsTheVisibleScreen() async throws {
        try await show(ChatConversation.rows(2))
        let sinks = IOSDeviceSinks(appState: state, endVoice: { _ in false })
        let rpc = HostDeviceRPCs(offersLoopbackTunnel: nil, setWebView: { _, _ in }, selectSession: { _ in })
        rpc.sinks = sinks
        func page(_ title: String) throws -> EngineDeviceURL {
            let url = try XCTUnwrap(URL(string: "data:text/html,%3Ctitle%3E\(title)%3C/title%3E"))
            return EngineDeviceURL(raw: url.absoluteString, url: url)
        }
        _ = try await rpc.openWebview(sessionId: session, url: page("First"), title: nil, presentation: nil)
        try await waitUntil("first document") { self.views(PreviewWebView.self).first?.title == "First" }
        let web = try XCTUnwrap(views(PreviewWebView.self).first)
        var responder: UIResponder? = web
        while let current = responder, !(current is UINavigationController) { responder = current.next }
        let stack = try XCTUnwrap(responder as? UINavigationController)
        try await waitUntil("first push finished") { stack.transitionCoordinator == nil }
        let screen = try XCTUnwrap(stack.topViewController)
        _ = try await rpc.navigateWebview(sessionId: session, url: page("Second"), navAction: nil)
        try await waitUntil("second document") {
            self.state.pendingWebView == nil && self.views(PreviewWebView.self).first?.title == "Second"
                && stack.transitionCoordinator == nil
        }
        XCTAssertTrue(stack.topViewController === screen)
        XCTAssertTrue(views(PreviewWebView.self).first === web)
    }

    func testAnAnswerGrowsAboveTheKeyboard() async throws {
        try await show(ChatConversation.rows(2))
        try await keyboard(up: true)
        try await send("Several\nlines\nof\ntext")
        try await checkFollows("the prompt")
        // From a chat shorter than the screen to one longer than it.
        for part in 0..<4 {
            try await receive(part)
            try await checkFollows("part \(part)")
        }
        try await keyboard(up: false)
        try await receive(4)
        try await checkFollows("without the keyboard")
        try await keyboard(up: true)
        try await receive(5, tool: true)
        try await checkFollows("the keyboard back, with a tool")
        field?.insertText("a\nlonger\ndraft")
        try await receive(6)
        try await checkFollows("a taller field")
        state.updateSession(session) { $0.isProcessing = false; $0.isThinking = false }
        try await checkFollows("the turn's end")
    }

    func testAnswerUnderAFingerAtTheEndIsFollowed() async throws {
        try await show(ChatConversation.rows(30))
        try await keyboard(up: true)
        try await send("Hello")
        try await receive(0)
        try await drag(up: 5) { for part in 1..<4 { try await self.receive(part) } }
        try await checkFollows("the finger left")
        try await receive(4)
        try await checkFollows("the next part")
    }

    func testAFingerThatGoesNowhereKeepsFollowing() async throws {
        try await show(ChatConversation.rows(30))
        try await keyboard(up: true)
        try await drag(up: 5) {}
        try await receive(0)
        try await checkFollows("an answer after the finger left")
    }

    func testKeyboardComingUpUnderAFingerAtTheEndIsFollowed() async throws {
        try await show(ChatConversation.rows(30))
        try await drag(up: 5) { try await self.keyboard(up: true) }
        try await checkFollows("the finger left")
        try await receive(0)
        try await checkFollows("an answer")
    }

    func testReadingStaysPutUntilThePromptIsSent() async throws {
        try await show(ChatConversation.rows(30))
        try await keyboard(up: true)
        try await send("Hello")
        for part in 0..<4 { try await receive(part) }
        try await drag(up: 400) { try await self.receive(4) }
        let reading = try XCTUnwrap(chat).contentOffset.y
        XCTAssertGreaterThan(try endBelowBar(), 300)
        for part in 5..<7 { try await receive(part) }
        XCTAssertEqual(try XCTUnwrap(chat).contentOffset.y, reading, accuracy: 1)
        // The last line on screen stays right above the bar, wherever the keyboard leaves it.
        let end = try endBelowBar()
        try await keyboard(up: false)
        XCTAssertEqual(try endBelowBar(), end, accuracy: 1)
        try await keyboard(up: true)
        XCTAssertEqual(try endBelowBar(), end, accuracy: 1)
        try await send("Back")
        try await checkFollows("the prompt")
        try await receive(7)
        try await checkFollows("its answer")
    }

    // MARK: - Without the keyboard, at an answer's own pace

    func testNoFrameLeavesTheEndWhileAnswersStream() async throws {
        try await show(ChatConversation.rows(2))
        let meter = EndMeter { [weak self] in self?.chat }
        for turn in 0..<4 { try await stream(turn) }
        try await meter.checkFollowed()
    }

    func testNoFrameLeavesTheEndInVoiceMode() async throws {
        try await show(ChatConversation.rows(40))
        let meter = EndMeter { [weak self] in self?.chat }
        state.voiceFSMState = .listeningReady
        addTeardownBlock { @MainActor in LiveTranscript.shared.sent() }
        try await pause(400)
        let scroll = try XCTUnwrap(chat)
        let restingHeight = scroll.contentSize.height
        state.voiceFSMState = .capturing
        try await waitUntil("speech meter appears") { scroll.contentSize.height > restingHeight }
        state.voiceFSMState = .listeningReady
        try await waitUntil("discard leaves no gap") { scroll.contentSize.height == restingHeight }
        state.voiceFSMState = .capturing
        try await pause(300)
        for words in 1..<14 {
            LiveTranscript.shared.update(Array(repeating: "several words", count: words).joined(separator: " "))
            try await pause(50)
        }
        LiveTranscript.shared.sent()
        try await stream(0, ends: false)
        // To the keyboard's bar with the answer in course.
        state.voiceFSMState = .inactive
        try await stream(1, prompt: false)
        try await meter.checkFollowed()
    }

    func testOpeningAChatThatIsAnsweringShowsItsEnd() async throws {
        try await show(ChatConversation.rows(2))
        state.activeSessionId = DemoContent.Ids.shop
        try await pause(400)
        state.updateSession(session) { $0.messages = []; $0.isProcessing = true; $0.isThinking = true }
        state.activeSessionId = session
        let answer = Task { try await self.stream(0, prompt: false) }
        try await pause(180)
        // Its history lands over what already arrived.
        let history = ChatConversation.rows(60)
        state.updateSession(session) { $0.messages = history + $0.messages }
        try await pause(100)
        let meter = EndMeter { [weak self] in self?.chat }
        try await answer.value
        try await meter.checkFollowed()
    }

    func testBackAtTheEndWhileItGrowsIsFollowed() async throws {
        for momentum in [false, true] {
            window?.isHidden = true
            try await show(ChatConversation.rows(40))
            let answer = Task { try await self.stream(0, ends: false); try await self.stream(1, prompt: false) }
            try await pause(700)
            let above = endOffset - 700
            try await scroll(to: { above }, momentum: false)
            XCTAssertGreaterThan(try endBelowBar(), 300)
            try await scroll(to: { self.endOffset }, momentum: momentum)
            try await pause(50)
            let meter = EndMeter { [weak self] in self?.chat }
            try await answer.value
            try await meter.checkFollowed()
        }
    }

    func testBackAtTheEndFromTheHistoryIsFollowed() async throws {
        try await show(ChatConversation.longRows(80))
        let shown = try XCTUnwrap(chat).contentSize.height
        try await scroll(to: { 0 }, momentum: true)
        try await settled()
        XCTAssertGreaterThan(try XCTUnwrap(chat).contentSize.height, shown + 1000, "earlier rows")
        XCTAssertGreaterThan(try endBelowBar(), 1000)
        try await scroll(to: { self.endOffset }, momentum: true)
        try await settled()
        let meter = EndMeter { [weak self] in self?.chat }
        try await stream(0, prompt: false)
        try await meter.checkFollowed()
    }

    /// The wait for an answer is when the chat gets touched, and a turn that starts with a tool waits longer.
    func testATouchWhileAToolRunsKeepsFollowing() async throws {
        try await show(ChatConversation.rows(40))
        for (turn, pull) in [-4, 70].enumerated() {
            for startsWithTool in [true, false] {
                let id = "\(turn)\(startsWithTool)"
                state.updateSession(session) {
                    $0.messages.append(ChatMessage(id: "u\(id)", text: "Go", type: .user))
                    $0.isProcessing = true
                    $0.isThinking = true
                }
                if startsWithTool { talk.upsert(talk.tool("call\(id)", .execute, done: false)) }
                try await pause(300)
                // A brush that goes nowhere, and a pull past the end that springs back.
                let chat = try XCTUnwrap(chat)
                chat.delegate?.scrollViewWillBeginDragging?(chat)
                chat.setContentOffset(CGPoint(x: 0, y: endOffset + CGFloat(pull)), animated: false)
                try await pause(60)
                if pull > 0 { chat.setContentOffset(CGPoint(x: 0, y: endOffset), animated: false) }
                chat.delegate?.scrollViewDidEndDragging?(chat, willDecelerate: false)
                try await pause(60)
                let meter = EndMeter { [weak self] in self?.chat }
                if startsWithTool { talk.upsert(talk.tool("call\(id)", .execute, done: true)) }
                try await pause(200)
                talk.upsert(ChatMessage(id: "a\(id)", text: ChatConversation.markdown, type: .assistant))
                try await pause(400)
                try await meter.checkFollowed()
            }
        }
    }

    // MARK: - The conversation

    private var talk: ChatConversation { ChatConversation(state: state, session: session) }

    private func stream(_ turn: Int, prompt: Bool = true, ends: Bool = true) async throws {
        try await talk.stream(turn, prompt: prompt, ends: ends)
    }

    /// The pace of what arrives, not a wait for the chat.
    private func pause(_ milliseconds: Int) async throws { try await Task.sleep(for: .milliseconds(milliseconds)) }

    /// Typed in the bar's field and sent from it, as a Return of a hardware keyboard sends.
    private func send(_ text: String) async throws {
        let field = try XCTUnwrap(field)
        let count = state.messages(for: session).count
        field.insertText(text)
        try await settled()
        field.onReturn?()
        try await waitUntil("the prompt in the chat") { self.state.messages(for: self.session).count == count + 1 }
        state.updateSession(session) { $0.isProcessing = true; $0.isThinking = true }
        try await settled()
    }

    private func receive(_ part: Int, tool: Bool = false) async throws {
        let before = try XCTUnwrap(chat).contentSize.height
        let text = (0..<3).map { "Part \(part), line \($0), long enough to wrap on a phone's screen" }.joined(separator: "\n\n")
        state.updateSession(session) {
            if tool {
                $0.messages.append(ChatMessage(id: "t\(part)", text: "Bash ls", type: .tool(name: "Bash", success: true)))
            }
            $0.messages.append(ChatMessage(id: "a\(part)", text: text, type: .assistant))
        }
        try await waitUntil("part \(part) laid out") { (self.chat?.contentSize.height ?? 0) > before + 50 }
        try await settled()
    }

    // MARK: - The screen

    /// How far under the top of the bar's field the chat's content ends; negative above it.
    private func endBelowBar() throws -> CGFloat {
        let chat = try XCTUnwrap(chat), field = try XCTUnwrap(field)
        return chat.convert(CGPoint(x: 0, y: chat.contentSize.height), to: nil).y - field.convert(field.bounds, to: nil).minY
    }

    /// The end is above the field and right by it: on the iPad the project bar is between them.
    private func checkFollows(_ what: String, line: UInt = #line) async throws {
        try await settled()
        let end = try endBelowBar()
        XCTAssertLessThanOrEqual(end, 0, "\(what): the last text is under the bar", line: line)
        XCTAssertGreaterThan(end, -80, "\(what): a gap over the bar", line: line)
    }

    /// The boundaries of a finger's drag, without momentum, with `meanwhile` before it leaves.
    private func drag(up distance: CGFloat, meanwhile: () async throws -> Void) async throws {
        let chat = try XCTUnwrap(chat)
        chat.delegate?.scrollViewWillBeginDragging?(chat)
        chat.setContentOffset(CGPoint(x: 0, y: chat.contentOffset.y - distance), animated: false)
        try await settled()
        try await meanwhile()
        chat.delegate?.scrollViewDidEndDragging?(chat, willDecelerate: false)
        try await settled()
    }

    /// The chat's offset at its end, now.
    private var endOffset: CGFloat { chat.map { $0.contentOffset.y + EndMeter.distance($0) } ?? 0 }

    /// A finger that goes to `target`, which may move meanwhile.
    private func scroll(to target: () -> CGFloat, momentum: Bool) async throws {
        let chat = try XCTUnwrap(chat)
        chat.delegate?.scrollViewWillBeginDragging?(chat)
        for step in 1...8 {
            let y = chat.contentOffset.y
            chat.setContentOffset(CGPoint(x: 0, y: y + (target() - y) * CGFloat(step) / 8), animated: false)
            try await pause(25)
        }
        chat.delegate?.scrollViewDidEndDragging?(chat, willDecelerate: momentum)
        guard momentum else { return }
        try await pause(300)
        chat.delegate?.scrollViewDidEndDecelerating?(chat)
    }

    private func keyboard(up: Bool) async throws {
        let field = try XCTUnwrap(field)
        let done = expectation(forNotification: up ? UIResponder.keyboardDidShowNotification : UIResponder.keyboardDidHideNotification,
                               object: nil) { note in
            guard up else { return true }
            let frame = note.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? CGRect ?? .null
            return frame.height > 200
        }
        XCTAssertTrue(up ? field.becomeFirstResponder() : field.resignFirstResponder())
        await fulfillment(of: [done], timeout: 10)
        try await settled()
    }

    /// The chat and the bar have stopped moving.
    private func settled() async throws {
        var last: [CGFloat] = [], still = 0
        try await waitUntil("the chat stops moving") {
            guard let chat = self.chat, let field = self.field else { return false }
            let now = [chat.contentOffset.y, chat.contentSize.height, chat.adjustedContentInset.bottom,
                       field.convert(field.bounds, to: nil).minY]
            still = now == last ? still + 1 : 0
            last = now
            return still >= 5
        }
    }

    private func waitUntil(_ what: String, _ condition: () -> Bool) async throws {
        for _ in 0..<200 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(25))
        }
        XCTFail("timed out: \(what)")
        throw CancellationError()
    }

    private var field: ChatBarTextView.FieldTextView? { views(ChatBarTextView.FieldTextView.self).first }

    /// The innermost scroll view that dismisses the keyboard as it is dragged, but the field.
    private var chat: UIScrollView? {
        views(UIScrollView.self).last { !($0 is UITextView) && $0.keyboardDismissMode != .none }
    }

    private func views<V: UIView>(_ type: V.Type) -> [V] {
        func all(_ view: UIView) -> [V] { ((view as? V).map { [$0] } ?? []) + view.subviews.flatMap(all) }
        return window.map(all) ?? []
    }

    /// The app's window on the demo's open session with `messages`, its chat shown.
    @discardableResult
    private func show(_ messages: [ChatMessage], regular: Bool = false, initial: UUID = DemoContent.Ids.recipes,
                      selected: ((UUID?) -> Void)? = nil) async throws -> HostConnection {
        let app = AppServices()
        Self.kept.append(app)
        let services = app.ios
        state = services.appState
        let mac = PairedMac(id: DemoContent.Ids.mac, name: "Demo", localHost: "127.0.0.1", remoteHost: nil, port: 1,
                            deviceId: UUID(), addedAt: Date())
        _ = services.macRegistry.add(mac)
        addTeardownBlock { @MainActor in services.macRegistry.forget(id: mac.id) }
        DemoContent.fill(state, recipesWorking: false, messages: messages)
        if let selected {
            let changed = state.onActiveSessionChanged
            state.onActiveSessionChanged = { old, new in
                selected(new)
                changed?(old, new)
            }
        }
        state.activeSessionId = initial
        state.observedSession(for: initial).chooseAgentTerminal(false)
        let identity = try ScreenshotDemo.makeCertificateService().identityCreatingIfAbsent(commonName: "KoeCode test", hasPairings: false)
        let host = HostConnection(configuration: .init(primary: EngineTCPEndpoint(host: "127.0.0.1", port: 1),
                                                       identity: EngineDeviceIdentity(identity), trust: .pinned(Data()),
                                                       client: HostConnection.deviceClientInfo()),
                                  appState: state)
        host.showsConnectedForScreenshots = true
        Self.kept.append(host)
        let root = ContentView()
            .environment(host).environment(host.projectData).environment(host.fileExplorers)
            .environment(host.gitDiffs).environment(host.autonomyLog)
            .environment(app.shared).environment(app.shared.ttsService).environment(app.shared.voiceManager)
            .environment(app.shared.chatEventHandler).environment(app.shared.feedbackSounds)
            .environment(app.shared.certificateService).environment(app.shared.macBrowser)
            .environment(CloudSettingsService.shared)
            .environment(services).environment(services.macRegistry).environment(services.pairingFlow)
            .environment(state).environment(services.actionDispatcher)
            .environment(services.liveActivityManager).environment(services.annotationService)
            .environment(services.liveVideoSourceManager).environment(services.network)
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        window = UIWindow(windowScene: scene)
        let controller = UIHostingController(rootView: root)
        if regular {
            // Exercise the iPad toolbar even when the suite runs on the phone simulator.
            controller.traitOverrides.horizontalSizeClass = .regular
            window.frame.size.width = max(834, scene.screen.bounds.width)
        }
        window.rootViewController = controller
        window.makeKeyAndVisible()
        try await waitUntil("the chat is on screen") { self.chat != nil && self.field != nil }
        try await settled()
        return host
    }
}

/// How far the chat is from its end, at every frame.
@MainActor
private final class EndMeter: NSObject {
    private let chat: () -> UIScrollView?
    private weak var scroll: UIScrollView?
    private var link: CADisplayLink?
    private var frames = 0
    private var height: CGFloat?
    private var changes = 0
    private var off: [String] = []

    init(chat: @escaping () -> UIScrollView?) {
        self.chat = chat
        super.init()
        link = CADisplayLink(target: self, selector: #selector(frame))
        link?.add(to: .main, forMode: .common)
    }

    static func distance(_ scroll: UIScrollView) -> CGFloat {
        let end = scroll.contentSize.height + scroll.adjustedContentInset.bottom - scroll.bounds.height
        return max(-scroll.adjustedContentInset.top, end) - scroll.contentOffset.y
    }

    @objc private func frame() {
        if scroll?.window == nil { scroll = chat() }
        guard let scroll else { return }
        frames += 1
        if let height, height != scroll.contentSize.height { changes += 1 }
        height = scroll.contentSize.height
        let distance = Self.distance(scroll)
        if abs(distance) > 1 { off.append("frame \(frames): \(Int(distance)) of \(Int(scroll.contentSize.height))") }
    }

    /// Every frame since the meter started had the chat at its end, and they saw its content change up to
    /// how it is now. How many frames there were is the display's business: a busy simulator skips some.
    func checkFollowed(line: UInt = #line) async throws {
        let before = frames
        for _ in 0..<200 where frames == before { try await Task.sleep(for: .milliseconds(25)) }
        link?.invalidate()
        XCTAssertGreaterThan(frames, before, "the chat is still measured", line: line)
        XCTAssertGreaterThan(changes, 0, "the content changed while measured", line: line)
        XCTAssertTrue(off.isEmpty, "\(off.count) of \(frames) frames off the end, first \(off.first ?? ""), last \(off.last ?? "")", line: line)
    }
}
