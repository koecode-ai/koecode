// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// What a remote engine may ask of the Mac (`MacRemoteDeviceSinks`): the clipboard, a page in the browser, a file in the session's Files and its Web tab, with URLs only
/// http(s) with a host. The engine's `localhost`, in any of its forms, always opens in the Web tab
/// under the engine's alias, through its tunnel, whether the Mac reaches the engine directly or
/// through Tailcat, and also when the engine asks for the browser (`open_url`); the agent drives
/// the page (navigation, capture, console) as on the iPhone. 10 copies and 10
/// pages opened a minute per engine and 1 MiB per copy. The handler is the shared
/// `EngineDeviceRPCHandler`; the effects, the pages and the engine are doubles.
@MainActor
final class MacRemoteDeviceSinksTests: XCTestCase {
    private static let engineID = "6F1C2B9A-0D3E-8F5A-9B7C-1E2D3C4B5A69"
    private let alias = LoopbackProxyRules.alias(engineID: MacRemoteDeviceSinksTests.engineID)
    private let session = UUID()
    private var effects: RemoteDeviceEffectsDouble!
    private var pages: DeviceSinksDouble!
    private var offersTunnel = true
    /// Whether the session's page can go through the tunnel (the proxy listens, the welcome came).
    private var pageReady = true
    private var prepared: [UUID] = []
    private var keptWebViews: [UUID: [KoeWire.WebView]] = [:]
    private var clock = Date(timeIntervalSince1970: 1_800_000_000)
    private var handler: EngineDeviceRPCHandler!
    private var sinks: MacRemoteDeviceSinks!
    /// The sessions whose voice the sinks were asked to turn off, and what the Mac answers.
    private var voiceEnded: [UUID] = []
    private var voiceIsOn = true

    override func setUp() async throws {
        try await super.setUp()
        effects = RemoteDeviceEffectsDouble()
        pages = DeviceSinksDouble()
        var context = HostDeviceContext()
        context.engineID = { Self.engineID }
        context.offersLoopbackTunnel = { [unowned self] in self.offersTunnel }
        context.setWebView = { [unowned self] id, webView in self.keptWebViews[id, default: []].append(webView) }
        let web = MacRemoteDeviceSinks.Web(sinks: pages) { [unowned self] id in
            self.prepared.append(id)
            return self.pageReady
        }
        sinks = MacRemoteDeviceSinks(context: context, effects: effects, web: web,
                                     endVoice: { [unowned self] id in
                                         self.voiceEnded.append(id)
                                         return self.voiceIsOn
                                     },
                                     now: { [unowned self] in self.clock })
        let own = session
        handler = EngineDeviceRPCHandler(sinks: sinks, knowsSession: { $0 == own })
    }

    private var wire: String { EngineID.wireForm(session) }

    private func text(_ value: String) -> TextType { TextType(code: "agent_text", args: [:], text: value) }

    private func code(_ body: () async throws -> Void) async -> RPCErrorCode? {
        do {
            try await body()
            return nil
        } catch {
            return (error as? RPCError)?.code ?? .internal
        }
    }

    // MARK: Voice

    func testVoiceEndTurnsTheMacsVoiceOffInASessionOfThisEngine() async throws {
        let ended = try await handler.endVoiceMode(VoiceEndParams(sessionID: wire))
        XCTAssertTrue(ended.ended)
        voiceIsOn = false
        let off = try await handler.endVoiceMode(VoiceEndParams(sessionID: wire))
        XCTAssertFalse(off.ended)
        XCTAssertEqual(voiceEnded, [session, session])

        let other = await code { _ = try await self.handler.endVoiceMode(VoiceEndParams(sessionID: EngineID.wireForm(UUID()))) }
        XCTAssertEqual(other, .notFound, "a session of another engine")
        XCTAssertEqual(voiceEnded.count, 2)
    }

    // MARK: Capabilities

    func testOnlyWhatMakesSenseFromAnotherComputerIsAnnounced() {
        XCTAssertEqual(Set(handler.deviceCapabilities),
                       [.clipboard, .openURL, .webview, .screenshot, .consoleLogs, .voiceEnd, .editor])
        XCTAssertEqual(handler.deviceCapabilities.count, 7)
        XCTAssertFalse(handler.deviceCapabilities.contains(.selectSession))
    }

