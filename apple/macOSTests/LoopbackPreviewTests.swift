// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import WebKit
import XCTest
@testable import KoeCode

/// The web preview of the iPhone and the iPad over the engine's port mirror: the URL it loads
/// for the agent's, `webview.open` and `webview.navigate` without a resolver, the error page it
/// chooses from the mirror's structured state, the reload when the engine's list brings the
/// port, the previews that hold the mirror, and the website data kept per engine.
@MainActor
final class LoopbackPreviewTests: XCTestCase {
    // MARK: The URL the device loads

    func testOnlyTheLoopbackFormsTheMirrorDoesNotHoldBecomeLocalhost() throws {
        let rows: [(String, String)] = [
            ("http://0.0.0.0:5173/a/b?x=1&y=2#top", "http://localhost:5173/a/b?x=1&y=2#top"),
            ("http://[::]:3000/x", "http://localhost:3000/x"),
            ("http://127.0.0.2:8080/", "http://localhost:8080/"),
            ("http://127.1:8080/", "http://localhost:8080/"),
            ("http://[::ffff:127.0.0.1]:5173/", "http://localhost:5173/"),
            ("https://0.0.0.0:8443/login", "https://localhost:8443/login"),
            ("http://0.0.0.0/", "http://localhost/"),
            // As they are.
            ("http://localhost:5173/x?q=1", "http://localhost:5173/x?q=1"),
            ("http://LOCALHOST:5173/", "http://LOCALHOST:5173/"),
            ("http://127.0.0.1:5173/", "http://127.0.0.1:5173/"),
            ("http://[::1]:5173/", "http://[::1]:5173/"),
            ("http://app.localhost:5173/", "http://app.localhost:5173/"),
            ("https://example.com/", "https://example.com/"),
            ("http://192.168.1.10:5173/", "http://192.168.1.10:5173/"),
            ("http://127.0.0.1.nip.io:5173/", "http://127.0.0.1.nip.io:5173/"),
            ("about:blank", "about:blank"),
        ]
        for (agent, loaded) in rows {
            let url = try XCTUnwrap(URL(string: agent))
            XCTAssertEqual(LoopbackHost.mirrorable(url).absoluteString, loaded, agent)
        }
    }

    // MARK: webview.open and webview.navigate

    private func rpcs(offers: Bool?) -> (HostDeviceRPCs, PreviewSinks, KeptWebViews) {
        let sinks = PreviewSinks()
        let kept = KeptWebViews()
        let rpcs = HostDeviceRPCs(offersLoopbackTunnel: offers.map { value in { value } },
                                  setWebView: { _, webView in kept.webViews.append(webView) },
                                  selectSession: { _ in })
        rpcs.sinks = sinks
        return (rpcs, sinks, kept)
    }

    private func deviceURL(_ raw: String) throws -> EngineDeviceURL {
        EngineDeviceURL(raw: raw, url: try XCTUnwrap(URL(string: raw)))
    }

    func testOpenLoadsTheAgentsURLAsItIsAndReturnsIt() async throws {
        let (rpcs, sinks, kept) = rpcs(offers: true)
        let session = UUID()
        let opened = try await rpcs.openWebview(sessionId: session, url: try deviceURL("http://localhost:5173/x?a=1"),
                                                title: "Vite", presentation: "split")
        XCTAssertEqual(opened.url, "http://localhost:5173/x?a=1")
        XCTAssertEqual(sinks.presented.map(\.url.absoluteString), ["http://localhost:5173/x?a=1"])
        XCTAssertEqual(sinks.presented.map(\.agentURL.absoluteString), ["http://localhost:5173/x?a=1"])
        XCTAssertEqual(kept.webViews.map(\.url), ["http://localhost:5173/x?a=1"])
    }

