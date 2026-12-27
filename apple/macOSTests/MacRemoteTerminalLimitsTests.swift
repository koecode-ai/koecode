// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import SwiftUI
import XCTest
@testable import KoeCode

/// A remote engine's terminal keeps that engine's limits (`MacRemoteTerminalLimits`): a link
/// follows the one rule of a remote session's links (`MacRemoteLink`): a page of the engine's
/// computer opens in the session's Web tab, through the tunnel, any other http(s) page in the
/// system browser, and nothing else opens, never one of this Mac's files or apps; its OSC 52
/// copies keep the clipboard's size and rate per engine.
@MainActor
final class MacRemoteTerminalLimitsTests: XCTestCase {
    private func link(_ text: String) -> MacRemoteLink? {
        MacRemoteTerminalLimits.allowedLink(text)
    }

    // MARK: Links

    func testPathsAndOtherSchemesNeverOpen() {
        for text in ["file:///etc/hosts", "~/x", "/etc/hosts", "notes.txt:12", "myapp://x",
                     "x-apple.systempreferences:com.apple.preference.security", "ssh://host", "mailto:a@b.c",
                     "javascript:alert(1)", "http://", "", "   ", "file://localhost/etc/hosts"] {
            XCTAssertNil(link(text), text)
        }
    }

    func testAPageOnTheInternetOpensInTheBrowserAsItIs() {
        XCTAssertEqual(link("https://example.com"), .browser(URL(string: "https://example.com")!))
        XCTAssertEqual(link("http://example.com/a?b=c#d"), .browser(URL(string: "http://example.com/a?b=c#d")!))
        XCTAssertEqual(link(" https://example.com\n"), .browser(URL(string: "https://example.com")!))
        // The engine's own address is not its loopback: as it is, like any other host.
        XCTAssertEqual(link("http://192.0.2.10:3000/"), .browser(URL(string: "http://192.0.2.10:3000/")!))
        XCTAssertEqual(link("http://localhost.example.com/"), .browser(URL(string: "http://localhost.example.com/")!))
    }

    /// Every spelling of the engine's computer opens the Web tab, with the URL as the agent wrote
    /// it (the tab loads it under the engine's alias), however the Mac reaches the engine.
    func testEveryFormOfTheEnginesLocalhostOpensTheWebTab() {
        for text in ["http://localhost:3000/x", "http://127.0.0.1:3000/x", "http://127.1:3000/x", "http://[::1]:3000/x",
                     "http://0.0.0.0:3000/x", "http://localhost.:3000/x", "http://[::ffff:127.0.0.1]:3000/x",
                     "http://app.localhost:3000/x", "https://localhost:8443/"] {
            XCTAssertEqual(link(text), .webTab(URL(string: text)!), text)
        }
    }

    /// A link in a remote session's chat, file preview or plan document, as SwiftUI hands it to
    /// `openURL`: the terminal's rule, and SwiftUI is told it was handled (or discarded).
    func testALinkInARemoteSessionsTabsFollowsTheTerminalsRule() throws {
        var opened: [MacRemoteLink] = []
        let action = MacRemoteTerminalLimits.openURLAction { opened.append($0) }
        for text in ["file:///System/Applications/Terminal.app", "file:///etc/hosts", "someapp://open?x=1"] {
            action(try XCTUnwrap(URL(string: text), text))
        }
        XCTAssertTrue(opened.isEmpty, "a local app, file or URL handler")

        action(try XCTUnwrap(URL(string: "http://localhost:3000/x")))
        action(try XCTUnwrap(URL(string: "https://example.com/a")))
        XCTAssertEqual(opened, [.webTab(URL(string: "http://localhost:3000/x")!),
                                .browser(URL(string: "https://example.com/a")!)])
    }

    // MARK: Clipboard

    func testACopyLargerThanTheLimitIsRefused() {
        let gate = MacRemoteClipboardGate()
        XCTAssertFalse(gate.admits(String(repeating: "a", count: MacRemoteDeviceSinks.maxClipboardBytes + 1)))
        XCTAssertTrue(gate.admits(String(repeating: "a", count: MacRemoteDeviceSinks.maxClipboardBytes)))
    }

    func testCopiesKeepTheEnginesRateAMinute() {
        let gate = MacRemoteClipboardGate()
        let start = Date(timeIntervalSince1970: 1_800_000_000)
        for index in 0..<MacRemoteDeviceSinks.callsPerMinute {
            XCTAssertTrue(gate.admits("copy \(index)", at: start), "\(index)")
        }
        XCTAssertFalse(gate.admits("one too many", at: start.addingTimeInterval(59)))
        XCTAssertTrue(gate.admits("a minute later", at: start.addingTimeInterval(60)))
    }

    func testARefusedLargeCopyDoesNotCountTowardsTheRate() {
        let gate = MacRemoteClipboardGate()
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let large = String(repeating: "a", count: MacRemoteDeviceSinks.maxClipboardBytes + 1)
        for _ in 0..<20 { XCTAssertFalse(gate.admits(large, at: now)) }
        XCTAssertTrue(gate.admits("small", at: now))
    }
}