    // MARK: Editor

    func testOpenFileOpensTheEnginesFileInTheSessionsFiles() async throws {
        pages.folders = { _ in URL(enginePath: "/home/ana/web", isDirectory: true) }
        for (path, resolved) in [("src/a.ts", "/home/ana/web/src/a.ts"), ("/home/ana/notas/b.md", "/home/ana/notas/b.md")] {
            let answer = try await handler.openFile(.init(sessionID: wire, path: path, line: 3))
            XCTAssertEqual(answer.resolvedPath, resolved)
            XCTAssertEqual(pages.openedFiles.last?.fileURL.path, resolved)
        }
        XCTAssertEqual(pages.openedFiles.map(\.line), [3, 3])
        XCTAssertTrue(effects.isUntouched)
    }

    // MARK: Clipboard

    func testTheClipboardGetsTheText() async throws {
        _ = try await handler.copyToClipboard(.init(sessionID: wire, text: "git push"))

        XCTAssertEqual(effects.copied, ["git push"])
    }

    func testMoreThanTenCopiesAMinuteAreRateLimited() async throws {
        for index in 0..<10 {
            _ = try await handler.copyToClipboard(.init(sessionID: wire, text: "c\(index)"))
        }
        let copy = await code { _ = try await self.handler.copyToClipboard(.init(sessionID: self.wire, text: "11")) }
        XCTAssertEqual(copy, .rateLimited)
        XCTAssertEqual(effects.copied.count, 10)

        // A minute after the first ones, there is room again.
        clock += 60
        _ = try await handler.copyToClipboard(.init(sessionID: wire, text: "later"))
        XCTAssertEqual(effects.copied.last, "later")
    }

    func testACopyOfMoreThanOneMebibyteIsInvalidAndDoesNotCount() async throws {
        let big = String(repeating: "a", count: MacRemoteDeviceSinks.maxClipboardBytes + 1)
        let refused = await code { _ = try await self.handler.copyToClipboard(.init(sessionID: self.wire, text: big)) }
        XCTAssertEqual(refused, .invalidParams)
        XCTAssertTrue(effects.copied.isEmpty)

        let exact = String(repeating: "a", count: MacRemoteDeviceSinks.maxClipboardBytes)
        _ = try await handler.copyToClipboard(.init(sessionID: wire, text: exact))
        XCTAssertEqual(effects.copied.count, 1)
    }

    // MARK: URLs

    /// `open_url` of the engine's computer: the session's Web tab, never this Mac's browser, which
    /// would load this Mac's own server. The engine's `web_view` of the session stays as it is.
    func testTheEnginesLocalhostAskedForTheBrowserOpensInTheWebTabUnderItsAlias() async throws {
        _ = try await handler.openURL(.init(sessionID: wire, url: "http://localhost:5173/app?x=1#top"))
        _ = try await handler.openURL(.init(sessionID: wire, url: "http://127.0.0.1:8080/"))
        _ = try await handler.openURL(.init(sessionID: wire, url: "http://[::1]:3000/"))

        XCTAssertEqual(pages.presented.map(\.url.absoluteString), [
            "http://\(alias):5173/app?x=1#top", "http://\(alias):8080/", "http://\(alias):3000/",
        ])
        XCTAssertEqual(Set(pages.presented.map(\.sessionId)), [session])
        XCTAssertEqual(prepared, [session, session, session], "readied for the tunnel each time")
        XCTAssertTrue(effects.isUntouched, "never the browser")
        XCTAssertTrue(keptWebViews.isEmpty, "a link, not the agent's page")
    }

    /// `https` of the engine's computer goes to the Web tab as well, which explains it cannot be
    /// shown rather than reaching this Mac's own server.
    func testHTTPSOfTheEnginesLocalhostGoesToTheWebTabAsWell() async throws {
        _ = try await handler.openURL(.init(sessionID: wire, url: "https://0.0.0.0/"))

        XCTAssertEqual(pages.presented.count, 1)
        XCTAssertTrue(effects.isUntouched)
    }

    // MARK: The Web tab

