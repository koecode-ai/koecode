// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import WebKit
import XCTest
@testable import iOS

@MainActor
final class WebPreviewInsetsTests: XCTestCase {
    private final class Navigation: NSObject, WKNavigationDelegate {
        var loaded: (() -> Void)?
        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { loaded?() }
    }

    func testSessionPreviewsSurviveSwitchingUntilClosed() throws {
        let identity = try ScreenshotDemo.makeCertificateService().identityCreatingIfAbsent(commonName: "KoeCode test", hasPairings: false)
        let host = HostConnection(configuration: .init(primary: EngineTCPEndpoint(host: "127.0.0.1", port: 1),
            identity: EngineDeviceIdentity(identity), trust: .pinned(Data()), client: HostConnection.deviceClientInfo()),
            appState: nil)
        let first = ObservedSession(id: UUID())
        let second = ObservedSession(id: UUID())
        let original = first.preview(on: host)
        original.view = WKWebView()
        original.state.pageTitle = "First"
        XCTAssertNil(second.preview(on: host).state.pageTitle)
        XCTAssertTrue(first.preview(on: host).view === original.view)
        first.sync(from: SessionSnapshot(id: first.id))
        XCTAssertFalse(first.preview(on: host) === original)
    }

    func testExplicitRequestAfterUserNavigation() async throws {
        let app = AppState()
        let id = UUID()
        app.upsertSession(SessionSnapshot(id: id))
        let sinks = IOSDeviceSinks(appState: app, endVoice: { _ in false })
        let web = HostDeviceRPCs(offersLoopbackTunnel: nil, setWebView: { _, _ in }, selectSession: { _ in })
        web.sinks = sinks
        let state = WebViewState()
        WebViewRegistry.shared.register(sessionId: id, state: state)
        defer { WebViewRegistry.shared.unregister(sessionId: id, state: state) }
        var loads = [URL]()
        state.loadURL = { loads.append($0) }
        let url = try XCTUnwrap(URL(string: "http://localhost:4221/faq"))
        for _ in 0..<2 {
            state.currentURL = URL(string: "http://localhost:4221/other")
            _ = try await web.openWebview(sessionId: id, url: EngineDeviceURL(raw: url.absoluteString, url: url),
                                          title: nil, presentation: nil)
        }
        XCTAssertEqual(loads, [url, url])
    }

    func testFinishedDocumentSurvivesForegroundDisconnect() throws {
        let url = try XCTUnwrap(URL(string: "http://localhost:5173/form"))
        let state = WebViewState()
        var mirror = EngineLoopbackMirror.Snapshot()
        mirror.conditions.engineOffersTunnel = true
        mirror.isActive = true
        mirror.admittedPorts = [5173]
        mirror.listeningPorts = [5173]
        var actions = [String]()
        state.loadURL = { _ in actions.append("load") }
        state.unloadPage = { actions.append("unload") }
        state.setForeground(true, mirror: mirror)
        XCTAssertEqual(state.loopbackGate.navigate(to: url, mirror: mirror), .allow)
        state.documentFinished()
        var rule = BackgroundConnectionRule()
        let now = ContinuousClock.now
        XCTAssertNil(rule.scene(inBackground: true, start: now))
        state.updatePresence(.background, available: rule.keepsPreview, mirror: mirror)
        XCTAssertNil(rule.tick(now + .seconds(4)))
        XCTAssertEqual(rule.scene(inBackground: false), .wakeRetries)
        state.updatePresence(.active, available: rule.keepsPreview, mirror: mirror)
        XCTAssertEqual(actions, [])
        var offline = mirror
        offline.conditions.tunnelsReady = false
        state.mirrorChanged(offline)
        XCTAssertFalse(state.loopbackGate.isWaiting)
        state.mirrorChanged(mirror)
        XCTAssertEqual(actions, [])
        XCTAssertNil(rule.scene(inBackground: true, start: now + .seconds(5)))
        XCTAssertEqual(rule.expire(), .letGo)
        state.updatePresence(.background, available: rule.keepsPreview, mirror: mirror)
        XCTAssertEqual(actions, ["unload"])
        XCTAssertEqual(rule.scene(inBackground: false), .bringUp)
        state.updatePresence(.active, available: rule.keepsPreview, mirror: mirror)
        XCTAssertEqual(actions, ["unload", "load"])
    }

