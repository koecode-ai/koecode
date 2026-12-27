// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Darwin
import Foundation
import WebKit
import XCTest
@testable import KoeCode

/// A remote engine's pages on the Mac below the tab: the URL each loads (the engine's loopback
/// under its alias, the rest as it is), the persistent store of each engine's page with its
/// proxy and credential and its removal when the engine is forgotten, and the proxy following
/// the engine's connection through its device context.
@MainActor
final class MacRemotePreviewTests: XCTestCase {
    func testNavigationOutcomesAffectOverlayAndConsoleTogether() throws {
        let page = MacWebPage(url: try url("about:blank"))
        for (domain, code, failure) in [
            (NSURLErrorDomain, NSURLErrorCancelled, false),
            ("WebKitErrorDomain", 102, false), ("WebKitErrorDomain", 204, false),
            ("WebKitErrorDomain", 103, true), (NSURLErrorDomain, NSURLErrorCannotConnectToHost, true),
            ("Other", NSURLErrorCancelled, true), ("Other", 102, true), ("Other", 204, true),
        ] {
            page.loadStarted()
            let count = page.consoleLogs.count
            let error = NSError(domain: domain, code: code)
            XCTAssertEqual(page.recordLoadFailure(error, webView: page.webView), failure)
            XCTAssertEqual(page.lastLoadError, failure ? error.localizedDescription : nil)
            XCTAssertEqual(page.consoleLogs.count, count + (failure ? 1 : 0))
        }
    }

    private static let engineID = "6F1C2B9A-0D3E-8F5A-9B7C-1E2D3C4B5A69"
    private let alias = LoopbackProxyRules.alias(engineID: MacRemotePreviewTests.engineID)
    private var suiteName: String!
    private var defaults: UserDefaults!
    private var removed: [UUID] = []
    private var failRemoval: Set<UUID> = []
    private var sockets: [LocalSocket] = []
    private var proxies: [MacLoopbackProxy] = []

    override func setUp() async throws {
        try await super.setUp()
        suiteName = "koe-remote-preview-\(UUID().uuidString)"
        defaults = UserDefaults(suiteName: suiteName)
    }

    override func tearDown() async throws {
        for socket in sockets { socket.close() }
        for proxy in proxies { proxy.stop() }
        if let suiteName { UserDefaults().removePersistentDomain(forName: suiteName) }
        try await super.tearDown()
    }

    private func stores() -> MacRemotePreviewStores {
        MacRemotePreviewStores(defaults: defaults) { [unowned self] id in
            if self.failRemoval.contains(id) { throw CocoaError(.fileWriteNoPermission) }
            self.removed.append(id)
        }
    }

    private func url(_ text: String) throws -> URL { try XCTUnwrap(URL(string: text)) }

    private func load(_ text: String) throws -> RemotePreviewURL.Load {
        RemotePreviewURL.load(try url(text), engineID: Self.engineID)
    }

    // MARK: The URL a page loads

    func testTheEnginesLoopbackLoadsUnderItsAliasWithTheSamePortPathQueryAndFragment() throws {
        XCTAssertEqual(try load("http://localhost:3000/x/y?code=1&s=2#top"),
                       .tunnel(try url("http://\(alias):3000/x/y?code=1&s=2#top")))
        XCTAssertEqual(try load("http://localhost/"), .tunnel(try url("http://\(alias):80/")),
                       "no port is 80, which the engine does not admit: «port not served»")
        for form in ["127.0.0.1", "127.1", "[::1]", "0.0.0.0", "localhost.", "LOCALHOST", "[::ffff:127.0.0.1]",
                     "foo.localhost", "e-00000000-0000-0000-0000-000000000000.localhost", alias] {
            XCTAssertEqual(try load("http://\(form):5173/a?b#c"), .tunnel(try url("http://\(alias):5173/a?b#c")), form)
        }
    }

    func testTheAliasIsLowerCaseAndOneLabel() throws {
        guard case .tunnel(let aliased) = try load("http://localhost:8080/") else { return XCTFail("not aliased") }
        let host = try XCTUnwrap(aliased.host())
        XCTAssertEqual(host, host.lowercased())
        XCTAssertEqual(host.split(separator: ".").first?.count, 38)
    }

