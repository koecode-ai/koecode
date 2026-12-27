// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The session's Web tab on the Mac: the pages an agent opens with `open_webview` when no
// iPhone/iPad is active. The page lives in `MacWebPages`, not in the view, so switching tabs
// keeps it loaded and `webview_navigate`, `webview_screenshot` and `webview_console_logs`
// (through `HostDeviceRPCs`, as on iOS) work while the tab is not on screen. A remote engine's
// session has its Web tab too: its page goes through that engine's loopback proxy
// (`MacWebPageTunnel`).

import AppKit
import SwiftUI
import WebKit

// MARK: - Page

/// One session's page: its `WKWebView`, the state the toolbar shows and the console buffer.
@MainActor
@Observable
final class MacWebPage: HostWebView, WebPageLoadState {
    // Set only by the shared `WebPageLoadState` extension, from the web view's events.
    var isLoading = false
    var estimatedProgress: Double = 0
    var canGoBack = false
    var canGoForward = false
    var pageTitle: String?
    var currentURL: URL?
    var lastLoadError: String?
    /// The URL last asked for (by the agent or another device), to tell a new request apart
    /// from the page's own navigation.
    private(set) var requestedURL: URL

    @ObservationIgnored var consoleLogs: [ConsoleLogEntry] = []
    @ObservationIgnored let webView: WKWebView
    /// A remote engine's page: its own store, through the proxy with its credential. Nil for
    /// the local engine's pages, which load with the default store, as they always have.
    @ObservationIgnored let tunnel: MacWebPageTunnel?
    @ObservationIgnored private let delegate = MacWebPageDelegate()
    @ObservationIgnored private var observations: [NSKeyValueObservation] = []
    /// A remote page's error page, from its main frame and its tunnels' refusals.
    private var remoteError = RemotePageError()

    /// The page of the engine's computer that cannot load, shown instead of the web view.
    var previewError: LoopbackPreviewError? { remoteError.error }

    init(url: URL, tunnel: MacWebPageTunnel? = nil) {
        requestedURL = url
        self.tunnel = tunnel
        let config = WKWebViewConfiguration()
        // Set before the first load: the alias must never load in a store without its proxy
        // (macOS resolves `*.localhost` to this Mac's own loopback).
        if let tunnel { config.websiteDataStore = tunnel.page.dataStore }
        let content = WKUserContentController()
        content.addUserScript(WKUserScript(source: WebViewInterceptorScripts.console,
                                           injectionTime: .atDocumentStart, forMainFrameOnly: false))
        content.add(delegate, name: WebViewInterceptorScripts.consoleHandlerName)
        config.userContentController = content
        // A frame from the start: a page captured before the tab was ever shown still has a
        // size to render at.
        webView = WKWebView(frame: NSRect(x: 0, y: 0, width: 1280, height: 800), configuration: config)
        webView.isInspectable = true
        webView.allowsBackForwardNavigationGestures = true
        webView.navigationDelegate = delegate
        delegate.page = self
        observations = observe(webView)
        webView.load(URLRequest(url: url))
    }

    /// Loads a URL asked for from outside the page (the agent, another device).
    func open(_ url: URL) {
        requestedURL = url
        webView.load(URLRequest(url: url))
    }

    /// Stops the page and breaks the content controller's hold on the delegate. A remote
    /// page's tunnels and credential go with it.
    func tearDown() {
        webView.stopLoading()
        webView.configuration.userContentController.removeScriptMessageHandler(
            forName: WebViewInterceptorScripts.consoleHandlerName)
        observations = []
        if let tunnel { tunnel.preview.closePage(tunnel.page.id) }
    }

    // MARK: Remote engine

    /// The URL the bar shows: the agent's `localhost` for a page on its engine's alias.
    var shownURL: URL {
        let url = currentURL ?? requestedURL
        guard let tunnel else { return url }
        return RemotePreviewURL.shown(url, engineID: tunnel.page.engineID)
    }

    /// The page goes through its engine's tunnel now: the system browser could not load it.
    var isTunnelled: Bool {
        guard let tunnel else { return false }
        return RemotePreviewURL.isAlias(currentURL ?? requestedURL, engineID: tunnel.page.engineID)
    }

