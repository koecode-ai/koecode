// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The web preview of the URLs the agent opens (`open_webview`): a pushed screen on the iPhone,
// an inline view on the iPad.

import Combine
import SwiftUI
import WebKit

/// Keep the document, its history and its delegate together when the panel leaves the screen.
@MainActor
final class SessionWebPreview {
    weak var engine: HostConnection?
    let state = WebViewState()
    let coordinator: WebViewRepresentable.Coordinator
    var view: WKWebView?

    init(engine: HostConnection) {
        self.engine = engine
        coordinator = .init(state: state, engine: engine)
    }
}

extension ObservedSession {
    func preview(on engine: HostConnection) -> SessionWebPreview {
        if let webPreview, webPreview.engine === engine { return webPreview }
        let preview = SessionWebPreview(engine: engine)
        webPreview = preview
        return preview
    }
}

struct WebPreviewScreen: View {
    let url: URL
    /// The session the web view belongs to: its WebViewState registers in WebViewRegistry under it,
    /// and without that the engine's RPCs (screenshot, console, navigate) do not find the view.
    var sessionId: UUID?
    /// The engine whose page this is: its port mirror serves the page's localhost, and its
    /// website data is the preview's.
    let engine: HostConnection

    @Environment(AnnotationService.self) private var annotationService
    var preview: SessionWebPreview?
    @State private var standalone = WebViewState()
    private var webState: WebViewState { preview?.state ?? standalone }

    var body: some View {
        // No title nor bars of its own: the page takes the whole screen, under the back button
        // (or the sheet's «Close»), and the address floats over it (`WebPreviewAddressBar`).
        AdaptiveScreen("") {
            GeometryReader { proxy in
                WebViewRepresentable(url: url, state: webState, preview: preview, engine: engine,
                                     obscuredBottom: Self.obscuredBottom(safeArea: proxy.safeAreaInsets),
                                     fillsScreen: true)
                    .ignoresSafeArea()
            }
                .overlay { WebLoadErrorOverlay(state: webState, retry: { webState.reload?() }) }
                .overlay {
                    LoopbackPreviewOverlay(gate: webState.loopbackGate, engineConnected: engine.tunnelsUsable, retry: { webState.reload?() })
                        .ignoresSafeArea()
                }
                .overlay(alignment: .bottom) {
                    WebPreviewAddressBar(state: webState, page: shownPage) {
                        webState.takeSnapshot? { image in
                            if let image { annotationService.open(snapshot: image) }
                        }
                    }
                    .padding(.horizontal, 16)
                    .padding(.bottom, Self.addressBarBottomPadding)
                }
                .toolbarBackgroundVisibility(.hidden, for: .navigationBar)
                .fullScreenCover(isPresented: Binding(
                    get: { annotationService.isPresented },
                    set: { if !$0 { annotationService.dismiss() } }
                )) {
                    WebAnnotationView()
                }
                .onAppear {
                    if let sessionId {
                        WebViewRegistry.shared.register(sessionId: sessionId, state: webState)
                    }
                }
                .onDisappear {
                    if let sessionId {
                        WebViewRegistry.shared.unregister(sessionId: sessionId, state: webState)
                    }
                }
                .modifier(LoopbackMirrorPresence(engine: engine, state: webState))
                #if DEBUG
                .modifier(ScreenshotAnnotationOpener(state: webState))
                #endif
        }
    }

    static let addressBarBottomPadding: CGFloat = 4

    /// What the address bar and the home indicator cover of the page's bottom: the page ends
    /// above them and scrolls under them (`PreviewWebView`).
    static func obscuredBottom(safeArea: EdgeInsets) -> CGFloat {
        safeArea.bottom + addressBarBottomPadding + WebPreviewAddressBar.height + 8
    }

    /// The page the address shows: the one held for the mirror, else the web view's (it follows a
    /// single-page app's routes), else the one asked for. Never the empty document of an unload.
    private var shownPage: URL {
        if let held = webState.loopbackGate.pending { return held }
        if let current = webState.currentURL, !LoopbackPreviewGate.isEmptyDocument(current) { return current }
        return url
    }
}