    func testHTTPSOfLoopbackIsItsOwnErrorAndAnythingElseLoadsAsItIs() throws {
        XCTAssertEqual(try load("https://localhost:5173/"), .httpsLoopback)
        XCTAssertEqual(try load("https://127.0.0.1/"), .httpsLoopback)
        for text in ["https://example.com/a?b#c", "http://192.0.2.10:3000/", "http://localhost.evil.com:3000/",
                     "about:blank", "data:text/html,hi", "file:///etc/hosts"] {
            XCTAssertEqual(try load(text), .direct(try url(text)), text)
        }
    }

    func testOnlyTheEnginesOwnAliasIsTheAliasAndTheBarShowsTheAgentsLocalhost() throws {
        XCTAssertTrue(RemotePreviewURL.isAlias(try url("http://\(alias):3000/x"), engineID: Self.engineID))
        XCTAssertTrue(RemotePreviewURL.isAlias(try url("http://\(alias.uppercased()):3000/"), engineID: Self.engineID))
        for text in ["http://localhost:3000/", "https://\(alias):3000/", "http://other.\(alias):3000/",
                     "http://e-00000000-0000-0000-0000-000000000000.localhost:3000/", "about:blank",
                     "https://example.com/"] {
            XCTAssertFalse(RemotePreviewURL.isAlias(try url(text), engineID: Self.engineID), text)
        }
        XCTAssertFalse(RemotePreviewURL.isAlias(nil, engineID: Self.engineID))

        XCTAssertEqual(RemotePreviewURL.shown(try url("http://\(alias):3000/cb?code=1#f"), engineID: Self.engineID),
                       try url("http://localhost:3000/cb?code=1#f"))
        XCTAssertEqual(RemotePreviewURL.shown(try url("https://example.com/"), engineID: Self.engineID),
                       try url("https://example.com/"))
    }

    // MARK: Stores

    func testEachEngineAndPageHasItsOwnStableStore() {
        let engine = UUID(), other = UUID(), session = UUID(), second = UUID()
        let id = MacRemotePreviewStores.identifier(engine: engine, session: session)
        XCTAssertEqual(id, MacRemotePreviewStores.identifier(engine: engine, session: session), "the same across launches")
        XCTAssertNotEqual(id, MacRemotePreviewStores.identifier(engine: other, session: session))
        XCTAssertNotEqual(id, MacRemotePreviewStores.identifier(engine: engine, session: second))
        XCTAssertNotEqual(id, MacRemotePreviewStores.identifier(engine: session, session: engine))
    }

    func testAPagesStoreGoesThroughTheProxyForLocalhostOnlyBeforeAnyLoad() {
        let stores = stores()
        let engine = UUID(), session = UUID()
        let store = stores.dataStore(engine: engine, session: session, proxyPort: 49_152,
                                     credential: .init(user: "koe-u", password: "p"))
        XCTAssertTrue(store.isPersistent)
        XCTAssertEqual(store.identifier, MacRemotePreviewStores.identifier(engine: engine, session: session))
        XCTAssertEqual(store.proxyConfigurations.count, 1)
        XCTAssertEqual(store.proxyConfigurations.first?.matchDomains, ["localhost"])
        XCTAssertEqual(stores.identifiers(of: engine), [store.identifier].compactMap { $0 })
    }

    func testForgettingAnEngineRemovesEveryStoreOfItsPagesAndNoOther() async {
        let stores = stores()
        let engine = UUID(), other = UUID()
        let credential = MacLoopbackProxy.Credential(user: "u", password: "p")
        let sessions = [UUID(), UUID(), UUID()]
        for session in sessions { _ = stores.dataStore(engine: engine, session: session, proxyPort: 1, credential: credential) }
        // A page opened again records its store once.
        _ = stores.dataStore(engine: engine, session: sessions[0], proxyPort: 2, credential: credential)
        let kept = stores.dataStore(engine: other, session: UUID(), proxyPort: 1, credential: credential)
        let expected = sessions.map { MacRemotePreviewStores.identifier(engine: engine, session: $0) }
        XCTAssertEqual(stores.identifiers(of: engine), expected)

        // Recorded across launches: a new instance over the same defaults sees them.
        let later = self.stores()
        await later.removeAll(of: engine)
        XCTAssertEqual(removed, expected)
        XCTAssertTrue(later.identifiers(of: engine).isEmpty)
        XCTAssertEqual(later.identifiers(of: other), [kept.identifier].compactMap { $0 })
    }