    func testOpenOfZeroAddressLoadsLocalhostAndTheEngineKeepsTheAgentsURL() async throws {
        let (rpcs, sinks, kept) = rpcs(offers: true)
        let opened = try await rpcs.openWebview(sessionId: UUID(), url: try deviceURL("http://0.0.0.0:5173/a?b=c"),
                                                title: nil, presentation: nil)
        XCTAssertEqual(opened.url, "http://localhost:5173/a?b=c")
        XCTAssertEqual(sinks.presented.first?.url.absoluteString, "http://localhost:5173/a?b=c")
        XCTAssertEqual(sinks.presented.first?.agentURL.absoluteString, "http://0.0.0.0:5173/a?b=c")
        XCTAssertEqual(kept.webViews.map(\.url), ["http://0.0.0.0:5173/a?b=c"])
    }

    func testOpenDrivesAnExistingPageOnceForEveryRequest() async throws {
        let (rpcs, sinks, _) = rpcs(offers: true)
        let session = UUID()
        let view = PreviewWebView()
        sinks.webViews[session] = view
        let requests = ["http://localhost:4221/faq#connection", "http://localhost:4221/pro-success-es",
                        "http://localhost:4221/pro-success-es"]
        for url in requests {
            _ = try await rpcs.openWebview(sessionId: session, url: deviceURL(url), title: nil, presentation: nil)
        }
        XCTAssertEqual(view.loaded.map(\.absoluteString), requests)
    }

    func testNavigateLoadsTheURLAsItIsAndReturnsIt() async throws {
        let (rpcs, sinks, _) = rpcs(offers: true)
        let session = UUID()
        let webView = PreviewWebView()
        sinks.webViews[session] = webView
        let navigated = try await rpcs.navigateWebview(sessionId: session, url: try deviceURL("http://[::]:3000/y"),
                                                       navAction: nil)
        XCTAssertEqual(navigated.url, "http://localhost:3000/y")
        XCTAssertEqual(webView.loaded.map(\.absoluteString), ["http://localhost:3000/y"])
        let direct = try await rpcs.navigateWebview(sessionId: session, url: try deviceURL("http://127.0.0.1:3000/z"),
                                                    navAction: nil)
        XCTAssertEqual(direct.url, "http://127.0.0.1:3000/z")
    }

    /// An engine without `localhost_tunnel`: the preview opens (it shows «Update the engine»)
    /// and the agent is told `unavailable`; a page that is not loopback opens.
    func testWithoutTheTunnelALoopbackPageIsUnavailable() async throws {
        let (rpcs, sinks, _) = rpcs(offers: false)
        let session = UUID()
        do {
            _ = try await rpcs.openWebview(sessionId: session, url: try deviceURL("http://localhost:5173/"),
                                           title: nil, presentation: nil)
            XCTFail("a page of the engine's localhost needs localhost_tunnel")
        } catch let error as RPCError {
            XCTAssertEqual(error.code, .unavailable)
            XCTAssertEqual(error.message, HostDeviceRPCs.engineWithoutTunnelMessage)
        }
        XCTAssertEqual(sinks.presented.count, 1, "the preview shows the page that asks to update the engine")
        do {
            _ = try await rpcs.navigateWebview(sessionId: session, url: try deviceURL("http://0.0.0.0:5173/"),
                                               navAction: nil)
            XCTFail("navigating to the engine's localhost needs localhost_tunnel too")
        } catch let error as RPCError {
            XCTAssertEqual(error.code, .unavailable)
        }
        let other = try await rpcs.openWebview(sessionId: session, url: try deviceURL("https://example.com/"),
                                               title: nil, presentation: nil)
        XCTAssertEqual(other.url, "https://example.com/")
    }

    /// The Mac with its local engine is the engine's computer: its localhost is the engine's.
    func testOnTheEnginesOwnComputerEveryURLLoadsAsItIs() async throws {
        let (rpcs, _, _) = rpcs(offers: nil)
        let opened = try await rpcs.openWebview(sessionId: UUID(), url: try deviceURL("http://0.0.0.0:5173/"),
                                                title: nil, presentation: nil)
        XCTAssertEqual(opened.url, "http://0.0.0.0:5173/")
    }

    // MARK: Links

