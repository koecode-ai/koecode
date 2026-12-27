// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the Mac's Web tab and the iPhone/iPad web preview share about their page: the state the
// toolbar follows, the capped console buffer the agent reads with `webview_console_logs`, the
// main frame's load failure, and the overlay that shows it instead of a blank page. Kept apart
// from `WebViewSupport.swift`, whose types the engine client uses without WebKit or SwiftUI.

import SwiftUI
import WebKit

/// A web preview's page as its views and the device rpcs see it. Each platform keeps its own
/// holder (`MacWebPage`, `WebViewState`); the extension below fills it the same way on both.
@MainActor
protocol WebPageLoadState: AnyObject {
    var isLoading: Bool { get set }
    var estimatedProgress: Double { get set }
    var canGoBack: Bool { get set }
    var canGoForward: Bool { get set }
    var pageTitle: String? { get set }
    var currentURL: URL? { get set }
    /// The last failure of the main frame's load; cleared when a new load starts.
    var lastLoadError: String? { get set }
    var consoleLogs: [ConsoleLogEntry] { get set }
}

extension WebPageLoadState {
    /// Follows the web view's navigation state. The caller keeps the observations while the
    /// page lives.
    func observe(_ webView: WKWebView) -> [NSKeyValueObservation] {
        // KVO calls back outside the main actor's knowledge; the hop carries a weak reference
        // that is itself main-actor bound, so the page is never kept alive by its web view.
        let page = WeakPage(self)
        return [
            webView.observe(\.isLoading) { view, _ in
                Task { @MainActor in page.value?.isLoading = view.isLoading }
            },
            webView.observe(\.estimatedProgress) { view, _ in
                Task { @MainActor in page.value?.estimatedProgress = view.estimatedProgress }
            },
            webView.observe(\.canGoBack) { view, _ in
                Task { @MainActor in page.value?.canGoBack = view.canGoBack }
            },
            webView.observe(\.canGoForward) { view, _ in
                Task { @MainActor in page.value?.canGoForward = view.canGoForward }
            },
            webView.observe(\.title) { view, _ in
                Task { @MainActor in page.value?.pageTitle = view.title }
            },
            webView.observe(\.url) { view, _ in
                Task { @MainActor in page.value?.currentURL = view.url }
            },
        ]
    }

    /// Adds an entry, dropping the oldest past the cap so a noisy page cannot grow it forever.
    func appendConsole(_ entry: ConsoleLogEntry) {
        consoleLogs.append(entry)
        let overflow = consoleLogs.count - WebViewInterceptorScripts.maxConsoleEntries
        if overflow > 0 { consoleLogs.removeFirst(overflow) }
    }

    /// Takes a message from the injected console script; anything else is ignored.
    func receiveConsoleMessage(_ message: WKScriptMessage) {
        guard message.name == WebViewInterceptorScripts.consoleHandlerName,
              let body = message.body as? [String: Any],
              let level = body["level"] as? String,
              let text = body["message"] as? String else { return }
        appendConsole(ConsoleLogEntry(level: level, message: text,
                                      url: message.frameInfo.request.url?.absoluteString ?? "",
                                      timestamp: Date()))
    }

    func loadStarted() { lastLoadError = nil }

    /// Shown over the page and logged in its console, so the agent sees it too even when the
    /// page never ran any script. A cancelled load (the user or a new load stopped it) is not
    /// a failure.
    /// Returns whether the remote preview should also treat this as a failure.
    @discardableResult
    func recordLoadFailure(_ error: Error, webView: WKWebView) -> Bool {
        let nsError = error as NSError
        // WebKitErrors.h (102) and WebKitErrorsPrivate.h (204): policy changes interrupt
        // navigation and the built-in media player takes over a committed load. Neither leaves a broken page.
        switch (nsError.domain, nsError.code) {
        case (NSURLErrorDomain, NSURLErrorCancelled), ("WebKitErrorDomain", 102), ("WebKitErrorDomain", 204):
            return false
        default:
            break
        }
        lastLoadError = nsError.localizedDescription
        appendConsole(ConsoleLogEntry(
            level: "error",
            message: "Navigation failed: \(nsError.localizedDescription) [\(nsError.domain) \(nsError.code)]",
            url: (nsError.userInfo[NSURLErrorFailingURLErrorKey] as? URL)?.absoluteString ?? webView.url?.absoluteString ?? "",
            timestamp: Date()))
        return true
    }
}

@MainActor
private final class WeakPage<Page: AnyObject> {
    weak var value: Page?
    init(_ value: Page) { self.value = value }
}

/// Replaces the blank page when the main frame fails to load.
struct WebLoadErrorOverlay: View {
    let state: any WebPageLoadState
    var retry: (() -> Void)? = nil

    var body: some View {
        if let message = state.lastLoadError, !state.isLoading {
            VStack(spacing: 8) {
                Image(systemName: "wifi.exclamationmark")
                    .font(.largeTitle)
                    .foregroundStyle(.secondary)
                Text(L10n.webviewLoadFailed)
                    .font(.headline)
                Text(message)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                if let retry { Button(L10n.retry, action: retry) }
            }
            .padding(24)
            .frame(maxWidth: 340)
            .background(RoundedRectangle(cornerRadius: 14).fill(.regularMaterial))
        }
    }
}