    func testTheEnginesLocalhostOpensInTheWebTabUnderItsAliasAndTheEngineKeepsTheAgentsURL() async throws {
        let result = try await handler.openWebview(.init(sessionID: wire, url: "http://localhost:5173/app?x=1#top",
                                                         title: "App"))

        let loaded = "http://\(alias):5173/app?x=1#top"
        XCTAssertEqual(result.url, loaded)
        XCTAssertEqual(pages.presented.map(\.url.absoluteString), [loaded])
        XCTAssertEqual(pages.presented.first?.sessionId, session)
        XCTAssertEqual(pages.presented.first?.title, "App")
        XCTAssertEqual(prepared, [session], "the page is readied for the tunnel before it is made")
        XCTAssertEqual(keptWebViews[session]?.map(\.url), ["http://localhost:5173/app?x=1#top"])
        XCTAssertTrue(effects.isUntouched, "never the browser")
    }

    func testEveryLoopbackFormOpensInTheWebTabUnderTheAliasWithTheSamePort() async throws {
        for url in otherLoopbackForms {
            _ = try await handler.openWebview(.init(sessionID: wire, url: url))
            clock += 60
        }

        XCTAssertEqual(pages.presented.map(\.url.absoluteString),
                       Array(repeating: "http://\(alias):3000/", count: otherLoopbackForms.count))
        XCTAssertTrue(effects.isUntouched)
    }

    func testAURLOffLoopbackOpensInTheWebTabAsItIs() async throws {
        let result = try await handler.openWebview(.init(sessionID: wire, url: "https://example.com/docs"))

        XCTAssertEqual(result.url, "https://example.com/docs")
        XCTAssertEqual(pages.presented.map(\.url.absoluteString), ["https://example.com/docs"])
        XCTAssertEqual(keptWebViews[session]?.map(\.url), ["https://example.com/docs"])
        XCTAssertTrue(effects.isUntouched)
    }

    func testAnEngineWithoutTheTunnelIsToldToUpdateWhileTheTabOpens() async throws {
        offersTunnel = false
        let refused = await code {
            _ = try await self.handler.openWebview(.init(sessionID: self.wire, url: "http://localhost:5173/"))
        }

        XCTAssertEqual(refused, .unavailable)
        XCTAssertEqual(pages.presented.map(\.url.absoluteString), ["http://\(alias):5173/"],
                       "the tab opens (and says to update the engine); nothing loads this Mac's localhost")
        _ = try await handler.openWebview(.init(sessionID: wire, url: "https://example.com/"))
        XCTAssertEqual(pages.presented.last?.url.absoluteString, "https://example.com/")
    }

    func testAPageThatCannotGoThroughTheTunnelIsNotOpenedAndDoesNotCount() async throws {
        pageReady = false
        for _ in 0..<12 {
            let refused = await code {
                _ = try await self.handler.openWebview(.init(sessionID: self.wire, url: "http://localhost:5173/"))
            }
            XCTAssertEqual(refused, .unavailable)
        }
        XCTAssertTrue(pages.presented.isEmpty)
        XCTAssertTrue(keptWebViews.isEmpty)

        pageReady = true
        _ = try await handler.openWebview(.init(sessionID: wire, url: "http://localhost:5173/"))
        XCTAssertEqual(pages.presented.count, 1)
    }

    func testNavigatingWithAURLLoadsTheAliasInTheSameTabAndDoesNotCountAgainstTheOpens() async throws {
        _ = try await handler.openWebview(.init(sessionID: wire, url: "http://localhost:5173/", title: "App"))
        let page = DeviceWebViewDouble()
        pages.webViews[session] = page
        for _ in 0..<12 {
            let result = try await handler.navigateWebview(.init(sessionID: wire, url: "http://localhost:5173/otra?q=1"))
            XCTAssertEqual(result.url, "http://\(alias):5173/otra?q=1")
        }

        XCTAssertEqual(page.actions.first, "load http://\(alias):5173/otra?q=1")
        XCTAssertEqual(page.actions.count, 12)
        XCTAssertEqual(pages.presented.last?.title, "App", "the same page, with its title")
        XCTAssertEqual(keptWebViews[session]?.last?.url, "http://localhost:5173/otra?q=1")
        XCTAssertEqual(keptWebViews[session]?.last?.title, "App")

        // A URL off loopback navigates as it is.
        let away = try await handler.navigateWebview(.init(sessionID: wire, url: "https://example.com/"))
        XCTAssertEqual(away.url, "https://example.com/")
        XCTAssertEqual(page.actions.last, "load https://example.com/")
        XCTAssertTrue(effects.isUntouched)
    }

