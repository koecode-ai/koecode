// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The web pages of remote engines on the Mac: which URL a page loads, the persistent data store of each engine's page
// with its way into the loopback proxy, and the proxy's view of each remote engine. The page
// itself (`MacWebPage`) sits on top of this; the proxy (`MacLoopbackProxy`) below it.

import CryptoKit
import Foundation
import Network
import WebKit
import os

/// What a remote engine's page loads for a URL. Pure. WebKit never sends a loopback literal to
/// a proxy, so the engine's loopback loads under its alias (`LoopbackProxyRules.alias`); any
/// other URL loads as it is.
nonisolated enum RemotePreviewURL {
    nonisolated enum Load: Equatable, Sendable {
        /// The engine's loopback, by its alias: the same port (80 when the URL has none), path,
        /// query and fragment.
        case tunnel(URL)
        /// Not of loopback: loaded as it is, with no tunnel.
        case direct(URL)
        /// `https` of the engine's loopback: the alias does not match the server's certificate,
        /// so it is never loaded (and no trust exception is made for it).
        case httpsLoopback
        /// A loopback URL that does not make a URL with the alias. Never loaded: as it is, it
        /// would reach this Mac's own loopback.
        case invalid
    }

    /// Any form of loopback `LoopbackHost` takes (`localhost.`, `127.1`, `[::1]`, `0.0.0.0`,
    /// `foo.localhost`, another engine's alias…) goes to this engine's alias.
    static func load(_ url: URL, engineID: String) -> Load {
        guard let scheme = url.scheme?.lowercased(), scheme == "http" || scheme == "https",
              var components = URLComponents(url: url, resolvingAgainstBaseURL: false),
              let host = components.host, !host.isEmpty, LoopbackHost.isLoopback(host) else { return .direct(url) }
        guard scheme == "http" else { return .httpsLoopback }
        components.scheme = "http"
        components.host = LoopbackProxyRules.alias(engineID: engineID)
        components.port = components.port ?? 80
        guard let aliased = components.url else { return .invalid }
        return .tunnel(aliased)
    }

    /// Whether `url` is on this engine's alias. `about:blank`, `data:` and any other site are not.
    static func isAlias(_ url: URL?, engineID: String) -> Bool {
        guard let url, url.scheme?.lowercased() == "http", let host = url.host() else { return false }
        return host.lowercased() == LoopbackProxyRules.alias(engineID: engineID)
    }

    /// What a remote page does with a navigation of its main frame (`decidePolicyFor`).
    nonisolated enum MainFrame: Equatable, Sendable {
        /// Loads as asked: on the alias (`tunnels`, through the engine's tunnel) or off loopback.
        case allow(tunnels: Bool)
        /// The engine's loopback under another name (a link, a script, a server's redirect, an
        /// OAuth callback from another site): cancelled and loaded at the alias instead.
        case redirect(URL)
        /// Never loaded: as it is it would reach this Mac's own loopback (`https` of loopback,
        /// or a URL with no alias).
        case refuse(Load)
    }

    /// The decision on one main-frame navigation of `engineID`'s page.
    static func mainFrame(_ url: URL, engineID: String) -> MainFrame {
        if isAlias(url, engineID: engineID) { return .allow(tunnels: true) }
        switch load(url, engineID: engineID) {
        case .tunnel(let alias): return .redirect(alias)
        case .direct: return .allow(tunnels: false)
        case let refused: return .refuse(refused)
        }
    }

    /// The URL the tab's bar shows for a loaded one: the agent's `localhost` instead of the
    /// alias, with the same port, path, query and fragment. Anything else as it is.
    static func shown(_ url: URL, engineID: String) -> URL {
        guard isAlias(url, engineID: engineID),
              var components = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return url }
        components.host = "localhost"
        return components.url ?? url
    }
}

extension LoopbackPreviewError {
    /// The page the proxy's refusal of a tunnel means: the cause comes from the status of the
    /// engine's `CONNECT` answer, already sorted by the proxy.
    init(_ refusal: MacLoopbackProxy.Refusal) {
        switch refusal {
        case .portNotServed(let port): self = .portNotServed(port)
        case .tooManyConnections: self = .tooManyConnections
        case .engineOffline: self = .engineOffline
        }
    }
}

