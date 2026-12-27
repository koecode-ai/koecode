// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import GameController
import UIKit
import WebKit
import XCTest
@testable import iOS

/// The editor's web view on iPadOS, with a trackpad, a mouse or a hardware
/// keyboard. A trackpad's or mouse's scroll reaches Monaco as `wheel` events
/// only through the web view's scroll view, so that scroll view must stay
/// enabled; the page itself must not bounce.
@MainActor
final class MonacoBridgeTests: XCTestCase {
    private final class Delegate: NSObject, WKScriptMessageHandler, WKNavigationDelegate {
        var onReady: (() -> Void)?

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            webView.evaluateJavaScript("initEditor({language: 'swift', readOnly: false});", completionHandler: nil)
        }

        func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
            if message.name == MonacoBridge.Message.ready.rawValue { onReady?() }
        }
    }

    func testScrollViewTakesPointerScrolls() {
        let webView = MonacoBridge.makeWebView(delegate: Delegate())
        XCTAssertTrue(webView.scrollView.isScrollEnabled, "a disabled scroll view drops the trackpad's scrolls")
        XCTAssertFalse(webView.scrollView.bounces)
        XCTAssertEqual(webView.scrollView.contentInsetAdjustmentBehavior, .never)
    }

    /// The keys of a hardware keyboard go to the first responder. A
    /// trackpad's or a mouse's click on the page reaches it as mouse events,
    /// which do not make the web view first responder when Monaco's textarea
    /// already has the page's focus: the press itself does.
    func testPointerPressTakesTheKeyboard() throws {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 800, height: 600))
        let field = UITextField(frame: CGRect(x: 0, y: 0, width: 200, height: 40))
        let webView = try XCTUnwrap(MonacoBridge.makeWebView(delegate: Delegate()) as? MonacoWebView)
        webView.frame = CGRect(x: 0, y: 100, width: 800, height: 500)
        window.addSubview(field)
        window.addSubview(webView)
        window.makeKeyAndVisible()
        defer { window.isHidden = true }

        XCTAssertTrue(field.becomeFirstResponder(), "another view holds the keyboard, as the terminal does")
        XCTAssertFalse(webView.holdsFirstResponder)

        let press = webView.pointerPress
        XCTAssertEqual(press.allowedTouchTypes, [NSNumber(value: UITouch.TouchType.indirectPointer.rawValue)],
                       "a finger's tap is WebKit's own: only the pointer's press is ours")
        XCTAssertFalse(press.cancelsTouchesInView, "the press goes on to the page")
        XCTAssertFalse(press.delaysTouchesBegan)

        webView.takeKeyboardFocus()
        XCTAssertTrue(webView.holdsFirstResponder)
        XCTAssertFalse(field.isFirstResponder)
    }

    func testPanelKeyboardGoesToTheEditorAndPreviewOnce() {
        let keyboard = HardwareKeyboard.shared
        let connected = keyboard.isConnected
        defer { keyboard.center.post(name: connected ? .GCKeyboardDidConnect : .GCKeyboardDidDisconnect, object: nil) }
        keyboard.center.post(name: .GCKeyboardDidConnect, object: nil)
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 800, height: 600))
        let field = UITextField(frame: window.bounds)
        window.addSubview(field)
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        let editor = MonacoWebView(frame: window.bounds, configuration: WKWebViewConfiguration())
        let preview = PreviewWebView(frame: window.bounds, configuration: WKWebViewConfiguration())
        let files = PanelKeyboardRequest(session: UUID(), tab: .files, source: .user)
        let page = PanelKeyboardRequest(session: files.session, tab: .web, source: .user)
        XCTAssertTrue(field.becomeFirstResponder())
        editor.receive(files)
        window.addSubview(editor)
        XCTAssertTrue(editor.holdsFirstResponder)
        window.addSubview(preview)
        preview.receive(page)
        XCTAssertFalse(editor.holdsFirstResponder)
        XCTAssertTrue(field.becomeFirstResponder())
        preview.receive(page)
        editor.receive(files)
        XCTAssertTrue(field.isFirstResponder)
    }

    /// The file list's row must not keep the focus system's focus while the
    /// user types in the editor: the editor is a focus item, in a focus group
    /// of its own (the arrows have nowhere else to take the focus in it), and
    /// with no highlight around the whole editor.
    func testEditorIsAFocusItemOfItsOwn() {
        let one = MonacoWebView(frame: .zero, configuration: WKWebViewConfiguration())
        let other = MonacoWebView(frame: .zero, configuration: WKWebViewConfiguration())
        XCTAssertTrue(one.canBecomeFocused)
        XCTAssertNil(one.focusEffect)
        XCTAssertNotNil(one.focusGroupIdentifier)
        XCTAssertNotEqual(one.focusGroupIdentifier, other.focusGroupIdentifier,
                          "the file viewer and the Git diff are two groups")
    }

    /// Monaco's keyboard button, for the on-screen keyboard, goes while a
    /// hardware keyboard is connected and comes back when it goes, on the
    /// page shown and on the next one.
    func testHardwareKeyboardMarksThePage() {
        let center = NotificationCenter()
        let keyboard = HardwareKeyboard(center: center, isConnected: false)
        let webView = MonacoWebView(frame: .zero, configuration: WKWebViewConfiguration(), keyboard: keyboard,
                                    isPhone: false)
        let marks = { webView.configuration.userContentController.userScripts.map(\.source) }
        let className = MonacoWebView.noKeyboardButtonClass

        XCTAssertEqual(marks(), ["document.documentElement.classList.toggle('\(className)', false);"])
        center.post(name: .GCKeyboardDidConnect, object: nil)
        XCTAssertEqual(marks(), ["document.documentElement.classList.toggle('\(className)', true);"])
        center.post(name: .GCKeyboardDidDisconnect, object: nil)
        XCTAssertEqual(marks(), ["document.documentElement.classList.toggle('\(className)', false);"])
    }

    /// On the iPhone the button never shows: a tap on the code brings up the keyboard.
    func testPhoneMarksThePageWithoutAHardwareKeyboard() {
        let center = NotificationCenter()
        let keyboard = HardwareKeyboard(center: center, isConnected: false)
        let webView = MonacoWebView(frame: .zero, configuration: WKWebViewConfiguration(), keyboard: keyboard,
                                    isPhone: true)
        let marks = { webView.configuration.userContentController.userScripts.map(\.source) }
        let className = MonacoWebView.noKeyboardButtonClass

        XCTAssertEqual(marks(), ["document.documentElement.classList.toggle('\(className)', true);"])
        center.post(name: .GCKeyboardDidConnect, object: nil)
        center.post(name: .GCKeyboardDidDisconnect, object: nil)
        XCTAssertEqual(marks(), ["document.documentElement.classList.toggle('\(className)', true);"])
    }

    /// The editable editor, loaded from the bundle: Monaco draws its keyboard
    /// button on iOS, hidden while a hardware keyboard is connected and shown
    /// again when it goes.
    func testKeyboardButtonFollowsTheHardwareKeyboard() async throws {
        let center = NotificationCenter()
        let keyboard = HardwareKeyboard(center: center, isConnected: true)
        let delegate = Delegate()
        let configuration = WKWebViewConfiguration()
        for message in MonacoBridge.Message.allCases {
            configuration.userContentController.add(delegate, name: message.rawValue)
        }
        let webView = MonacoWebView(frame: CGRect(x: 0, y: 0, width: 800, height: 600),
                                    configuration: configuration, keyboard: keyboard, isPhone: false)
        // In a window, as in the app: a web view outside one may have its page suspended.
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 800, height: 600))
        window.addSubview(webView)
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        webView.navigationDelegate = delegate
        let ready = expectation(description: "monacoReady")
        delegate.onReady = { ready.fulfill() }
        MonacoBridge.loadBundledHTML("monaco-editor", into: webView)
        await fulfillment(of: [ready], timeout: 30)

        let display = "getComputedStyle(document.querySelector('.iPadShowKeyboard')).display"
        let connected = await Self.value(of: display, in: webView) { $0 == "none" }
        XCTAssertEqual(connected, "none", "a hardware keyboard: no touch button")

        center.post(name: .GCKeyboardDidDisconnect, object: nil)
        let touchOnly = await Self.value(of: display, in: webView) { $0 != nil && $0 != "none" }
        XCTAssertNotNil(touchOnly)
        XCTAssertNotEqual(touchOnly, "none", "the touch screen alone: the button is back")
        withExtendedLifetime((delegate, webView, window)) {}
    }

    /// The script's string value once `expected` holds it, or the last value within 10 s. Monaco
    /// may draw its keyboard button a moment after it says it is ready (until then the script
    /// throws, as `getComputedStyle` gets no element), and the page takes the class the web view
    /// sets on a change through its own `evaluateJavaScript`: one read is not the answer. The
    /// completion handler turns a failed read into nil instead of throwing.
    private static func value(of script: String, in webView: WKWebView,
                              until expected: (String?) -> Bool) async -> String? {
        let deadline = Date().addingTimeInterval(10)
        var last: String?
        repeat {
            last = await withCheckedContinuation { continuation in
                webView.evaluateJavaScript(script) { result, _ in continuation.resume(returning: result as? String) }
            }
            if expected(last) { return last }
            try? await Task.sleep(for: .milliseconds(100))
        } while Date() < deadline
        return last
    }

    /// Both pages hide the button under the class the web view sets.
    func testPagesHideTheKeyboardButtonUnderTheClass() throws {
        for page in ["monaco-editor", "monaco-diff"] {
            let url = try XCTUnwrap(Bundle.main.url(forResource: page, withExtension: "html"))
            let html = try String(contentsOf: url, encoding: .utf8)
            XCTAssertTrue(html.contains(".\(MonacoWebView.noKeyboardButtonClass) .monaco-editor .iPadShowKeyboard"), page)
        }
    }
}