    /// What the main frame does with a navigation. A local page loads everything as it is; a
    /// remote page loads the engine's loopback only under its alias, whatever sent it there.
    /// An engine without `localhost_tunnel` and `https` of loopback show their error page
    /// instead of loading.
    fileprivate func mainFramePolicy(for url: URL) -> WKNavigationActionPolicy {
        guard let tunnel else { return .allow }
        switch RemotePreviewURL.mainFrame(url, engineID: tunnel.page.engineID) {
        case .allow(let tunnels):
            if tunnels, !tunnel.preview.offersTunnel(tunnel.page.engine) {
                remoteError.refused(url, .engineNeedsUpdate)
                return .cancel
            }
            remoteError.navigating(to: url, onAlias: tunnels)
            return .allow
        case .redirect(let alias):
            // Loaded after this navigation is cancelled, as a new one that comes back here.
            DispatchQueue.main.async { [weak self] in
                MainActor.assumeIsolated { self?.redirect(to: alias, from: url) }
            }
            return .cancel
        case .refuse(.httpsLoopback):
            remoteError.refused(url, .httpsLoopback)
            return .cancel
        case .refuse:
            return .cancel
        }
    }

    /// The proxy refused one of this page's tunnels (`MacRemotePreview.onRefusal`).
    func tunnelRefused(_ refusal: MacLoopbackProxy.Refusal) {
        remoteError.tunnelRefused(refusal)
    }

    /// The agent's request keeps its alias form, so a repeated `open` of it is not a new one.
    private func redirect(to alias: URL, from url: URL) {
        if requestedURL == url { requestedURL = alias }
        webView.load(URLRequest(url: alias))
    }

    fileprivate func mainFrameCommitted() {
        guard tunnel != nil else { return }
        remoteError.committed()
    }

    /// A navigation that did not commit leaves the page that was there.
    fileprivate func mainFrameNavigationFailed() {
        guard tunnel != nil else { return }
        remoteError.mainFrameFailed()
    }

    // MARK: HostWebView

    func load(_ url: URL) -> Bool {
        open(url)
        return true
    }

    func goBack() -> Bool { webView.goBack() != nil }
    func goForward() -> Bool { webView.goForward() != nil }

    /// On an error page, the URL that did not load is loaded again: the web view may have none.
    func reload() -> Bool {
        if let url = remoteError.retryURL {
            webView.load(URLRequest(url: url))
        } else {
            webView.reload()
        }
        return true
    }

    func snapshot() async -> HostWebViewSnapshot {
        guard webView.url != nil else { return .notReady }
        let image: NSImage? = await withCheckedContinuation { continuation in
            webView.takeSnapshot(with: nil) { image, _ in continuation.resume(returning: image) }
        }
        guard let cgImage = image?.cgImage(forProposedRect: nil, context: nil, hints: nil) else { return .failed }
        return .captured(cgImage)
    }
}

/// The navigation delegate and console handler. Separate from the page, weakly linked, so
/// the content controller (which retains its handlers) does not keep the page alive.
@MainActor
private final class MacWebPageDelegate: NSObject, WKNavigationDelegate, WKScriptMessageHandler {
    weak var page: MacWebPage?

    func userContentController(_ userContentController: WKUserContentController,
                               didReceive message: WKScriptMessage) {
        page?.receiveConsoleMessage(message)
    }

    /// Each navigation of the main frame, a server's redirect included, before it loads.
    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction) async
        -> WKNavigationActionPolicy {
        guard navigationAction.targetFrame?.isMainFrame == true, let url = navigationAction.request.url,
              let page else { return .allow }
        return page.mainFramePolicy(for: url)
    }

    func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) {
        page?.loadStarted()
    }

    func webView(_ webView: WKWebView, didCommit navigation: WKNavigation!) {
        page?.mainFrameCommitted()
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!,
                 withError error: Error) {
        if let page, page.recordLoadFailure(error, webView: webView) {
            page.mainFrameNavigationFailed()
        }
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        page?.recordLoadFailure(error, webView: webView)
    }
}