/// The error page of a remote engine's page in the Web tab. Pure: the page forwards what WebKit
/// says of its main frame and what the proxy says of its tunnels. A refusal is the page's error
/// only once the main frame on the alias failed to load (a refused image or WebSocket of a page
/// already on screen is not), whichever of the two comes first; the main frame's own port has
/// to match a port's refusal.
nonisolated struct RemotePageError: Equatable, Sendable {
    /// The page shown instead of the web view; nil: the web view.
    private(set) var error: LoopbackPreviewError?
    /// The URL a navigation of the main frame on the alias is loading.
    private var loading: URL?
    /// The alias URL whose load failed.
    private var failed: URL?
    /// The URL refused before loading (`https` of loopback, an engine without tunnels).
    private var refusedURL: URL?
    private var refusal: MacLoopbackProxy.Refusal?

    /// A navigation of the main frame is let through: whatever was shown goes.
    mutating func navigating(to url: URL, onAlias: Bool) {
        self = RemotePageError()
        loading = onAlias ? url : nil
    }

    /// A navigation of the main frame never loads, for `error`.
    mutating func refused(_ url: URL, _ error: LoopbackPreviewError) {
        self = RemotePageError()
        refusedURL = url
        self.error = error
    }

    /// The proxy refused one of the page's tunnels.
    mutating func tunnelRefused(_ refusal: MacLoopbackProxy.Refusal) {
        self.refusal = refusal
        resolve()
    }

    /// The main frame's load failed before it committed; a cancelled one did not fail.
    mutating func mainFrameFailed() {
        guard let loading else { return }
        failed = loading
        resolve()
    }

    /// The main frame committed a document: it is on screen.
    mutating func committed() {
        self = RemotePageError()
    }

    /// What the reload button loads while the error page is shown: the URL that did not load
    /// (the web view may have none, or the page before it). Nil: the web view reloads.
    var retryURL: URL? {
        guard error != nil else { return nil }
        return failed ?? refusedURL
    }

    private mutating func resolve() {
        guard let failed, let refusal else { return }
        if case .portNotServed(let port) = refusal, port != UInt16(failed.port ?? 80) { return }
        error = LoopbackPreviewError(refusal)
    }
}

/// The persistent data stores of remote engines' pages: one per engine and page (a session's
/// web tab), so cookies and storage never mix between engines nor with the local engine's
/// pages, survive a restart of the app, and each page presents its own proxy credential
/// (which is how the proxy tells one page from another). Each engine's stores are listed in
/// the defaults, so forgetting the engine removes them all, those of past launches included.
@MainActor
final class MacRemotePreviewStores {
    typealias RemoveStore = WebPreviewStoreRemoval.RemoveStore

    /// `[engine key: [store identifier]]`, as uuid strings.
    nonisolated static let indexKey = "remotePreviewStores"

    private let defaults: UserDefaults
    /// The stores' removal, a store still in use kept for `removeLeftovers()`.
    private let removal: WebPreviewStoreRemoval

    init(defaults: UserDefaults = .standard,
         removeStore: @escaping RemoveStore = { try await WKWebsiteDataStore.remove(forIdentifier: $0) }) {
        self.defaults = defaults
        removal = WebPreviewStoreRemoval(defaults: defaults, removeStore: removeStore)
    }

    /// The store of `engine`'s page for `session`: the same across launches, different for any
    /// other engine or session. A name-based UUID (version 5 layout) over SHA-256.
    nonisolated static func identifier(engine: UUID, session: UUID) -> UUID {
        let text = "koecode.remote-preview:\(engine.uuidString.lowercased()):\(session.uuidString.lowercased())"
        var bytes = Array(SHA256.hash(data: Data(text.utf8)).prefix(16))
        bytes[6] = (bytes[6] & 0x0F) | 0x50
        bytes[8] = (bytes[8] & 0x3F) | 0x80
        return UUID(uuid: (bytes[0], bytes[1], bytes[2], bytes[3], bytes[4], bytes[5], bytes[6], bytes[7],
                           bytes[8], bytes[9], bytes[10], bytes[11], bytes[12], bytes[13], bytes[14], bytes[15]))
    }