    func testBackForwardAndReloadMoveTheSessionsPage() async throws {
        _ = try await handler.openWebview(.init(sessionID: wire, url: "http://localhost:5173/"))
        let page = DeviceWebViewDouble()
        pages.webViews[session] = page

        for action: WebViewNavAction in [.back, .forward, .reload] {
            let result = try await handler.navigateWebview(.init(sessionID: wire, navAction: action))
            XCTAssertEqual(result.navAction, action)
        }
        XCTAssertEqual(page.actions, ["back", "forward", "reload"])
        XCTAssertEqual(prepared, [session], "a move readies nothing")

        page.canGoBack = false
        let noHistory = await code { _ = try await self.handler.navigateWebview(.init(sessionID: self.wire, navAction: .back)) }
        XCTAssertEqual(noHistory, .unavailable)
    }

    func testWithoutAPageThereIsNothingToMoveCaptureOrRead() async throws {
        let back = await code { _ = try await self.handler.navigateWebview(.init(sessionID: self.wire, navAction: .back)) }
        let shot = await code { _ = try await self.handler.screenshot(.init(sessionID: self.wire)) }
        let logs = await code { _ = try await self.handler.consoleLogs(.init(sessionID: self.wire)) }
        XCTAssertEqual([back, shot, logs], [.unavailable, .unavailable, .unavailable])
    }

    func testTheCaptureAndTheConsoleAreTheSessionsPage() async throws {
        _ = try await handler.openWebview(.init(sessionID: wire, url: "http://localhost:5173/"))
        let page = DeviceWebViewDouble()
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        page.consoleLogs = [
            KoeCode.ConsoleLogEntry(level: "log", message: "ready", url: "http://\(alias):5173/", timestamp: now),
            KoeCode.ConsoleLogEntry(level: "error", message: "boom", url: "http://\(alias):5173/", timestamp: now),
        ]
        pages.webViews[session] = page

        let shot = try await handler.screenshot(.init(sessionID: wire))
        XCTAssertEqual(shot.mimeType, "image/jpeg")
        XCTAssertEqual(shot.image.prefix(2), Data([0xFF, 0xD8]), "the page, as JPEG")
        XCTAssertLessThanOrEqual(shot.image.count, PromptImageEncoding.budget)

        let all = try await handler.consoleLogs(.init(sessionID: wire))
        XCTAssertEqual(all.logs.map(\.message), ["ready", "boom"])
        let errors = try await handler.consoleLogs(.init(sessionID: wire, level: "error", clear: true))
        XCTAssertEqual(errors.logs.map(\.message), ["boom"])
        XCTAssertTrue(page.consoleLogs.isEmpty, "cleared")
    }

    func testMoreThanTenOpensAMinuteAreRateLimitedInTheBrowserAndTheWebviewAlike() async throws {
        for index in 0..<10 {
            if index.isMultiple(of: 2) {
                _ = try await handler.openURL(.init(sessionID: wire, url: "https://example.com/\(index)"))
            } else {
                _ = try await handler.openWebview(.init(sessionID: wire, url: "https://example.com/\(index)"))
            }
        }
        let browser = await code { _ = try await self.handler.openURL(.init(sessionID: self.wire, url: "https://example.com/b")) }
        let webview = await code {
            _ = try await self.handler.openWebview(.init(sessionID: self.wire, url: "https://example.com/w"))
        }
        XCTAssertEqual(browser, .rateLimited)
        XCTAssertEqual(webview, .rateLimited)
        XCTAssertEqual(effects.opened.count, 5)
        XCTAssertEqual(pages.presented.count, 5)
        // A minute after the first ones, there is room again.
        clock += 60
        _ = try await handler.openURL(.init(sessionID: wire, url: "https://example.com/later"))
        XCTAssertEqual(effects.opened.last?.absoluteString, "https://example.com/later")
    }