// MARK: - Pages

/// The pages open on this Mac, one per session. A session shows its Web tab while it has one.
@MainActor
@Observable
final class MacWebPages {
    private var pages: [UUID: MacWebPage] = [:]

    func page(for sessionId: UUID) -> MacWebPage? { pages[sessionId] }

    /// Opens `url` in the session's page, creating it the first time (through `tunnel` for a
    /// remote engine's session).
    @discardableResult
    func show(_ url: URL, for sessionId: UUID, tunnel: MacWebPageTunnel? = nil) -> MacWebPage {
        if let page = pages[sessionId] {
            page.open(url)
            return page
        }
        let page = MacWebPage(url: url, tunnel: tunnel)
        pages[sessionId] = page
        return page
    }

    func close(_ sessionId: UUID) {
        pages.removeValue(forKey: sessionId)?.tearDown()
    }

    /// The remote page whose proxy client (and store) is `id`.
    func page(ofTunnel id: UUID) -> MacWebPage? {
        pages.values.first { $0.tunnel?.page.id == id }
    }

    /// Closes every page of a remote engine (it was forgotten or left the registry).
    func closeAll(ofEngine engine: UUID) {
        for (id, page) in pages where page.tunnel?.page.engine == engine { close(id) }
    }
}

/// The device rpcs on the Mac that open one of the session's tabs: the pages in Web and, for a
/// remote engine's session, the files in Files (`MacEngineDeviceSinks` has the local engine's).
/// Clipboard and notifications go through `MacDeviceActions`, never through here.
@MainActor
final class MacWebSinks: HostDeviceSinks {
    let pages: MacWebPages
    /// A remote engine's: the tunnel a session's new page goes through (`MacRemoteWebPages`).
    /// With it, no page is made without one. Nil for the local engine's pages.
    private let tunnel: (@MainActor (UUID) -> MacWebPageTunnel?)?
    /// The session's page was opened or navigated by the agent: show it. Its last
    /// argument is where the agent asked to show it (`presentation`).
    private let didPresent: @MainActor (UUID, URL, String?, String?) -> Void

    /// The session's folder on its engine's computer.
    private let folder: @MainActor (UUID) -> URL?

    init(pages: MacWebPages, tunnel: (@MainActor (UUID) -> MacWebPageTunnel?)? = nil,
         folder: @escaping @MainActor (UUID) -> URL? = { _ in nil },
         didPresent: @escaping @MainActor (UUID, URL, String?, String?) -> Void) {
        self.pages = pages
        self.tunnel = tunnel
        self.folder = folder
        self.didPresent = didPresent
    }

    func copyToClipboard(_ text: String) {}

    func presentWebView(sessionId: UUID, url: URL, agentURL: URL, title: String?, presentation: String?) {
        if let page = pages.page(for: sessionId) {
            if page.requestedURL != url { page.open(url) }
        } else if let tunnel {
            // A remote page without its proxy would load the alias on this Mac's loopback.
            guard let pageTunnel = tunnel(sessionId) else { return }
            pages.show(url, for: sessionId, tunnel: pageTunnel)
        } else {
            pages.show(url, for: sessionId)
        }
        didPresent(sessionId, url, title, presentation)
    }

    func webView(for sessionId: UUID) -> HostWebView? {
        pages.page(for: sessionId)
    }

    func sessionFolder(_ sessionId: UUID) -> URL? { folder(sessionId) }

    /// The window brings the session's Files on screen when it hears the request (`ContentView`).
    func openInFiles(_ request: OpenFileRequest) { OpenInFilesAction.publish(request) }

    func editorSnapshot(sessionId: UUID) async -> EditorSnapshot? {
        await EditorStateRegistry.shared.editorSnapshot(sessionId: sessionId)
    }
}

// MARK: - View

/// The Web tab: back, forward, the host, reload or stop and open in the browser, over the
/// session's page. Closing it is the title's island's («Cerrar la página», `SessionIslands`). A page through a remote engine's tunnel shows the agent's host and
/// port, not its alias, and is not offered to the browser, which could not reach it.
struct MacWebPreviewView: View {
    let page: MacWebPage
    @State private var pageBackground: NSColor?