/// The preview's floating address bar, in the app's glass: back, forward, the page's address
/// (host, port and path, cut at the end when it does not fit), annotate and reload (stop while it
/// loads), with a thin line of the load's progress along its bottom edge.
private struct WebPreviewAddressBar: View {
    static var height: CGFloat { FloatingGlassBar<EmptyView>.height }

    let state: WebViewState
    let page: URL
    let annotate: () -> Void

    var body: some View {
        FloatingGlassBar {
            FloatingGlassBarButton(symbol: "chevron.left", label: L10n.webBack, enabled: state.canGoBack) { state.goBack?() }
            FloatingGlassBarButton(symbol: "chevron.right", label: L10n.webForward, enabled: state.canGoForward) {
                state.goForward?()
            }

            HStack(spacing: 5) {
                if page.scheme?.lowercased() == "https" {
                    Image(systemName: "lock.fill")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                }
                Text(Self.address(page))
                    .font(.callout)
                    .lineLimit(1)
                    .truncationMode(.tail)
            }
            .frame(maxWidth: .infinity)
            .padding(.horizontal, 4)
            .accessibilityElement(children: .combine)

            FloatingGlassBarButton(symbol: "pencil.tip.crop.circle", label: L10n.webAnnotate, action: annotate)
            if state.isLoading {
                FloatingGlassBarButton(symbol: "xmark", label: L10n.webStop) { state.stopLoading?() }
            } else {
                FloatingGlassBarButton(symbol: "arrow.clockwise", label: L10n.webReload) { state.reload?() }
            }
        }
        .overlay(alignment: .bottom) { progressLine.clipShape(.capsule) }
    }

    /// The load's progress, only while it loads.
    @ViewBuilder
    private var progressLine: some View {
        if state.isLoading {
            GeometryReader { proxy in
                Capsule()
                    .fill(Color.accentColor)
                    .frame(width: max(8, proxy.size.width * state.estimatedProgress), height: 2.5)
                    .frame(maxHeight: .infinity, alignment: .bottom)
                    .animation(.easeOut(duration: 0.2), value: state.estimatedProgress)
            }
            .padding(.horizontal, 18)
            .allowsHitTesting(false)
        }
    }

    /// The address as `localhost:5173/recetas`: host, port and path (no scheme, no trailing `/`
    /// alone), then the query.
    static func address(_ url: URL) -> String {
        guard let host = url.host, !host.isEmpty else { return url.absoluteString }
        var text = LoopbackHost.urlHost(host)
        if let port = url.port { text += ":\(port)" }
        let path = url.path(percentEncoded: false)
        if path != "/" { text += path }
        if let query = url.query(percentEncoded: false), !query.isEmpty { text += "?" + query }
        return text
    }
}

// MARK: - WebViewState

@Observable
final class WebViewState: WebPageLoadState {
    var isLoading = false
    var estimatedProgress: Double = 0
    var canGoBack = false
    var canGoForward = false
    var pageTitle: String?
    var currentURL: URL?
    // Shared by the RPC and the representable so presenting a request already
    // loaded by the RPC does not navigate a second time.
    @ObservationIgnored var requestedURL: URL?
    var lastLoadError: String?
    /// Whether a page of the engine's computer may load now, or waits for the mirror, or which
    /// error page it shows.
    var loopbackGate = LoopbackPreviewGate()

    /// Console lines from the script injected in the web view, for the engine's
    /// `read_console_logs`.
    @ObservationIgnored var consoleLogs: [ConsoleLogEntry] = []