    /// A link of a remote engine (a process's URL, the terminal, the chat): a page of the
    /// engine's computer opens in the preview, as the preview loads it; anything else in the
    /// system browser as it is. With or without `localhost_tunnel`: without it the preview says
    /// the engine must be updated, which the system browser could not.
    func testALinkToTheEnginesComputerOpensInThePreview() throws {
        let rows: [(link: String, destination: String?)] = [
            ("http://localhost:3000", "http://localhost:3000"),
            ("http://127.0.0.1:5173/x?a=1#top", "http://127.0.0.1:5173/x?a=1#top"),
            ("http://[::1]:5173/", "http://[::1]:5173/"),
            ("https://localhost:8443/", "https://localhost:8443/"),
            ("http://app.localhost:5173/", "http://app.localhost:5173/"),
            ("http://0.0.0.0:5173/a", "http://localhost:5173/a"),
            ("http://127.0.0.2:4000/", "http://localhost:4000/"),
            ("http://[::]:8080/", "http://localhost:8080/"),
            ("https://example.com/docs", nil),
            ("http://192.168.1.10:5173/", nil),
            ("http://mac.local:5173/", nil),
            ("http://127.0.0.1.nip.io:5173/", nil),
            ("mailto:someone@example.com", nil),
            ("file:///tmp/a.html", nil),
        ]
        for offers in [true, false] {
            let (rpcs, _, _) = rpcs(offers: offers)
            for row in rows {
                let url = try XCTUnwrap(URL(string: row.link))
                let expected: HostDeviceRPCs.LinkDestination = try row.destination
                    .map { .preview(try XCTUnwrap(URL(string: $0))) } ?? .browser(url)
                XCTAssertEqual(rpcs.linkDestination(url), expected, "\(row.link), tunnel \(offers)")
            }
        }
    }

    /// On the engine's own computer its localhost is this one's: every link goes to the system
    /// browser as it is.
    func testOnTheEnginesOwnComputerEveryLinkGoesToTheBrowser() throws {
        let (rpcs, _, _) = rpcs(offers: nil)
        for raw in ["http://localhost:3000", "http://0.0.0.0:5173/", "https://example.com/"] {
            let url = try XCTUnwrap(URL(string: raw))
            XCTAssertEqual(rpcs.linkDestination(url), .browser(url), raw)
        }
    }

    // MARK: The error page

    private typealias Snapshot = EngineLoopbackMirror.Snapshot

    private static let page = URL(string: "http://localhost:5173/app")!
    private static let blank = URL(string: "about:blank")!

    /// The mirror with every condition held for `mainFrame`, the engine's list and what listens.
    private func mirror(mainFrame: URL? = page, offers: Bool? = true, active: Bool = true,
                        admitted: [UInt16]? = [5173], listening: Set<UInt16>? = nil,
                        busy: Set<UInt16> = [], newlyAdmitted: Set<UInt16> = []) -> Snapshot {
        let conditions = EngineLoopbackMirror.Conditions(previewOnScreen: active, foreground: true, mainFrame: mainFrame,
                                                         connectionUsable: true, engineOffersTunnel: offers)
        let listens = listening ?? Set(admitted ?? []).subtracting(busy)
        return Snapshot(conditions: conditions, isActive: conditions.hold, admittedPorts: admitted,
                        mirroredPorts: admitted ?? [], listeningPorts: conditions.hold ? listens : [],
                        busyPorts: conditions.hold ? busy : [], newlyAdmitted: newlyAdmitted)
    }

    /// The preview's web view as `WebViewRepresentable` drives the gate: every navigation of the
    /// main frame goes through `navigate` (its policy), an unload loads the empty document, and a
    /// load the gate gives back is a navigation again.
    private struct GatedWebView {
        var gate = LoopbackPreviewGate()
        /// The navigation asked for whose policy WebKit has not asked yet.
        var requested: URL?
        /// The document the web view shows.
        var document: URL?

        mutating func load(_ url: URL) { requested = url }

        /// WebKit asks for the policy of the navigation asked for.
        mutating func decide(_ mirror: Snapshot) {
            guard let url = requested else { return }
            requested = nil
            if gate.navigate(to: url, mirror: mirror) == .allow { document = url }
        }