    @Environment(\.openURL) private var openURL

    var body: some View {
        VStack(spacing: 0) {
            toolbar
            Divider()
            MacWebViewHost(webView: page.webView)
                .panelSurface(Color(nsColor: pageBackground ?? page.webView.underPageBackgroundColor))
                .onReceive(page.webView.publisher(for: \.underPageBackgroundColor)) { pageBackground = $0 }
                .overlay {
                    if let error = page.previewError {
                        LoopbackPreviewErrorPage(error: error)
                    } else {
                        WebLoadErrorOverlay(state: page)
                    }
                }
        }
    }

    private var toolbar: some View {
        HStack(spacing: 10) {
            Button { _ = page.goBack() } label: { Image(systemName: "chevron.left") }
                .disabled(!page.canGoBack)
                .help(L10n.webBack)
            Button { _ = page.goForward() } label: { Image(systemName: "chevron.right") }
                .disabled(!page.canGoForward)
                .help(L10n.webForward)

            HStack(spacing: 6) {
                if page.shownURL.scheme == "https" {
                    Image(systemName: "lock.fill")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
                Text(host)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .frame(maxWidth: .infinity)
                    .help(page.shownURL.absoluteString)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 4)
            .background(RoundedRectangle(cornerRadius: 6).fill(Color(nsColor: .controlBackgroundColor)))

            Button {
                if page.isLoading { page.webView.stopLoading() } else { _ = page.reload() }
            } label: {
                Image(systemName: page.isLoading ? "xmark" : "arrow.clockwise")
            }
            .help(page.isLoading ? L10n.webStop : L10n.webReload)

            if !page.isTunnelled {
                Button { openURL(page.currentURL ?? page.requestedURL) } label: {
                    Image(systemName: "safari")
                }
                .help(L10n.webOpenInBrowser)
            }

        }
        .buttonStyle(.borderless)
        .padding(.horizontal, 12)
        .frame(height: 36)
        .overlay(alignment: .bottom) {
            if page.isLoading {
                ProgressView(value: page.estimatedProgress)
                    .progressViewStyle(.linear)
                    .scaleEffect(x: 1, y: 0.5, anchor: .center)
            }
        }
    }

    private var host: String {
        let url = page.shownURL
        guard let host = url.host else { return url.absoluteString }
        return url.port.map { "\(host):\($0)" } ?? host
    }
}

/// Hosts the page's own `WKWebView`: the view is the page's, so it moves between panels
/// without reloading. A panel that moves in the tree gets a new host while the old one is still
/// being taken down: the web view goes to the host that is made or that reaches the window, and
/// an update never takes it back for a host that is leaving.
private struct MacWebViewHost: NSViewRepresentable {
    let webView: WKWebView

    func makeNSView(context: Context) -> WebViewContainer {
        let container = WebViewContainer()
        container.show(webView)
        return container
    }

    func updateNSView(_ container: WebViewContainer, context: Context) {
        // Another page (another session's) in the same host.
        if container.hosted !== webView { container.show(webView) }
    }
}

/// `MacWebViewHost`'s view: the page's web view while it is the one shown here.
private final class WebViewContainer: NSView {
    private(set) weak var hosted: WKWebView?

    func show(_ webView: WKWebView) {
        if let hosted, hosted !== webView, hosted.superview === self { hosted.removeFromSuperview() }
        hosted = webView
        attach()
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        if window != nil { attach() }
    }

    private func attach() {
        guard let webView = hosted, webView.superview !== self else { return }
        webView.removeFromSuperview()
        webView.translatesAutoresizingMaskIntoConstraints = false
        addSubview(webView)
        NSLayoutConstraint.activate([
            webView.leadingAnchor.constraint(equalTo: leadingAnchor),
            webView.trailingAnchor.constraint(equalTo: trailingAnchor),
            webView.topAnchor.constraint(equalTo: topAnchor),
            webView.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])
    }
}