    @ObservationIgnored var goBack: (() -> Void)?
    @ObservationIgnored var goForward: (() -> Void)?
    @ObservationIgnored var reload: (() -> Void)?
    @ObservationIgnored var stopLoading: (() -> Void)?
    @ObservationIgnored var takeSnapshot: ((@escaping (UIImage?) -> Void) -> Void)?
    /// Loads a URL in the same web view, for the engine's `navigate_webview`.
    @ObservationIgnored var loadURL: ((URL) -> Void)?
    /// Stops what the web view loads and replaces its document with an empty one, so none of its
    /// scripts keep running.
    @ObservationIgnored var unloadPage: (() -> Void)?

    @ObservationIgnored private var foreground = false
    @ObservationIgnored private var recoveringProcess = false

    // The mirror publishes asynchronously. Never use a previous foreground snapshot
    // to start a request after this scene has already gone into the background.
    func effectiveMirror(_ snapshot: EngineLoopbackMirror.Snapshot) -> EngineLoopbackMirror.Snapshot {
        var result = snapshot
        if !foreground { result.isActive = false }
        return result
    }

    /// Keep a visible page during grace without starting a newly opened
    /// background preview. Either scene or connection state can arrive first.
    func updatePresence(_ phase: ScenePhase, available: Bool, mirror: EngineLoopbackMirror.Snapshot) {
        if !available || phase == .active {
            setForeground(available, mirror: mirror)
        }
    }

    func setForeground(_ active: Bool, mirror: EngineLoopbackMirror.Snapshot) {
        foreground = active
        mirrorChanged(mirror)
    }

    func request(_ url: URL, mirror: EngineLoopbackMirror.Snapshot, load: (URL) -> Void) {
        lastLoadError = nil
        if loopbackGate.request(url, mirror: effectiveMirror(mirror)) == .allow { load(url) }
    }

    func retryPage() {
        recoveringProcess = false
        if let page = loopbackGate.retry() {
            loadURL?(page)
        } else if let currentURL, !LoopbackPreviewGate.isEmptyDocument(currentURL) {
            reloadDocument?()
        } else if let requestedURL {
            loadURL?(requestedURL)
        }
    }

    @ObservationIgnored var reloadDocument: (() -> Void)?

    func contentProcessTerminated(_ webView: WKWebView) {
        // A crashing document must not start an unbounded load/crash cycle.
        let error = NSError(domain: WKError.errorDomain, code: WKError.Code.webContentProcessTerminated.rawValue)
        loopbackGate.processTerminated()
        isLoading = false
        recordLoadFailure(error, webView: webView)
        guard !recoveringProcess, let page = loopbackGate.mainFrame ?? requestedURL else { return }
        recoveringProcess = true
        loadURL?(page)
    }

    func documentFinished() {
        recoveringProcess = false
        loopbackGate.documentFinished()
    }

    /// The engine's port mirror changed: loads the held page, or unloads the page it no longer
    /// serves (`LoopbackPreviewGate.mirrorChanged`).
    func mirrorChanged(_ snapshot: EngineLoopbackMirror.Snapshot) {
        switch loopbackGate.mirrorChanged(effectiveMirror(snapshot)) {
        case .load(let url): loadURL?(url)
        case .unload: unloadPage?()
        case nil: break
        }
    }

    /// The page the engine's port mirror serves first: the one held for it, or else the one shown.
    var mirrorMainFrame: URL? {
        loopbackGate.mainFrame
    }
}

// MARK: - ScriptMessageHandlerProxy

/// Weak proxy: `WKUserContentController` retains its handler, so handing it the Coordinator
/// would make a retain cycle.
private final class ScriptMessageHandlerProxy: NSObject, WKScriptMessageHandler {
    weak var delegate: WKScriptMessageHandler?
    func userContentController(_ userContentController: WKUserContentController,
                               didReceive message: WKScriptMessage) {
        delegate?.userContentController(userContentController, didReceive: message)
    }
}

// MARK: - WebViewRepresentable