    func testAnInvalidURLDoesNotCountAgainstTheOpens() async throws {
        for _ in 0..<10 {
            _ = await code { _ = try await self.handler.openURL(.init(sessionID: self.wire, url: "file:///etc/passwd")) }
        }
        _ = try await handler.openURL(.init(sessionID: wire, url: "https://example.com/"))
        XCTAssertEqual(effects.opened.count, 1)
    }

    /// The engine's own computer in any of its spellings, not only `localhost` and 127.0.0.1.
    private let otherLoopbackForms = [
        "http://127.0.0.2:3000/", "http://127.1:3000/", "http://localhost.:3000/", "http://[::ffff:127.0.0.1]:3000/",
        "http://LOCALHOST:3000/", "http://0x7f.1:3000/", "http://[0:0:0:0:0:0:0:1]:3000/", "http://app.localhost:3000/",
    ]

    func testEveryLoopbackFormAskedForTheBrowserOpensInTheWebTab() async throws {
        for url in otherLoopbackForms {
            _ = try await handler.openURL(.init(sessionID: wire, url: url))
            clock += 60
        }

        XCTAssertEqual(pages.presented.map(\.url.absoluteString),
                       Array(repeating: "http://\(alias):3000/", count: otherLoopbackForms.count))
        XCTAssertTrue(effects.isUntouched)
    }

    func testTheSharedLoopbackCheck() {
        for host in ["localhost", "LocalHost.", "a.localhost", "127.0.0.1", "127.255.255.254", "127.1", "127.0.1",
                     "2130706433", "0x7f000001", "0.0.0.0", "0", "::1", "[::1]", "::", "::ffff:127.0.0.1",
                     "[::FFFF:7f00:1]", "::ffff:0.0.0.0", "::1%lo0"] {
            XCTAssertTrue(LoopbackHost.isLoopback(host), host)
        }
        for host in ["", ".", "example.com", "localhost.example.com", "128.0.0.1", "126.255.255.255", "10.0.0.1",
                     "192.0.2.10", "0.0.0.1", "::2", "fd7a:115c:a1e0::5", "::ffff:10.0.0.1", "127.0.0.1.example",
                     "1e100"] {
            XCTAssertFalse(LoopbackHost.isLoopback(host), host)
        }
    }

    /// The engine's address, a LAN name or a public site: the system browser, as it is.
    func testAnotherHostOpensInTheBrowserAsItIs() async throws {
        for url in ["https://example.com/docs", "http://192.0.2.10:5173/", "http://[fd7a:115c:a1e0::5]:5173/",
                    "http://localhost.example.com/"] {
            _ = try await handler.openURL(.init(sessionID: wire, url: url))
        }

        XCTAssertEqual(effects.opened.map(\.absoluteString), [
            "https://example.com/docs", "http://192.0.2.10:5173/", "http://[fd7a:115c:a1e0::5]:5173/",
            "http://localhost.example.com/",
        ])
        XCTAssertTrue(pages.isUntouched)
        XCTAssertTrue(prepared.isEmpty)
    }

    /// The Web tab and the browser count together: ten pages opened a minute per engine.
    func testLinksOfTheEnginesComputerCountWithThePagesOpened() async throws {
        for index in 0..<10 {
            let url = index.isMultiple(of: 2) ? "http://localhost:5173/\(index)" : "https://example.com/\(index)"
            _ = try await handler.openURL(.init(sessionID: wire, url: url))
        }
        let loopback = await code { _ = try await self.handler.openURL(.init(sessionID: self.wire, url: "http://localhost:1/")) }
        XCTAssertEqual(loopback, .rateLimited)
        XCTAssertEqual(pages.presented.count, 5)
        XCTAssertEqual(effects.opened.count, 5)
    }

    /// A page of the engine's computer that cannot go through the tunnel (no `welcome` yet, or
    /// the proxy cannot listen) opens nothing, not even this Mac's browser, and does not count.
    func testALoopbackLinkThatCannotGoThroughTheTunnelOpensNothing() async throws {
        pageReady = false
        let refused = await code { _ = try await self.handler.openURL(.init(sessionID: self.wire, url: "http://localhost:5173/")) }
        XCTAssertEqual(refused, .unavailable)
        XCTAssertTrue(effects.isUntouched)
        XCTAssertTrue(pages.isUntouched)
    }