    /// The proxy every remote page's store goes through for `localhost` and its subdomains
    /// (the alias) and nothing else: any other host goes direct, as in a browser, rather than
    /// to an engine that refuses it. Always with the page's credential: a proxy that demands
    /// one the store lacks makes the system put up a dialog.
    nonisolated static func proxyConfiguration(port: UInt16, credential: MacLoopbackProxy.Credential)
        -> ProxyConfiguration {
        var proxy = ProxyConfiguration(httpCONNECTProxy: .hostPort(host: .ipv4(.loopback),
                                                                    port: NWEndpoint.Port(rawValue: port) ?? .any))
        proxy.matchDomains = ["localhost"]
        proxy.applyCredential(username: credential.user, password: credential.password)
        return proxy
    }

    /// The page's store, with its proxy and credential set: the only way this app makes a store
    /// for a remote page, so the alias is never loaded in a store without its proxy (macOS
    /// resolves `*.localhost` to its own loopback). Recorded under its engine first.
    func dataStore(engine: UUID, session: UUID, proxyPort: UInt16,
                   credential: MacLoopbackProxy.Credential) -> WKWebsiteDataStore {
        let id = Self.identifier(engine: engine, session: session)
        record(id, of: engine)
        let store = WKWebsiteDataStore(forIdentifier: id)
        store.proxyConfigurations = [Self.proxyConfiguration(port: proxyPort, credential: credential)]
        return store
    }

    /// The stores recorded for `engine`.
    func identifiers(of engine: UUID) -> [UUID] {
        (index[engine.uuidString] ?? []).compactMap(UUID.init(uuidString:))
    }

    /// Removes every store of `engine` (it was forgotten), its pages already closed. One still
    /// in use is kept for `removeLeftovers()`.
    func removeAll(of engine: UUID) async {
        var index = index
        let ids = (index.removeValue(forKey: engine.uuidString) ?? []).compactMap(UUID.init(uuidString:))
        self.index = index
        await removal.remove(ids)
    }

    /// Removes the stores whose removal failed before (the app calls it at launch, before any
    /// remote page opens).
    func removeLeftovers() async {
        await removal.removeLeftovers()
    }

    private func record(_ id: UUID, of engine: UUID) {
        var index = index
        var ids = index[engine.uuidString] ?? []
        guard !ids.contains(id.uuidString) else { return }
        ids.append(id.uuidString)
        index[engine.uuidString] = ids
        self.index = index
    }

    private var index: [String: [String]] {
        get { defaults.dictionary(forKey: Self.indexKey) as? [String: [String]] ?? [:] }
        set {
            if newValue.isEmpty { defaults.removeObject(forKey: Self.indexKey) } else { defaults.set(newValue, forKey: Self.indexKey) }
        }
    }
}

/// The remote engines' pages as the Mac serves them: one loopback proxy for the app, started on
/// the first page, each remote engine registered with it from its connection (its `engine_id`,
/// its dialer, whether it lets tunnels in now), and each page's store and credential.
@MainActor
final class MacRemotePreview {
    /// A remote page ready to load: its store already goes through the proxy with its own
    /// credential, so its alias URLs reach only its engine.
    struct Page {
        /// The proxy's client id for the page, which is also its store's identifier.
        let id: UUID
        let engine: UUID
        let engineID: String
        /// Already applied to `dataStore`; only in memory.
        let credential: MacLoopbackProxy.Credential
        let dataStore: WKWebsiteDataStore
    }

    /// Why a page's tunnel did not open, delivered on the main actor.
    var onRefusal: ((UUID, MacLoopbackProxy.Refusal) -> Void)?

    let proxy: MacLoopbackProxy
    let stores: MacRemotePreviewStores
    /// The `engine_id` each registered engine has, by engine key.
    private(set) var engineIDs: [UUID: String] = [:]
    /// Whether each registered engine announced `localhost_tunnel` in its last `welcome`.
    private var offersTunnels: [UUID: Bool] = [:]
    private var pages: [UUID: Page] = [:]