struct WebViewRepresentable: UIViewRepresentable {
    let url: URL
    let state: WebViewState
    let preview: SessionWebPreview?
    /// The engine whose page this is. The web view is made with its website data store, so a
    /// view for another engine must be another view (`.id`).
    let engine: HostConnection
    /// What the screen's floating bars cover of the page's bottom; zero when nothing floats.
    var obscuredBottom: CGFloat = 0
    /// The page takes the whole screen, up under the status bar (`PreviewWebView.fillsScreen`).
    var fillsScreen = false

    func makeUIView(context: Context) -> WKWebView {
        if let view = preview?.view { return view }
        let config = WKWebViewConfiguration()
        config.websiteDataStore = WebPreviewDataStore.store(forEngine: engine.engineId)
        config.allowsInlineMediaPlayback = true
        config.applicationNameForUserAgent = "Safari/605.1.15"

        // Captures the console for `webview_console_logs`; the weak proxy avoids a retain
        // cycle with the Coordinator.
        let userContentController = WKUserContentController()
        userContentController.addUserScript(WKUserScript(
            source: WebViewInterceptorScripts.console,
            injectionTime: .atDocumentStart,
            forMainFrameOnly: false
        ))
        let messageProxy = ScriptMessageHandlerProxy()
        messageProxy.delegate = context.coordinator
        userContentController.add(messageProxy, name: WebViewInterceptorScripts.consoleHandlerName)
        config.userContentController = userContentController

        let webView = PreviewWebView(frame: .zero, configuration: config)
        preview?.view = webView
        webView.navigationDelegate = context.coordinator
        webView.allowsBackForwardNavigationGestures = true
        webView.isInspectable = true

        state.goBack = { [weak webView] in webView?.goBack() }
        state.goForward = { [weak webView] in webView?.goForward() }
        let page = state
        state.reload = { [weak page, weak engine] in
            if case .portBusyOnDevice(let port) = page?.loopbackGate.error {
                engine?.loopbackMirror.retryBusyPort(port)
            }
            page?.retryPage()
        }
        state.reloadDocument = { [weak webView] in webView?.reload() }
        state.stopLoading = { [weak webView] in webView?.stopLoading() }
        state.takeSnapshot = { [weak webView] completion in
            guard let webView else { completion(nil); return }
            webView.takeSnapshot(with: nil) { image, _ in completion(image) }
        }
        state.loadURL = { [weak webView, weak page, weak engine] url in
            guard let webView, let engine else { return }
            page?.request(url, mirror: engine.loopbackMirrorSnapshot) { Self.load($0, in: webView) }
        }
        state.unloadPage = { [weak webView] in
            webView?.stopLoading()
            webView?.load(URLRequest(url: URL(string: "about:blank")!))
        }

        context.coordinator.observe(webView)

        webView.fillsScreen = fillsScreen
        webView.obscuredBottom = obscuredBottom
        // The system's background until a page commits (`didCommit`): no white before it, nor
        // under the glass of the bars over a dark screen.
        webView.isOpaque = false
        webView.backgroundColor = .systemBackground
        // The scroll view inherits WebKit's page color behind the status bar.
        if !fillsScreen { webView.scrollView.backgroundColor = .systemBackground }
        state.requestedURL = url
        state.loadURL?(url)
        return webView
    }

    func updateUIView(_ webView: WKWebView, context: Context) {
        (webView as? PreviewWebView)?.receive(context.environment.panelKeyboardRequest)
        (webView as? PreviewWebView)?.obscuredBottom = obscuredBottom
        // Only a new URL from outside loads: comparing with the web view's own URL would load the
        // agent's page again on every update while a page is held for the mirror, or after the
        // user followed a link.
        if state.requestedURL != url {
            state.requestedURL = url
            state.loadURL?(url)
        }
    }

    /// Every load of a page in the preview, so each goes through the gate the same way. The
    /// screenshot scene of a loaded page gets its made-up document under the page's URL.
    private static func load(_ url: URL, in webView: WKWebView) {
        #if DEBUG
        if let html = ScreenshotDemo.previewPageHTML(for: url) {
            webView.loadHTMLString(html, baseURL: url)
            return
        }
        #endif
        webView.load(URLRequest(url: url))
    }

