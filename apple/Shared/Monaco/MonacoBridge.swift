// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Plumbing shared between the normal editor (MonacoEditorView) and the diff
// editor (MonacoDiffView). Keeps in one place the creation of the WKWebView,
// loading the local HTML page, escaping strings to inject them into JavaScript,
// and the catalogue of message channels the JavaScript code uses to talk to
// the native code.
//
// The design is meant to work the same on macOS and on iPad. The few
// platform differences (the web view's transparent background, iPadOS's
// `MonacoWebView` for the trackpad and the hardware keyboard) are resolved
// here with `#if os(macOS)` so callers don't have to duplicate that condition.

import Foundation
import WebKit
import os

public enum MonacoBridge {

    /// Message channels Monaco's page uses to talk to Swift. To receive them, register a
    /// `WKScriptMessageHandler` for these names.
    public enum Message: String, CaseIterable {
        case ready = "monacoReady"
        case save = "monacoSave"
        case modified = "monacoModified"
    }

    /// What a `modified` or `save` message says: the editor's whole text, and which one it was made on.
    static func text(in message: WKScriptMessage, _ kind: Message) -> (text: String, revision: Int)? {
        guard message.name == kind.rawValue, let body = message.body as? [String: Any],
              let text = body["text"] as? String, let revision = body["revision"] as? Int else { return nil }
        return (text, revision)
    }

    /// Creates a `WKWebView` as Monaco needs it: transparent background, inspectable, and with `delegate`
    /// as both its navigation delegate and the handler of every message channel.
    public static func makeWebView<D: WKScriptMessageHandler & WKNavigationDelegate>(
        delegate: D
    ) -> WKWebView {
        let wkConfig = WKWebViewConfiguration()
        #if os(macOS)
        // KVC key that exists only on macOS; on iOS it throws NSUndefinedKeyException.
        wkConfig.preferences.setValue(true, forKey: "developerExtrasEnabled")
        #endif

        let contentController = wkConfig.userContentController
        for message in Message.allCases {
            contentController.add(delegate, name: message.rawValue)
        }

        #if os(macOS)
        let webView = WKWebView(frame: .zero, configuration: wkConfig)
        #else
        // A trackpad's click gives it the keyboard; Monaco's keyboard button
        // only without a hardware keyboard (MonacoWebView).
        let webView = MonacoWebView(frame: .zero, configuration: wkConfig)
        #endif
        webView.isInspectable = true
        #if os(macOS)
        // Keeps the web view from painting its own white background over the app's dark theme.
        webView.setValue(false, forKey: "drawsBackground")
        #else
        webView.isOpaque = false
        webView.backgroundColor = .clear
        // Monaco scrolls its own content, so the page never moves: it fills
        // the view and hides its overflow. The scroll view stays enabled all
        // the same, because on iPadOS a trackpad's or mouse's scroll reaches
        // the page as `wheel` events through it; with scrolling disabled the
        // editor ignores them. Without bounces the page itself stays still.
        webView.scrollView.bounces = false
        webView.scrollView.contentInsetAdjustmentBehavior = .never
        #endif
        webView.navigationDelegate = delegate
        return webView
    }

    /// Loads an HTML page bundled with the app. Read access covers its folder, so Monaco can bring its
    /// own resources (loader, workers, themes).
    public static func loadBundledHTML(_ name: String, into webView: WKWebView) {
        guard let htmlURL = Bundle.main.url(forResource: name, withExtension: "html") else {
            Logger.ui.error("\(name, privacy: .public).html not found in bundle")
            return
        }
        webView.loadFileURL(htmlURL, allowingReadAccessTo: htmlURL.deletingLastPathComponent())
    }

    /// Escapes a string to put it inside a JavaScript template literal (between backticks): the
    /// backslash, the backtick and the dollar sign, which starts an interpolation.
    public static func escapeForJS(_ string: String) -> String {
        string
            .replacingOccurrences(of: "\\", with: "\\\\")
            .replacingOccurrences(of: "`", with: "\\`")
            .replacingOccurrences(of: "$", with: "\\$")
    }
}