    // MARK: Links the user clicks

    /// A link in the session's terminal or tabs, by the same rule as `open_url` and not counted.
    func testAClickedLinkFollowsTheSameRuleAndIsNotCounted() async throws {
        for index in 0..<12 {
            await sinks.openLink(try XCTUnwrap(MacRemoteLink("http://127.0.0.1:3000/\(index)")), sessionId: session)
        }
        await sinks.openLink(try XCTUnwrap(MacRemoteLink("https://example.com/")), sessionId: session)

        XCTAssertEqual(pages.presented.count, 12)
        XCTAssertEqual(pages.presented.last?.url.absoluteString, "http://\(alias):3000/11")
        XCTAssertEqual(effects.opened.map(\.absoluteString), ["https://example.com/"])
        XCTAssertTrue(keptWebViews.isEmpty)
        // The engine's own calls still have their ten.
        _ = try await handler.openURL(.init(sessionID: wire, url: "https://example.com/agent"))
        XCTAssertEqual(effects.opened.count, 2)
    }

    func testAClickedLoopbackLinkThatCannotGoThroughTheTunnelOpensNothing() async throws {
        pageReady = false
        await sinks.openLink(try XCTUnwrap(MacRemoteLink("http://localhost:5173/")), sessionId: session)

        XCTAssertEqual(prepared, [session])
        XCTAssertTrue(pages.isUntouched)
        XCTAssertTrue(effects.isUntouched)
    }

    func testFileJavascriptCustomSchemesAndURLsWithoutAHostAreInvalid() async throws {
        for url in ["file:///etc/passwd", "javascript:alert(1)", "vscode://file/etc/hosts", "http:///path",
                    "https://", "mailto:a@b.c"] {
            let webview = await code { _ = try await self.handler.openWebview(.init(sessionID: self.wire, url: url)) }
            let browser = await code { _ = try await self.handler.openURL(.init(sessionID: self.wire, url: url)) }
            let navigate = await code {
                _ = try await self.handler.navigateWebview(.init(sessionID: self.wire, url: url))
            }
            XCTAssertEqual(webview, .invalidParams, url)
            XCTAssertEqual(browser, .invalidParams, url)
            XCTAssertEqual(navigate, .invalidParams, url)
        }
        XCTAssertTrue(effects.isUntouched)
        XCTAssertTrue(pages.isUntouched)
        XCTAssertTrue(prepared.isEmpty)
    }

    func testAnUnknownNavActionIsInvalid() async throws {
        let unknown = await code {
            _ = try await self.handler.navigateWebview(.init(sessionID: self.wire, navAction: .unknown("print")))
        }
        XCTAssertEqual(unknown, .invalidParams)
    }

    // MARK: Sessions

    func testACallForASessionThatIsNotTheEnginesOwnIsNotFound() async throws {
        let stranger = EngineID.wireForm(UUID())
        let copy = await code { _ = try await self.handler.copyToClipboard(.init(sessionID: stranger, text: "x")) }
        let open = await code { _ = try await self.handler.openURL(.init(sessionID: stranger, url: "https://a.b/")) }
        let webview = await code {
            _ = try await self.handler.openWebview(.init(sessionID: stranger, url: "http://localhost:5173/"))
        }
        let navigate = await code {
            _ = try await self.handler.navigateWebview(.init(sessionID: stranger, navAction: .reload))
        }
        let shot = await code { _ = try await self.handler.screenshot(.init(sessionID: stranger)) }
        let logs = await code { _ = try await self.handler.consoleLogs(.init(sessionID: stranger)) }
        XCTAssertEqual([copy, open, webview, navigate, shot, logs], Array(repeating: .notFound, count: 6))
        XCTAssertTrue(effects.isUntouched)
        XCTAssertTrue(pages.isUntouched)
    }
}

/// The Mac's effects of a remote engine's device rpcs, recorded.
@MainActor
final class RemoteDeviceEffectsDouble: MacRemoteDeviceEffects {
    private(set) var copied: [String] = []
    private(set) var opened: [URL] = []

    var isUntouched: Bool { copied.isEmpty && opened.isEmpty }

    func copyToClipboard(_ text: String) { copied.append(text) }

    func openURL(_ url: URL) { opened.append(url) }
}