    func makeCoordinator() -> Coordinator {
        preview?.coordinator ?? Coordinator(state: state, engine: engine)
    }

    class Coordinator: NSObject, WKNavigationDelegate, WKScriptMessageHandler {
        let state: WebViewState
        private weak var engine: HostConnection?
        private var observations: [NSKeyValueObservation] = []

        init(state: WebViewState, engine: HostConnection) {
            self.state = state
            self.engine = engine
        }

        func userContentController(_ userContentController: WKUserContentController,
                                   didReceive message: WKScriptMessage) {
            state.receiveConsoleMessage(message)
        }

        func observe(_ webView: WKWebView) {
            observations = state.observe(webView)
        }

        /// A page of loopback loads only once the mirror serves its port (`LoopbackPreviewGate`):
        /// each navigation of the main frame (also a redirect, a script's or going back) is held
        /// until then.
        func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction) async -> WKNavigationActionPolicy {
            guard navigationAction.targetFrame?.isMainFrame == true, let url = navigationAction.request.url,
                  let engine else { return .allow }
            switch state.loopbackGate.navigate(to: url, mirror: state.effectiveMirror(engine.loopbackMirrorSnapshot)) {
            case .allow:
                return .allow
            case .hold:
                state.lastLoadError = nil
                return .cancel
            }
        }

        /// A page paints its own background, also under the status bar; the empty document of an
        /// unload leaves the system's.
        func webView(_ webView: WKWebView, didCommit navigation: WKNavigation!) {
            webView.isOpaque = webView.url.map { !LoopbackPreviewGate.isEmptyDocument($0) } ?? false
        }

        func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) {
            state.loadStarted()
        }

        func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
            state.contentProcessTerminated(webView)
        }

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            if let url = webView.url, !LoopbackPreviewGate.isEmptyDocument(url) { state.documentFinished() }
        }

        func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
            state.recordLoadFailure(error, webView: webView)
        }

        func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
            state.recordLoadFailure(error, webView: webView)
        }
    }
}

/// WebKit paints the page background under the bars and scrolls the document behind them.
final class PreviewWebView: WKWebView {
    weak var panelRequest: PanelKeyboardRequest?

    override func didMoveToWindow() {
        super.didMoveToWindow()
        deliverPanelKeyboard()
    }

    var fillsScreen = false {
        didSet {
            scrollView.contentInsetAdjustmentBehavior = fillsScreen ? .never : .automatic
            updateObscuredInsets()
        }
    }

    var obscuredBottom: CGFloat = 0 {
        didSet { updateObscuredInsets() }
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        updateObscuredInsets()
    }

    private func updateObscuredInsets() {
        // SwiftUI ignores the safe area here. Measure only the status bar overlapping this
        // view, excluding the navigation bar and the iPad tab's own toolbar.
        let top: CGFloat
        if fillsScreen, let window {
            top = max(0, window.safeAreaInsets.top - convert(bounds, to: window).minY)
        } else {
            top = 0
        }
        let insets = UIEdgeInsets(top: top, left: 0, bottom: obscuredBottom, right: 0)
        // WebKit positions the document at load. UIKit also needs the same upper
        // scroll limit when moving back to the beginning of the page.
        if fillsScreen && scrollView.contentInset.top != top { scrollView.contentInset.top = top }
        if obscuredContentInsets != insets { obscuredContentInsets = insets }
    }
}

// MARK: - iPadWebPreviewView (inline, for use as tab content)

struct iPadWebPreviewView: View {
    let url: URL
    let title: String?
    /// The session the web view belongs to (see `WebPreviewScreen.sessionId`).
    let sessionId: UUID
    /// The engine whose page this is (see `WebPreviewScreen.engine`).
    let engine: HostConnection