    func testVoiceBackgroundOpenAndResumeAfterDisconnect() throws {
        let url = try XCTUnwrap(URL(string: "http://localhost:49471/index"))
        let state = WebViewState()
        var mirror = EngineLoopbackMirror.Snapshot()
        mirror.conditions.engineOffersTunnel = true
        mirror.isActive = true
        mirror.admittedPorts = [49471]
        mirror.listeningPorts = [49471]
        var requests = [URL]()
        state.loadURL = { [weak state] page in
            state?.request(page, mirror: mirror) { requests.append($0) }
        }
        var unloads = 0
        state.unloadPage = { unloads += 1 }
        state.setForeground(false, mirror: mirror)
        state.loadURL?(url)
        XCTAssertTrue(state.loopbackGate.isWaiting)
        XCTAssertTrue(requests.isEmpty)
        state.setForeground(true, mirror: mirror)
        XCTAssertEqual(requests, [url])
        XCTAssertEqual(state.loopbackGate.navigate(to: url, mirror: mirror), .allow)
        state.setForeground(false, mirror: mirror)
        XCTAssertEqual(unloads, 1)
        state.currentURL = URL(string: "about:blank")
        mirror.isActive = false
        state.setForeground(true, mirror: mirror)
        state.retryPage()
        XCTAssertTrue(state.loopbackGate.isWaiting)
        XCTAssertEqual(requests, [url])
        mirror.isActive = true
        state.mirrorChanged(mirror)
        state.mirrorChanged(mirror)
        XCTAssertEqual(requests, [url, url])
        state.retryPage()
        XCTAssertEqual(requests, [url, url, url])
        XCTAssertEqual(state.loopbackGate.navigate(to: url, mirror: mirror), .allow)
        XCTAssertFalse(state.loopbackGate.isWaiting)
        let web = WKWebView()
        state.contentProcessTerminated(web)
        XCTAssertEqual(requests.count, 4)
        state.contentProcessTerminated(web)
        XCTAssertFalse(state.loopbackGate.isWaiting)
        XCTAssertEqual(requests.count, 4)
        XCTAssertNotNil(state.lastLoadError)
        state.retryPage()
        XCTAssertEqual(requests.count, 5)
    }

    func testStatusBar() async throws {
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        for style in [UIUserInterfaceStyle.light, .dark] {
            for cover in [false, true] {
                let window = UIWindow(windowScene: scene)
                let controller = UIViewController()
                let web = PreviewWebView(frame: .zero, configuration: WKWebViewConfiguration())
                web.fillsScreen = true
                web.obscuredBottom = 80
                web.backgroundColor = .systemBackground
                controller.view = web
                window.rootViewController = controller
                window.overrideUserInterfaceStyle = style
                window.isHidden = false
                defer { window.isHidden = true }
                window.layoutIfNeeded()
                let navigation = Navigation()
                web.navigationDelegate = navigation
                let html = """
                <!doctype html><meta name="viewport" content="width=device-width,initial-scale=1\(cover ? ",viewport-fit=cover" : "")">
                <style>
                :root{color-scheme:light dark;background:#cbe9ff;color:#102546}
                @media(prefers-color-scheme:dark){:root{background:#193458;color:white}}
                body{margin:0;text-align:center;font:20px/2 system-ui}
                h1{margin:0;font:700 26px/1.6 system-ui}
                </style><h1>Inicio de la página</h1><main></main>
                <script>for(let i=1;i<=80;i++)document.querySelector("main").append(Object.assign(document.createElement("div"),{textContent:"Fila "+i}));</script>
                """
                await withCheckedContinuation { continuation in
                    navigation.loaded = { continuation.resume() }
                    web.loadHTMLString(html, baseURL: nil)
                }
                withExtendedLifetime(navigation) {}
                let top = window.safeAreaInsets.top
                XCTAssertGreaterThan(top, 0)
                for (name, offset) in [("start", 0), ("middle", 1400), ("back", 0)] {
                    _ = try await web.callAsyncJavaScript("""
                        if (move) window.scrollTo(0, y)
                        await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))
                        """, arguments: ["move": name != "start", "y": offset], in: nil, contentWorld: .page)
                    let image = UIGraphicsImageRenderer(bounds: window.bounds).image { _ in
                        window.drawHierarchy(in: window.bounds, afterScreenUpdates: true)
                    }
                    let shot = XCTAttachment(image: image)
                    shot.name = (style == .light ? "light-" : "dark-") + (cover ? "cover-" : "normal-") + name
                    shot.lifetime = .keepAlways
                    add(shot)
                    XCTAssertEqual(-web.scrollView.contentOffset.y, top - CGFloat(offset), accuracy: 1, shot.name ?? "")
                }
            }
        }
    }
}