        /// The view's `onChange` of the mirror's snapshot (`WebViewState.mirrorChanged`).
        mutating func mirrorChanged(_ mirror: Snapshot) {
            switch gate.mirrorChanged(mirror) {
            case .load(let page):
                load(page)
                decide(mirror)
            case .unload:
                // `stopLoading`, then the empty document.
                requested = nil
                load(LoopbackPreviewTests.blank)
                decide(mirror)
            case nil:
                break
            }
        }
    }

    func testTheErrorIsChosenFromTheMirrorsStatus() {
        XCTAssertEqual(LoopbackPreviewError(.engineWithoutTunnel), .engineNeedsUpdate)
        XCTAssertEqual(LoopbackPreviewError(.busyOnDevice(5173)), .portBusyOnDevice(5173))
        XCTAssertEqual(LoopbackPreviewError(.notAdmitted(5173)), .portNotServed(5173))
        for status: EngineLoopbackMirror.MainFrameStatus in [.notLoopback, .inactive, .waiting, .mirrored(5173)] {
            XCTAssertNil(LoopbackPreviewError(status), "\(status)")
        }
    }

    func testAPageThatIsNotLoopbackLoadsAtOnce() throws {
        var gate = LoopbackPreviewGate()
        let url = try XCTUnwrap(URL(string: "https://example.com/"))
        XCTAssertEqual(gate.navigate(to: url, mirror: mirror(offers: false)), .allow)
        XCTAssertNil(gate.error)
        XCTAssertNil(gate.pending)
    }