    func testAStoreStillInUseIsRemovedAtTheNextLaunch() async {
        let stores = stores()
        let engine = UUID(), session = UUID()
        let id = MacRemotePreviewStores.identifier(engine: engine, session: session)
        _ = stores.dataStore(engine: engine, session: session, proxyPort: 1, credential: .init(user: "u", password: "p"))
        failRemoval = [id]
        await stores.removeAll(of: engine)
        XCTAssertTrue(removed.isEmpty)
        XCTAssertTrue(stores.identifiers(of: engine).isEmpty)

        failRemoval = []
        await self.stores().removeLeftovers()
        XCTAssertEqual(removed, [id])
        await self.stores().removeLeftovers()
        XCTAssertEqual(removed, [id], "removed once")
    }

    // MARK: The proxy follows the engine

    private final class ContextState {
        var engineID: String? = MacRemotePreviewTests.engineID
        var usable = true
        var offers = true
    }

    private final class Dials: @unchecked Sendable {
        private let lock = NSLock()
        private var _ports: [UInt16] = []
        var ports: [UInt16] { lock.withLock { _ports } }
        func dial(_ port: UInt16) throws -> any EngineBridgeStream {
            lock.withLock { _ports.append(port) }
            // The engine admits nothing on the port: enough to see the dial and its refusal.
            throw EngineTunnelError.refused(status: 403)
        }
    }

    private func context(_ state: ContextState, _ dials: Dials) -> HostDeviceContext {
        var context = HostDeviceContext()
        context.engineID = { state.engineID }
        context.tunnelsUsable = { state.usable }
        context.offersLoopbackTunnel = { state.offers }
        context.openTunnel = { try dials.dial($0) }
        return context
    }

    /// Sends a `CONNECT` to the alias with `credential` and returns the answer's status.
    private func ask(_ port: UInt16, _ credential: MacLoopbackProxy.Credential, target: UInt16 = 5173) throws -> Int? {
        let socket = try XCTUnwrap(LocalSocket.connect(port: port, family: .ipv4))
        sockets.append(socket)
        let authorization = Data("\(credential.user):\(credential.password)".utf8).base64EncodedString()
        let request = "CONNECT \(alias):\(target) HTTP/1.1\r\nHost: \(alias):\(target)\r\n"
            + "Proxy-Authorization: Basic \(authorization)\r\n\r\n"
        XCTAssertTrue(socket.send(Data(request.utf8)))
        var head = Data()
        var byte = [UInt8](repeating: 0, count: 1)
        while !(head.count >= 4 && head.suffix(4) == Data("\r\n\r\n".utf8)) {
            guard recv(socket.fd, &byte, 1, 0) == 1 else { return nil }
            head.append(byte[0])
        }
        let line = String(decoding: head, as: UTF8.self).split(separator: "\r\n").first ?? ""
        let parts = line.split(separator: " ")
        return parts.count >= 2 ? Int(parts[1]) : nil
    }

    /// As in a browser on the engine's computer, a page reaches its alias while it is open,
    /// whatever its main frame shows: only its engine's state and the page's credential count.
    func testAPageTunnelsItsAliasWhileOpenAndItsEngineIsUsable() async throws {
        let proxy = MacLoopbackProxy()
        proxies.append(proxy)
        let preview = MacRemotePreview(proxy: proxy, stores: stores())
        var refusals: [(UUID, MacLoopbackProxy.Refusal)] = []
        preview.onRefusal = { refusals.append(($0, $1)) }
        let engine = UUID(), session = UUID()
        let state = ContextState(), dials = Dials()

        let none = await preview.openPage(engine: engine, session: session)
        XCTAssertNil(none, "no page before the engine's welcome")
        preview.follow(engine: engine, context: context(state, dials), label: "test")
        XCTAssertTrue(proxy.isEngineAvailable(engine))
        let page = try await XCTUnwrapAsync(await preview.openPage(engine: engine, session: session))
        XCTAssertEqual(page.id, MacRemotePreviewStores.identifier(engine: engine, session: session))
        XCTAssertEqual(page.dataStore.proxyConfigurations.count, 1)
        let port = try await proxy.start()

        // Dialled from the start, and the engine's refusal comes back on the main actor.
        XCTAssertEqual(try ask(port, page.credential), 502)
        XCTAssertEqual(dials.ports, [5173])
        try await waitUntil(5, "the refusal reaches the page") { !refusals.isEmpty }
        XCTAssertEqual(refusals.first?.0, page.id)
        XCTAssertEqual(refusals.first?.1, .portNotServed(5173))

        // The connection drops (or the engine revokes the Mac): refused as offline until it is back.
        state.usable = false
        preview.follow(engine: engine, context: context(state, dials), label: "test")
        XCTAssertFalse(proxy.isEngineAvailable(engine))
        XCTAssertEqual(try ask(port, page.credential), 502)
        try await waitUntil(5, "offline") { refusals.last?.1 == .engineOffline }
        XCTAssertEqual(dials.ports, [5173])
        state.usable = true
        preview.follow(engine: engine, context: context(state, dials), label: "test")
        XCTAssertTrue(proxy.isEngineAvailable(engine))

        // An engine without `localhost_tunnel` lets no tunnel in either.
        state.offers = false
        preview.follow(engine: engine, context: context(state, dials), label: "test")
        XCTAssertFalse(proxy.isEngineAvailable(engine))
        state.offers = true
        preview.follow(engine: engine, context: context(state, dials), label: "test")

        // Forgotten: its credentials no longer let anything in, and its stores go.
        await preview.forget(engine: engine)
        XCTAssertFalse(proxy.isEngineAvailable(engine))
        XCTAssertEqual(try ask(port, page.credential), 407)
        XCTAssertEqual(removed, [page.id])
        XCTAssertTrue(preview.pages(of: engine).isEmpty)
        let after = await preview.openPage(engine: engine, session: session)
        XCTAssertNil(after, "no page for a forgotten engine")
    }