    @Environment(AnnotationService.self) private var annotationService
    let preview: SessionWebPreview
    private var webState: WebViewState { preview.state }

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Button { webState.goBack?() } label: {
                    Image(systemName: "chevron.left")
                        .font(.system(size: 14, weight: .medium))
                }
                .disabled(!webState.canGoBack)
                .foregroundStyle(webState.canGoBack ? .primary : .quaternary)

                Button { webState.goForward?() } label: {
                    Image(systemName: "chevron.right")
                        .font(.system(size: 14, weight: .medium))
                }
                .disabled(!webState.canGoForward)
                .foregroundStyle(webState.canGoForward ? .primary : .quaternary)

                HStack(spacing: 6) {
                    if (webState.currentURL ?? url).scheme == "https" {
                        Image(systemName: "lock.fill")
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                    }

                    Text(webState.currentURL?.host ?? url.host ?? url.absoluteString)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                        .frame(maxWidth: .infinity)

                    Button { webState.reload?() } label: {
                        Image(systemName: webState.isLoading ? "xmark" : "arrow.clockwise")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(
                    RoundedRectangle(cornerRadius: 8)
                        .fill(Color(.tertiarySystemBackground))
                )

                Button {
                    webState.takeSnapshot? { image in
                        if let image { annotationService.open(snapshot: image) }
                    }
                } label: {
                    Image(systemName: "pencil.tip.crop.circle")
                        .font(.system(size: 14))
                        .foregroundStyle(.secondary)
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .frame(height: 40)
            .background(Color(.secondarySystemBackground))
            .overlay(alignment: .bottom) {
                if webState.isLoading {
                    ProgressView(value: webState.estimatedProgress)
                        .tint(.accentColor)
                        .scaleEffect(x: 1, y: 0.5, anchor: .center)
                }
            }

            Divider()

            WebViewRepresentable(url: url, state: webState, preview: preview, engine: engine)
                .overlay { WebLoadErrorOverlay(state: webState, retry: { webState.reload?() }) }
                .overlay { LoopbackPreviewOverlay(gate: webState.loopbackGate, engineConnected: engine.tunnelsUsable, retry: { webState.reload?() }) }
        }
        .fullScreenCover(isPresented: Binding(
            get: { annotationService.isPresented },
            set: { if !$0 { annotationService.dismiss() } }
        )) {
            WebAnnotationView()
        }
        .onAppear {
            WebViewRegistry.shared.register(sessionId: sessionId, state: webState)
        }
        .onDisappear {
            WebViewRegistry.shared.unregister(sessionId: sessionId, state: webState)
        }
        .modifier(LoopbackMirrorPresence(engine: engine, state: webState))
        #if DEBUG
        .modifier(ScreenshotAnnotationOpener(state: webState))
        #endif
    }
}

#if DEBUG
/// The annotation scene of the screenshots: once the page has loaded, its screenshot opens in
/// the annotation editor, as the pencil button does.
private struct ScreenshotAnnotationOpener: ViewModifier {
    let state: WebViewState

    @Environment(AnnotationService.self) private var annotationService

    func body(content: Content) -> some View {
        content.onChange(of: state.isLoading) { _, loading in
            guard ScreenshotDemo.opensAnnotation, !loading, state.currentURL == ScreenshotDemo.previewPageURL,
                  !annotationService.isPresented else { return }
            // The load ends before the page has painted: a snapshot right away is blank.
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(800))
                state.takeSnapshot? { image in
                    if let image { annotationService.open(snapshot: image) }
                }
            }
        }
    }
}
#endif

// MARK: - The engine's port mirror

/// Keeps the engine's port mirror on while this preview is on screen and the app in the
/// foreground, whatever page it shows; loads the page held for the mirror once it serves its
/// port (`LoopbackPreviewGate`), so a page waiting for its server loads by itself when the
/// engine's list of ports brings it; and unloads the page whose port the mirror stops serving.
private struct LoopbackMirrorPresence: ViewModifier {
    let engine: HostConnection
    let state: WebViewState

    @Environment(iOSServices.self) private var services
    @Environment(\.scenePhase) private var scenePhase
    @State private var id = UUID()
    @State private var onScreen = false