    init(proxy: MacLoopbackProxy = MacLoopbackProxy(), stores: MacRemotePreviewStores? = nil) {
        self.proxy = proxy
        self.stores = stores ?? MacRemotePreviewStores()
        proxy.setRefusalObserver { [weak self] page, refusal in
            DispatchQueue.main.async {
                MainActor.assumeIsolated { self?.onRefusal?(page, refusal) }
            }
        }
    }

    // MARK: Engines

    /// The engine's connection, as its device context says it: the proxy dials its tunnels
    /// through it while it is usable. Registered again each time, so a new connection of the
    /// same engine (paired again) replaces the dialer; a new `engine_id` (the engine was
    /// replaced) replaces the alias, and its pages keep their old one and stop reaching it.
    func follow(engine: UUID, context: HostDeviceContext, label: String) {
        guard let engineID = context.engineID() else {
            proxy.setEngineAvailable(engine, false)
            return
        }
        engineIDs[engine] = engineID
        offersTunnels[engine] = context.offersLoopbackTunnel()
        proxy.addEngine(engine, engineID: engineID, label: label, openTunnel: context.openTunnel)
        proxy.setEngineAvailable(engine, context.tunnelsUsable() && context.offersLoopbackTunnel())
    }

    /// The engine was forgotten: its tunnels and pages' credentials go at once, then its stores.
    /// Its pages must be closed first (a store in use is not removed until the next launch).
    func forget(engine: UUID) async {
        engineIDs[engine] = nil
        offersTunnels[engine] = nil
        proxy.removeEngine(engine)
        pages = pages.filter { $0.value.engine != engine }
        await stores.removeAll(of: engine)
    }

    /// The engine left the registry without being forgotten here (its entry was removed): its
    /// tunnels and pages' credentials go; its stores stay.
    func drop(engine: UUID) {
        engineIDs[engine] = nil
        offersTunnels[engine] = nil
        proxy.removeEngine(engine)
        pages = pages.filter { $0.value.engine != engine }
    }

    /// Whether `engine` lets this Mac's pages reach its computer at all: false for an engine
    /// that has to be updated (its pages say so instead of loading the alias).
    func offersTunnel(_ engine: UUID) -> Bool {
        offersTunnels[engine] ?? false
    }

    // MARK: Pages

    /// A page for `engine`'s `session`: the proxy is started if it was not, the page gets a new
    /// credential, and its persistent store is set to the proxy with it before any load. Nil
    /// when the engine is not registered (no `welcome` yet) or the proxy cannot listen.
    func openPage(engine: UUID, session: UUID) async -> Page? {
        guard let engineID = engineIDs[engine] else { return nil }
        let port: UInt16
        do {
            port = try await proxy.start()
        } catch {
            Logger.engine.error("The remote pages' proxy cannot listen: \(String(describing: error), privacy: .public)")
            return nil
        }
        // Registered again while the proxy started, or forgotten: no page.
        guard engineIDs[engine] == engineID else { return nil }
        let id = MacRemotePreviewStores.identifier(engine: engine, session: session)
        let credential = proxy.addClient(id, engine: engine)
        let page = Page(id: id, engine: engine, engineID: engineID, credential: credential,
                        dataStore: stores.dataStore(engine: engine, session: session, proxyPort: port,
                                                    credential: credential))
        pages[id] = page
        return page
    }

    /// The page closed: its connections and its credential go; its store stays for next time.
    func closePage(_ page: UUID) {
        pages[page] = nil
        proxy.removeClient(page)
    }

    /// The open pages of `engine`.
    func pages(of engine: UUID) -> [Page] {
        pages.values.filter { $0.engine == engine }
    }
}

/// What a remote engine's page in the Web tab (`MacWebPage`) holds of the preview: its store and
/// credential, and the preview it asks whether its engine offers tunnels.
@MainActor
struct MacWebPageTunnel {
    let page: MacRemotePreview.Page
    let preview: MacRemotePreview
}