    func testAClosedPagesCredentialNoLongerGetsIn() async throws {
        let proxy = MacLoopbackProxy()
        proxies.append(proxy)
        let preview = MacRemotePreview(proxy: proxy, stores: stores())
        let engine = UUID()
        preview.follow(engine: engine, context: context(ContextState(), Dials()), label: "test")
        let page = try await XCTUnwrapAsync(await preview.openPage(engine: engine, session: UUID()))
        let port = try await proxy.start()
        XCTAssertEqual(try ask(port, page.credential), 502)
        preview.closePage(page.id)
        XCTAssertEqual(try ask(port, page.credential), 407)
        XCTAssertTrue(removed.isEmpty, "the store stays for the next time the page opens")
    }

    // MARK: The page in the Web tab

    func testTheMainFrameLoadsTheEnginesLoopbackOnlyUnderItsAlias() throws {
        func decide(_ text: String) throws -> RemotePreviewURL.MainFrame {
            RemotePreviewURL.mainFrame(try url(text), engineID: Self.engineID)
        }
        XCTAssertEqual(try decide("http://\(alias):5173/app"), .allow(tunnels: true))
        // A link, a script, a server's redirect or another site's OAuth callback to localhost.
        XCTAssertEqual(try decide("http://localhost:3000/callback?code=1#done"),
                       .redirect(try url("http://\(alias):3000/callback?code=1#done")))
        XCTAssertEqual(try decide("http://127.0.0.1:8080/"), .redirect(try url("http://\(alias):8080/")))
        XCTAssertEqual(try decide("http://[::1]/"), .redirect(try url("http://\(alias):80/")))
        XCTAssertEqual(try decide("http://e-0000.localhost:3000/"), .redirect(try url("http://\(alias):3000/")),
                       "another engine's alias is loopback, so this engine's")
        // Off loopback: as it is.
        XCTAssertEqual(try decide("https://example.com/"), .allow(tunnels: false))
        XCTAssertEqual(try decide("about:blank"), .allow(tunnels: false))
        XCTAssertEqual(try decide("data:text/html,hi"), .allow(tunnels: false))
        // Never loaded: as it is it would reach this Mac's own loopback.
        XCTAssertEqual(try decide("https://localhost:3000/"), .refuse(.httpsLoopback))
        XCTAssertEqual(try decide("https://\(alias):3000/"), .refuse(.httpsLoopback))
    }