    func body(content: Content) -> some View {
        content
            .onAppear {
                onScreen = true
                report()
            }
            .onDisappear {
                onScreen = false
                state.setForeground(false, mirror: engine.loopbackMirrorSnapshot)
                engine.hideLoopbackPreview(id)
            }
            .onReceive(services.previewAvailability) { _ in report() }
            .onChange(of: scenePhase) { _, _ in report() }
            .onChange(of: state.mirrorMainFrame) { _, _ in report() }
            .onChange(of: engine.loopbackMirrorSnapshot) { _, snapshot in state.mirrorChanged(snapshot) }
    }

    private func report() {
        guard onScreen else { return }
        let available = services.previewAvailability.value
        state.updatePresence(scenePhase, available: available, mirror: engine.loopbackMirrorSnapshot)
        engine.showLoopbackPreview(id, mainFrame: state.mirrorMainFrame, foreground: available)
    }
}

/// What the preview shows instead of a page of the engine's computer that cannot load, or while
/// it waits for the mirror to serve its port: never a blank page with nothing said.
struct LoopbackPreviewOverlay: View {
    let gate: LoopbackPreviewGate
    /// The engine lets this device's tunnels in now (`HostConnection.tunnelsUsable`): while it
    /// does not, the wait says it is for the engine.
    let engineConnected: Bool
    let retry: (() -> Void)?

    var body: some View {
        if let error = gate.error {
            LoopbackPreviewErrorPage(error: error, retry: retry)
        } else if gate.isWaiting, let page = gate.mainFrame {
            LoopbackPreviewWaitPage(page: page, engineConnected: engineConnected)
        }
    }
}

/// The wait for the engine's port mirror, laid out as the error page: what opens, and what it
/// waits for.
private struct LoopbackPreviewWaitPage: View {
    let page: URL
    let engineConnected: Bool

    var body: some View {
        ZStack {
            Color(.systemBackground)
            VStack(spacing: 12) {
                ProgressView()
                    .controlSize(.large)
                    .frame(height: 44)
                Text(L10n.webPreviewOpeningTitle(page: Self.label(page)))
                    .font(.title3.weight(.semibold))
                    .multilineTextAlignment(.center)
                Text(engineConnected ? L10n.webPreviewOpeningMessage : L10n.webPreviewWaitingForEngineMessage)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(32)
            .frame(maxWidth: 420)
        }
        .accessibilityElement(children: .combine)
    }

    /// The page as `localhost:5173`: its host and port, without scheme or path.
    static func label(_ url: URL) -> String {
        guard let host = url.host, !host.isEmpty else { return url.absoluteString }
        let name = LoopbackHost.urlHost(host)
        return url.port.map { "\(name):\($0)" } ?? name
    }
}

// MARK: - Links of an engine

/// Opens a link the user taps in an engine's chat, terminal or processes where
/// `HostDeviceRPCs.linkDestination` sends it: a page of the engine's computer in the app's
/// preview (pushed on the iPhone, in a sheet over the session on the iPad), anything else in the
/// system browser. The engine's `web_view` of the session stays as it is.
@MainActor
enum EngineLinkOpener {
    /// `sessionId` is the session the link comes from, nil for a process's.
    static func open(_ url: URL, engine: HostConnection, sessionId: UUID?, appState: AppState) {
        switch engine.deviceEffects.linkDestination(url) {
        case .browser(let url):
            UIApplication.shared.open(url)
        case .preview(let url):
            appState.pendingLinkPreview = AppState.WebViewRequest(url: url, sessionId: sessionId,
                                                                  engineId: engine.engineId)
        }
    }

    /// The `openURL` action of an engine's views (the chat's links).
    static func action(engine: HostConnection, sessionId: UUID?, appState: AppState) -> OpenURLAction {
        OpenURLAction { url in
            open(url, engine: engine, sessionId: sessionId, appState: appState)
            return .handled
        }
    }
}