    func testAMirroredPortLoadsAtOnce() {
        var gate = LoopbackPreviewGate()
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror()), .allow)
        XCTAssertNil(gate.error)
        // Another port the mirror already serves, from a snapshot with the previous main frame.
        let api = URL(string: "http://127.0.0.1:8080/")!
        XCTAssertEqual(gate.navigate(to: api, mirror: mirror(admitted: [5173, 8080])), .allow)
    }

    /// An engine without `localhost_tunnel` never loads the device's own localhost.
    func testAnEngineWithoutTheTunnelAsksToUpdateIt() {
        var gate = LoopbackPreviewGate()
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror(offers: false, admitted: nil)), .hold)
        XCTAssertEqual(gate.error, .engineNeedsUpdate)
        XCTAssertNil(gate.mirrorChanged(mirror(offers: false, admitted: nil)))
        XCTAssertEqual(gate.error, .engineNeedsUpdate)
    }

    /// The port is held by another app of the device: never served from it.
    func testABusyPortSaysSoAndNeverLoads() {
        var gate = LoopbackPreviewGate()
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror(busy: [5173])), .hold)
        XCTAssertEqual(gate.error, .portBusyOnDevice(5173))
        XCTAssertNil(gate.mirrorChanged(mirror(busy: [5173])))
        XCTAssertEqual(gate.error, .portBusyOnDevice(5173))
    }

    /// No server on the engine's port, then the engine's list brings it: the page
    /// loads once, by the event.
    func testNoServerOnThePortThenItsArrivalLoadsThePageOnce() {
        var gate = LoopbackPreviewGate()
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror(admitted: [3000])), .hold)
        XCTAssertEqual(gate.error, .portNotServed(5173))
        XCTAssertNil(gate.mirrorChanged(mirror(admitted: [3000])), "the same list: nothing to load")

        let arrived = mirror(admitted: [3000, 5173], newlyAdmitted: [5173])
        XCTAssertEqual(gate.mirrorChanged(arrived), .load(Self.page))
        XCTAssertNil(gate.error)
        XCTAssertNil(gate.pending)
        XCTAssertNil(gate.mirrorChanged(arrived), "once")
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: arrived), .allow, "the load it asked for goes")
    }

    /// The first load comes before the mirror runs (the preview not yet on screen, the list not
    /// yet asked for): held with no error, even with the list of an earlier run, and loaded
    /// once the mirror serves the port.
    func testAPageWaitsForTheMirrorWithoutAnErrorAndThenLoads() {
        var gate = LoopbackPreviewGate()
        let before = mirror(mainFrame: nil, active: false, admitted: [3000])
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: before), .hold)
        XCTAssertNil(gate.error, "the list of an earlier run says nothing yet")
        XCTAssertTrue(gate.isWaiting)

        XCTAssertNil(gate.mirrorChanged(mirror(admitted: nil)), "no list yet")
        XCTAssertTrue(gate.isWaiting)
        XCTAssertEqual(gate.mirrorChanged(mirror()), .load(Self.page))
        XCTAssertTrue(gate.isWaiting, "WebKit has not accepted the request yet")
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror()), .allow)
        XCTAssertFalse(gate.isWaiting)
    }

    /// The agent's `open_webview` on the iPhone, in the order the web view sees it: the page is
    /// asked for, the mirror's first change (the preview on screen, no list yet) reaches the view
    /// before WebKit asks whether the navigation may go, and then the list comes and the port is
    /// bound. The page waits, saying so, and loads once its port is served: it is never left on
    /// the empty document with nothing said.
    func testTheMirrorChangingBeforeTheFirstNavigationIsDecidedStillLoadsThePage() {
        var view = GatedWebView()
        view.load(Self.page)
        view.mirrorChanged(mirror(admitted: nil))
        view.decide(mirror(admitted: nil))
        XCTAssertTrue(view.gate.isWaiting, "the page waits, and the preview says so")
        XCTAssertNil(view.document, "nothing shown yet")
        XCTAssertEqual(view.gate.mainFrame, Self.page, "the mirror serves its port first")

        view.mirrorChanged(mirror())
        XCTAssertEqual(view.document, Self.page, "the page loads once its port is served")
        XCTAssertFalse(view.gate.isWaiting)
    }

    /// A page the mirror stops serving is unloaded by loading the empty document, which is a
    /// navigation of the main frame too: it keeps the page held, so it loads again once served.
    func testTheEmptyDocumentOfAnUnloadKeepsThePageHeld() {
        var view = GatedWebView()
        view.load(Self.page)
        view.decide(mirror())
        XCTAssertEqual(view.document, Self.page)

        view.mirrorChanged(mirror(active: false))
        XCTAssertEqual(view.document, Self.blank, "unloaded")
        XCTAssertEqual(view.gate.pending, Self.page, "held over the empty document")
        XCTAssertTrue(view.gate.isWaiting)

        view.mirrorChanged(mirror())
        XCTAssertEqual(view.document, Self.page, "loaded again once served")
    }

    /// While the mirror does not run (the app in the background) the error stays as it was.
    func testTheErrorStaysWhileTheMirrorIsInactive() {
        var gate = LoopbackPreviewGate()
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror(admitted: [3000])), .hold)
        XCTAssertNil(gate.mirrorChanged(mirror(active: false, admitted: [3000])))
        XCTAssertEqual(gate.error, .portNotServed(5173))
    }

    func testBackgroundRequestWaitsWithoutAWebKitCallback() {
        var gate = LoopbackPreviewGate()
        XCTAssertEqual(gate.request(Self.page, mirror: mirror(active: false)), .hold)
        XCTAssertTrue(gate.isWaiting)
        XCTAssertEqual(gate.mirrorChanged(mirror()), .load(Self.page))
        XCTAssertEqual(gate.request(Self.page, mirror: mirror()), .allow)
        XCTAssertEqual(gate.retry(), Self.page)
        XCTAssertTrue(gate.isWaiting)
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror()), .allow)
        XCTAssertFalse(gate.isWaiting)
    }

    func testForegroundCutHoldsNewAndInterruptedLoadsUntilAuthenticated() {
        var offline = mirror()
        offline.conditions.tunnelsReady = false
        for stage in ["requested", "issued", "loading"] {
            var gate = LoopbackPreviewGate()
            switch stage {
            case "requested":
                XCTAssertEqual(gate.request(Self.page, mirror: offline), .hold)
            case "issued":
                XCTAssertEqual(gate.request(Self.page, mirror: mirror()), .allow)
            default:
                XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror()), .allow)
                XCTAssertEqual(gate.mirrorChanged(offline), .unload)
            }
            XCTAssertNil(gate.mirrorChanged(offline), stage)
            XCTAssertTrue(gate.isWaiting, stage)
            XCTAssertEqual(gate.mirrorChanged(mirror()), .load(Self.page), stage)
            XCTAssertNil(gate.mirrorChanged(mirror()), stage)
        }
    }

    func testFinishedDocumentStillUnloadsWhenItsListenerIsLost() {
        var revoked = mirror(active: false)
        revoked.conditions.connectionUsable = false
        var stopped = mirror(active: false)
        stopped.conditions = .init()
        for lost in [revoked, stopped, mirror(admitted: []), mirror(busy: [5173])] {
            var gate = LoopbackPreviewGate()
            XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror()), .allow)
            gate.documentFinished()
            XCTAssertEqual(gate.mirrorChanged(lost), .unload)
            XCTAssertEqual(gate.retry(), Self.page)
        }
    }

    func testInterruptedResumeKeepsPageUntilWebKitDecides() {
        for alreadyLoaded in [false, true] {
            var gate = LoopbackPreviewGate()
            let background = mirror(active: false)
            if alreadyLoaded {
                XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror()), .allow)
                XCTAssertEqual(gate.mirrorChanged(background), .unload)
                XCTAssertEqual(gate.navigate(to: Self.blank, mirror: background), .allow)
            } else {
                XCTAssertEqual(gate.navigate(to: Self.page, mirror: background), .hold)
            }
            XCTAssertEqual(gate.mirrorChanged(mirror()), .load(Self.page))
            // The request was issued, but WebKit has not asked for policy.
            XCTAssertEqual(gate.retry(), Self.page)
            XCTAssertNil(gate.mirrorChanged(mirror()))
            var offline = mirror(active: false)
            offline.conditions.connectionUsable = false
            XCTAssertNil(gate.mirrorChanged(offline))
            XCTAssertTrue(gate.isWaiting)
            XCTAssertEqual(gate.mirrorChanged(mirror()), .load(Self.page))
            XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror()), .allow)
            XCTAssertEqual(gate.retry(), Self.page)
        }
    }

    func testReloadingAHeldPageAsksForItAgain() {
        var gate = LoopbackPreviewGate()
        XCTAssertNil(gate.retry())
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror(admitted: [3000])), .hold)
        XCTAssertEqual(gate.retry(), Self.page)
        XCTAssertEqual(gate.pending, Self.page, "held until the navigation it asks for is let through")
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror()), .allow)
        XCTAssertNil(gate.pending)
    }

    // MARK: A page the mirror stops serving

    /// A page loaded and mirrored; then another app of the device takes its port: the page
    /// stops and goes, held to load again, and says the port is busy. Once the port is served
    /// again it loads.
    func testAPageWhosePortTurnsBusyIsUnloadedAndHeld() {
        var gate = LoopbackPreviewGate()
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror()), .allow)
        XCTAssertNil(gate.mirrorChanged(mirror()), "served: nothing to do")

        XCTAssertEqual(gate.mirrorChanged(mirror(busy: [5173])), .unload)
        XCTAssertEqual(gate.pending, Self.page)
        XCTAssertEqual(gate.error, .portBusyOnDevice(5173))
        XCTAssertNil(gate.mirrorChanged(mirror(busy: [5173])), "unloaded once")

        XCTAssertEqual(gate.navigate(to: Self.blank, mirror: mirror(busy: [5173])), .allow, "the empty document loads")
        XCTAssertNil(gate.mirrorChanged(mirror(busy: [5173])))
        XCTAssertEqual(gate.pending, Self.page, "held over the empty document")
        XCTAssertEqual(gate.error, .portBusyOnDevice(5173))
        XCTAssertEqual(gate.retry(), Self.page)
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror(busy: [5173])), .hold, "a retry while busy")

        XCTAssertEqual(gate.mirrorChanged(mirror()), .load(Self.page), "the port served again")
        XCTAssertNil(gate.error)
    }

    /// The mirror stops (the app in the background with a voice session) or the engine stops
    /// listing the port: the page goes too, waiting with no error or saying the port is not
    /// served. A page that is not of loopback stays.
    func testAPageTheMirrorStopsServingIsUnloaded() {
        var gate = LoopbackPreviewGate()
        XCTAssertEqual(gate.navigate(to: Self.page, mirror: mirror()), .allow)
        XCTAssertEqual(gate.mirrorChanged(mirror(active: false)), .unload)
        XCTAssertTrue(gate.isWaiting)

        var listed = LoopbackPreviewGate()
        XCTAssertEqual(listed.navigate(to: Self.page, mirror: mirror()), .allow)
        XCTAssertEqual(listed.mirrorChanged(mirror(admitted: [3000])), .unload)
        XCTAssertEqual(listed.error, .portNotServed(5173))

        var outside = LoopbackPreviewGate()
        let site = URL(string: "https://example.com/")!
        XCTAssertEqual(outside.navigate(to: site, mirror: mirror()), .allow)
        XCTAssertNil(outside.mirrorChanged(mirror(active: false)))
        XCTAssertNil(outside.pending)
    }

    /// A page of outside, once loaded, reaches the ports the mirror serves, as in a browser on
    /// the engine's computer; a navigation from it to a page of loopback (an OAuth callback)
    /// loads at once when its port is served.
    func testAPageOfOutsideLeavesTheMirrorOnAndItsCallbackToLoopbackLoads() {
        var gate = LoopbackPreviewGate()
        let site = URL(string: "https://accounts.example.com/authorize")!
        XCTAssertEqual(gate.navigate(to: site, mirror: mirror()), .allow)
        XCTAssertTrue(mirror(mainFrame: site).isActive, "the mirror listens whatever the page shown")
        XCTAssertNil(gate.mirrorChanged(mirror(mainFrame: site)))
        let callback = URL(string: "http://localhost:5173/callback?code=1")!
        XCTAssertEqual(gate.navigate(to: callback, mirror: mirror(mainFrame: site)), .allow)
    }

    // MARK: The previews that hold the mirror

    func testThePreviewThatChangedLastDecidesTheMainFrame() {
        var previews = LoopbackPreviewViews()
        var conditions = EngineLoopbackMirror.Conditions(previewOnScreen: true, foreground: true, mainFrame: Self.page)
        previews.apply(to: &conditions)
        XCTAssertFalse(conditions.previewOnScreen, "no preview on screen")
        XCTAssertFalse(conditions.foreground)
        XCTAssertNil(conditions.mainFrame)

        let first = UUID(), second = UUID()
        let api = URL(string: "http://localhost:3000/")!
        previews.set(first, mainFrame: Self.page, foreground: true)
        previews.set(second, mainFrame: api, foreground: true)
        previews.apply(to: &conditions)
        XCTAssertTrue(conditions.previewOnScreen)
        XCTAssertEqual(conditions.mainFrame, api)

        previews.set(first, mainFrame: Self.page, foreground: false)
        previews.apply(to: &conditions)
        XCTAssertFalse(conditions.foreground, "the app went to the background")
        XCTAssertEqual(conditions.mainFrame, Self.page)

        previews.remove(first)
        previews.apply(to: &conditions)
        XCTAssertEqual(conditions.mainFrame, api)
        previews.remove(second)
        previews.apply(to: &conditions)
        XCTAssertFalse(conditions.previewOnScreen)
        XCTAssertTrue(previews.isEmpty)
    }

    // MARK: The website data of each engine

    /// A cookie of engine A's preview is not in engine B's, stays in A's for its next
    /// opening, and goes when A is forgotten.
    func testEachEngineHasItsOwnPersistentWebsiteDataUntilItIsForgotten() async throws {
        let engineA = UUID(), engineB = UUID()
        try await checkStores(engineA, engineB)
        let kept = await cookies(engineA)
        XCTAssertEqual(kept, ["dev-login"], "A keeps its cookie for the next opening")

        await WebPreviewDataStore.remove(engine: engineA)
        await WebPreviewDataStore.remove(engine: engineB)
        let identifiers = await WKWebsiteDataStore.allDataStoreIdentifiers
        XCTAssertFalse(identifiers.contains(engineA), "the forgotten engine's store is gone")
        XCTAssertFalse(identifiers.contains(engineB))
        let reopened = await cookies(engineA)
        XCTAssertEqual(reopened, [], "a new store for the same engine starts empty")
        await WebPreviewDataStore.remove(engine: engineA)
    }

    /// The stores are released when it returns, as when the previews leave the screen.
    private func checkStores(_ engineA: UUID, _ engineB: UUID) async throws {
        let storeA = WebPreviewDataStore.store(forEngine: engineA)
        let storeB = WebPreviewDataStore.store(forEngine: engineB)
        XCTAssertEqual(storeA.identifier, engineA)
        XCTAssertEqual(storeB.identifier, engineB)
        XCTAssertTrue(storeA.isPersistent)
        XCTAssertTrue(WebPreviewDataStore.store(forEngine: engineA) === storeA, "every preview of A shares it")

        let cookie = try XCTUnwrap(HTTPCookie(properties: [
            .domain: "localhost", .path: "/", .name: "session", .value: "dev-login",
            .expires: Date().addingTimeInterval(3600),
        ]))
        await storeA.httpCookieStore.setCookie(cookie)
        let inA = await cookies(engineA)
        let inB = await cookies(engineB)
        XCTAssertEqual(inA, ["dev-login"])
        XCTAssertEqual(inB, [], "engine B's preview never sees engine A's cookie")
    }

    private func cookies(_ engineId: UUID) async -> [String] {
        await WebPreviewDataStore.store(forEngine: engineId).httpCookieStore.allCookies().map(\.value)
    }

    /// A store WebKit still holds when its engine is forgotten is noted, not waited for, and
    /// goes at the next launch's cleanup, once.
    func testAStoreStillInUseIsRemovedAtTheNextLaunch() async throws {
        let suiteName = "LoopbackPreviewTests.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer { UserDefaults().removePersistentDomain(forName: suiteName) }
        final class Removals { var failNext = true; var removed: [UUID] = [] }
        let removals = Removals()
        let removal = WebPreviewStoreRemoval(defaults: defaults) { id in
            if removals.failNext {
                removals.failNext = false
                throw CocoaError(.fileWriteNoPermission)
            }
            removals.removed.append(id)
        }
        let engine = UUID()

        await WebPreviewDataStore.remove(engine: engine, removal: removal)
        XCTAssertEqual(removals.removed, [])
        XCTAssertEqual(defaults.stringArray(forKey: WebPreviewStoreRemoval.pendingKey), [engine.uuidString])

        await WebPreviewDataStore.removeLeftovers(removal: removal)
        XCTAssertEqual(removals.removed, [engine])
        XCTAssertNil(defaults.stringArray(forKey: WebPreviewStoreRemoval.pendingKey))
        await WebPreviewDataStore.removeLeftovers(removal: removal)
        XCTAssertEqual(removals.removed, [engine], "removed once")

        // The double removed nothing: the store emptying made goes for real.
        try? await WKWebsiteDataStore.remove(forIdentifier: engine)
    }

    func testTheNoEngineStoreIsTheDefaultOne() {
        XCTAssertTrue(WebPreviewDataStore.store(forEngine: nil) === WKWebsiteDataStore.default())
    }
}

// MARK: - Doubles

@MainActor
private final class KeptWebViews {
    var webViews: [KoeWire.WebView] = []
}

@MainActor
private final class PreviewSinks: HostDeviceSinks {
    struct Presented { let sessionId: UUID; let url: URL; let agentURL: URL }
    var presented: [Presented] = []
    var webViews: [UUID: PreviewWebView] = [:]

    func copyToClipboard(_ text: String) {}
    func presentWebView(sessionId: UUID, url: URL, agentURL: URL, title: String?, presentation: String?) {
        presented.append(Presented(sessionId: sessionId, url: url, agentURL: agentURL))
    }
    func webView(for sessionId: UUID) -> HostWebView? { webViews[sessionId] }
}

@MainActor
private final class PreviewWebView: HostWebView {
    var loaded: [URL] = []
    var canGoBack: Bool { false }
    var canGoForward: Bool { false }
    var consoleLogs: [KoeCode.ConsoleLogEntry] = []
    func load(_ url: URL) -> Bool {
        loaded.append(url)
        return true
    }
    func goBack() -> Bool { false }
    func goForward() -> Bool { false }
    func reload() -> Bool { false }
    func snapshot() async -> HostWebViewSnapshot { .notReady }
}