    func testARemotePageLoadsInItsOwnStoreThroughTheProxyAndALocalPageAsBefore() async throws {
        let proxy = MacLoopbackProxy()
        proxies.append(proxy)
        let preview = MacRemotePreview(proxy: proxy, stores: stores())
        let engine = UUID(), session = UUID()
        let dials = Dials()
        preview.follow(engine: engine, context: context(ContextState(), dials), label: "test")
        let opened = try await XCTUnwrapAsync(await preview.openPage(engine: engine, session: session))
        let port = try await proxy.start()

        let local = MacWebPage(url: try url("about:blank"))
        XCTAssertNil(local.tunnel)
        XCTAssertTrue(local.webView.configuration.websiteDataStore.proxyConfigurations.isEmpty, "no proxy")
        XCTAssertFalse(local.isTunnelled)
        local.tearDown()

        let page = MacWebPage(url: try url("about:blank"), tunnel: MacWebPageTunnel(page: opened, preview: preview))
        XCTAssertEqual(page.webView.configuration.websiteDataStore.proxyConfigurations.count, 1)
        XCTAssertFalse(page.isTunnelled, "about:blank is not the alias")

        // Its credential reaches the alias while it is open, whatever it shows.
        XCTAssertEqual(try ask(port, opened.credential), 502)
        XCTAssertEqual(dials.ports, [5173])

        // Closed: its credential no longer gets in.
        page.tearDown()
        XCTAssertEqual(try ask(port, opened.credential), 407)
    }

    func testARemoteEnginesPageIsNeverMadeWithoutItsTunnel() throws {
        let pages = MacWebPages()
        let session = UUID()
        var shown: [UUID] = []
        let sinks = MacWebSinks(pages: pages, tunnel: { _ in nil }) { id, _, _, _ in shown.append(id) }
        let aliased = try url("http://\(alias):5173/")
        sinks.presentWebView(sessionId: session, url: aliased, agentURL: try url("http://localhost:5173/"),
                             title: nil, presentation: nil)
        XCTAssertNil(pages.page(for: session))
        XCTAssertTrue(shown.isEmpty)
    }

    func testForgettingAnEngineClosesOnlyItsPages() async throws {
        let proxy = MacLoopbackProxy()
        proxies.append(proxy)
        let preview = MacRemotePreview(proxy: proxy, stores: stores())
        let engine = UUID(), other = UUID()
        preview.follow(engine: engine, context: context(ContextState(), Dials()), label: "test")
        preview.follow(engine: other, context: context(ContextState(), Dials()), label: "test")
        let pages = MacWebPages()
        let mine = UUID(), theirs = UUID(), local = UUID()
        for (session, key) in [(mine, engine), (theirs, other)] {
            let opened = try await XCTUnwrapAsync(await preview.openPage(engine: key, session: session))
            pages.show(try url("about:blank"), for: session, tunnel: MacWebPageTunnel(page: opened, preview: preview))
        }
        pages.show(try url("about:blank"), for: local)

        pages.closeAll(ofEngine: engine)

        XCTAssertNil(pages.page(for: mine))
        XCTAssertNotNil(pages.page(for: theirs))
        XCTAssertNotNil(pages.page(for: local))
        XCTAssertTrue(preview.pages(of: engine).isEmpty, "its proxy client went with it")
        XCTAssertEqual(preview.pages(of: other).count, 1)
        pages.close(theirs)
        pages.close(local)
    }

    // MARK: The page's error

    func testTheProxysRefusalChoosesThePagesError() {
        XCTAssertEqual(LoopbackPreviewError(MacLoopbackProxy.Refusal.portNotServed(8765)), .portNotServed(8765))
        XCTAssertEqual(LoopbackPreviewError(MacLoopbackProxy.Refusal.tooManyConnections), .tooManyConnections)
        XCTAssertEqual(LoopbackPreviewError(MacLoopbackProxy.Refusal.engineOffline), .engineOffline)
    }

    /// The main frame on the alias failed and the proxy refused its port: the error page says
    /// why, whichever came first, with the port's number.
    func testAMainFrameThatDidNotLoadShowsTheRefusalOfItsTunnel() throws {
        let page = try url("http://\(alias):5173/app")
        var first = RemotePageError()
        first.navigating(to: page, onAlias: true)
        first.tunnelRefused(.portNotServed(5173))
        XCTAssertNil(first.error, "the main frame may still load")
        first.mainFrameFailed()
        XCTAssertEqual(first.error, .portNotServed(5173))
        XCTAssertEqual(first.retryURL, page, "reloading loads the page that failed")

        var second = RemotePageError()
        second.navigating(to: page, onAlias: true)
        second.mainFrameFailed()
        XCTAssertNil(second.error)
        second.tunnelRefused(.tooManyConnections)
        XCTAssertEqual(second.error, .tooManyConnections)

        var offline = RemotePageError()
        offline.navigating(to: page, onAlias: true)
        offline.tunnelRefused(.engineOffline)
        offline.mainFrameFailed()
        XCTAssertEqual(offline.error, .engineOffline)
    }

    /// A refused WebSocket, image or API port of a page on screen is not the page's error, nor is
    /// another port's refusal or a page off the alias.
    func testOnlyTheMainFramesOwnFailureShowsAnError() throws {
        var onScreen = RemotePageError()
        onScreen.navigating(to: try url("http://\(alias):5173/"), onAlias: true)
        onScreen.committed()
        onScreen.tunnelRefused(.portNotServed(5174))
        onScreen.tunnelRefused(.tooManyConnections)
        XCTAssertNil(onScreen.error)

        var otherPort = RemotePageError()
        otherPort.navigating(to: try url("http://\(alias):5173/"), onAlias: true)
        otherPort.tunnelRefused(.portNotServed(3001))
        otherPort.mainFrameFailed()
        XCTAssertNil(otherPort.error, "the API's port, not the page's")

        var noPort = RemotePageError()
        noPort.navigating(to: try url("http://\(alias)/"), onAlias: true)
        noPort.tunnelRefused(.portNotServed(80))
        noPort.mainFrameFailed()
        XCTAssertEqual(noPort.error, .portNotServed(80), "a URL without a port is port 80")

        var away = RemotePageError()
        away.navigating(to: try url("https://example.com/"), onAlias: false)
        away.tunnelRefused(.engineOffline)
        away.mainFrameFailed()
        XCTAssertNil(away.error)
        XCTAssertNil(away.retryURL)
    }

    /// A new navigation or a committed document takes the error page away.
    func testANewNavigationOrACommitClearsTheError() throws {
        let page = try url("http://\(alias):5173/")
        var state = RemotePageError()
        state.navigating(to: page, onAlias: true)
        state.tunnelRefused(.engineOffline)
        state.mainFrameFailed()
        XCTAssertNotNil(state.error)
        state.navigating(to: page, onAlias: true)
        XCTAssertNil(state.error)
        state.refused(try url("https://localhost:8443/"), .httpsLoopback)
        XCTAssertEqual(state.error, .httpsLoopback)
        XCTAssertEqual(state.retryURL, try url("https://localhost:8443/"))
        state.committed()
        XCTAssertNil(state.error)
    }

    /// An engine without `localhost_tunnel` says so; the proxy is not even asked.
    func testOnlyAnEngineThatOffersTunnelsLetsItsPagesTunnel() {
        let preview = MacRemotePreview(proxy: MacLoopbackProxy(), stores: stores())
        let engine = UUID(), old = UUID(), unknown = UUID()
        let oldState = ContextState()
        oldState.offers = false
        preview.follow(engine: engine, context: context(ContextState(), Dials()), label: "test")
        preview.follow(engine: old, context: context(oldState, Dials()), label: "test")

        XCTAssertTrue(preview.offersTunnel(engine))
        XCTAssertFalse(preview.offersTunnel(old))
        XCTAssertFalse(preview.offersTunnel(unknown))
        preview.drop(engine: engine)
        XCTAssertFalse(preview.offersTunnel(engine))
    }

    /// The proxy's refusal reaches the page whose client it is, and no other.
    func testARefusalFindsItsPage() async throws {
        let proxy = MacLoopbackProxy()
        proxies.append(proxy)
        let preview = MacRemotePreview(proxy: proxy, stores: stores())
        let engine = UUID()
        preview.follow(engine: engine, context: context(ContextState(), Dials()), label: "test")
        let pages = MacWebPages()
        let session = UUID(), local = UUID()
        let opened = try await XCTUnwrapAsync(await preview.openPage(engine: engine, session: session))
        pages.show(try url("about:blank"), for: session, tunnel: MacWebPageTunnel(page: opened, preview: preview))
        pages.show(try url("about:blank"), for: local)

        XCTAssertTrue(pages.page(ofTunnel: opened.id) === pages.page(for: session))
        XCTAssertNil(pages.page(ofTunnel: UUID()))
        XCTAssertNil(pages.page(for: local)?.previewError)
        pages.close(session)
        pages.close(local)
    }
}

/// `XCTUnwrap` of a value computed asynchronously.
@MainActor
private func XCTUnwrapAsync<T>(_ value: @autoclosure () async throws -> T?, file: StaticString = #filePath,
                               line: UInt = #line) async throws -> T {
    let unwrapped = try await value()
    return try XCTUnwrap(unwrapped, file: file, line: line)
}
