// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import SwiftUI
import XCTest
@testable import KoeCode

/// The welcome's «Link your phone»: its place between the voice test and the end, a resume step
/// kept by an older version, «Next» never held, what the page shows and in which order, the
/// stores' badges (order, size, names, links by language) and «Pair device» opening the pairing
/// sheet.
@MainActor
final class OnboardingLinkPhoneStepTests: XCTestCase {

    // MARK: - Its place in the welcome

    func testThePageGoesBetweenTheVoiceTestAndTheEnd() {
        XCTAssertEqual(OnboardingPage.allCases, [.welcome, .agents, .voiceTest, .linkPhone, .alerts, .start])
        XCTAssertEqual(OnboardingPage.welcome.advanced(by: 1), .agents)
        XCTAssertEqual(OnboardingPage.agents.advanced(by: -1), .welcome)
        XCTAssertEqual(OnboardingPage.voiceTest.advanced(by: 1), .linkPhone)
        XCTAssertEqual(OnboardingPage.linkPhone.advanced(by: 1), .alerts)
        XCTAssertEqual(OnboardingPage.alerts.advanced(by: 1), .start)
        XCTAssertEqual(OnboardingPage.linkPhone.advanced(by: -1), .voiceTest)
        XCTAssertNil(OnboardingPage.start.advanced(by: 1))
    }

    func testPairingRecoveryUsesTheRoutesOfferedByTheLink() throws {
        let local = try XCTUnwrap(PairingScene(name: "link").link)
        var tunnel = local
        tunnel.tailcat = "available"
        let cases: [(EnginePairingError, Bool, PairingLink?, WelcomePairingIssue)] = [
            (.unreachable, true, local, .localOnly),
            (.unreachable, false, local, .connection),
            (.unreachable, true, tunnel, .connection),
            (.unreachable, true, nil, .connection),
            (.invalidLink, true, nil, .invalid),
            (.linkUsed, false, tunnel, .expired),
            (.pairingClosed, false, local, .expired),
            (.linkMismatch, true, local, .other(.linkMismatch))
        ]
        for (error, denied, link, expected) in cases {
            XCTAssertEqual(WelcomePairingIssue(error, localDenied: denied, link: link), expected)
        }
    }

    func testSummaryUsesOnlyConfiguredItems() {
        let cases: [(WelcomeItem, Bool)] = [
            (.agent(nil), false), (.agent("Codex"), true),
            (.voice(false), false), (.voice(true), true),
            (.alerts(false), false), (.alerts(true), true),
            (.phone(nil), false), (.phone("Phone"), true)
        ]
        for (item, expected) in cases { XCTAssertEqual(item.complete, expected) }
        let local = WelcomeItem.computer("Studio", anywhere: false)
        let remote = WelcomeItem.computer("Studio", anywhere: true)
        XCTAssertTrue(local.complete && remote.complete)
        XCTAssertNotEqual(local.content.2, remote.content.2)
    }

    /// An older version kept the furthest page as its index in a welcome without «Link your
    /// phone»: its 4 was the end, and resumes there, never on the new page.
    func testAnOlderVersionsResumeStepResumesOnItsPage() {
        XCTAssertEqual(OnboardingPage.resumed(page: "", legacyStep: 4), .start)
        XCTAssertEqual(OnboardingPage.resumed(page: "", legacyStep: 3), .voiceTest)
        XCTAssertEqual(OnboardingPage.resumed(page: "", legacyStep: 2), .agents)
        XCTAssertEqual(OnboardingPage.resumed(page: "", legacyStep: 1), .agents)
        XCTAssertEqual(OnboardingPage.resumed(page: "howItWorks", legacyStep: 0), .agents)
        XCTAssertNil(OnboardingPage.resumed(page: "", legacyStep: 0), "the first page: nothing to resume")
        XCTAssertNil(OnboardingPage.resumed(page: "", legacyStep: 7), "an index no version had")
        // The page's name, once kept, wins over an older index.
        XCTAssertEqual(OnboardingPage.resumed(page: "linkPhone", legacyStep: 4), .linkPhone)
        XCTAssertEqual(OnboardingPage.resumed(page: "start", legacyStep: 0), .start)
        XCTAssertNil(OnboardingPage.resumed(page: "welcome", legacyStep: 0))
        XCTAssertEqual(OnboardingPage.resumed(page: "gone", legacyStep: 3), .voiceTest, "a name no version has")
    }

    /// The page can be skipped: «Next» is enabled and the primary button, as on every page but
    /// the voice test.
    func testNextIsNeverHeldOnLinkYourPhone() {
        for canContinue in [false, true] {
            XCTAssertEqual(OnboardingForward.on(.linkPhone, voiceTestCanContinue: canContinue, agents: .searching),
                           OnboardingForward(enabled: true, prominent: true))
        }
    }

    // MARK: - The page

    func testThePartsInOrderWithBadgeClearance() {
        typealias Step = OnboardingLinkPhoneStep<EmptyView>
        XCTAssertEqual(Step.Part.allCases, [.art, .title, .message, .badges, .pair, .note])
        // A quarter of the badges' height free around each, as both stores ask.
        let clear = MobileApps.Badge.drawnHeight / 4
        for part in [Step.Part.badges, .pair] { XCTAssertGreaterThanOrEqual(Step.spacing(before: part), clear) }
        XCTAssertGreaterThanOrEqual(Step.badgeSpacing, clear)
        XCTAssertTrue(type(of: OnboardingLinkPhoneStep()) == OnboardingLinkPhoneStep<PairingSheetView>.self,
                      "the welcome's page opens the pairing sheet of Settings › Devices")
    }

    func testTheBadgesFollowTheSourceAt40Points() throws {
        XCTAssertEqual(MobileApps.stores.map(\.id), ["app_store", "google_play"], "the App Store's first")
        for store in MobileApps.stores {
            for language in MobileApps.Language.allCases {
                let badge = try XCTUnwrap(store.badge[language])
                XCTAssertEqual(badge.drawnSize.height, 40)
                XCTAssertEqual(badge.drawnSize.width / badge.drawnSize.height, badge.width / badge.height, accuracy: 1e-9)
                let image = try XCTUnwrap(NSImage(named: badge.image), "\(badge.image) is in the Mac's asset catalog")
                XCTAssertEqual(image.size.width / image.size.height, badge.width / badge.height, accuracy: 0.01,
                               "\(badge.image) keeps its viewBox's ratio")
            }
        }
        XCTAssertEqual(MobileApps.stores.compactMap { $0.badge[.es]?.text },
                       ["Consíguelo en el App Store", "Descargar en Google Play"])
        XCTAssertEqual(MobileApps.stores.compactMap { $0.badge[.en]?.text },
                       ["Download on the App Store", "Get it on Google Play"])
    }

    func testTheListingsAndBadgesAreInTheAppsLanguage() {
        XCTAssertEqual(MobileApps.Language.of(preferredLocalizations: ["es"]), .es)
        XCTAssertEqual(MobileApps.Language.of(preferredLocalizations: ["es-ES"]), .es)
        XCTAssertEqual(MobileApps.Language.of(preferredLocalizations: ["en"]), .en)
        XCTAssertEqual(MobileApps.Language.of(preferredLocalizations: ["fr", "es"]), .en, "the app's first language")
        XCTAssertEqual(MobileApps.Language.of(preferredLocalizations: []), .en)
        XCTAssertEqual(MobileApps.stores.map { $0.listingURL(.es)?.absoluteString }, [
            "https://apps.apple.com/es/app/id6758522991",
            "https://play.google.com/store/apps/details?id=ai.koecode.android&hl=es",
        ])
        XCTAssertEqual(MobileApps.stores.map { $0.listingURL(.en)?.absoluteString }, [
            "https://apps.apple.com/us/app/id6758522991",
            "https://play.google.com/store/apps/details?id=ai.koecode.android&hl=en",
        ])
    }

    /// The page as an assistive app reads it, top to bottom: the title, the text, the badges
    /// side by side (each a link named by what it says, 40 high, opening its listing), «Pair
    /// device», which opens the pairing sheet, and the note. The illustration is decorative.
    func testThePageAsAssistiveAppsReadItOpensTheListingsAndThePairingSheet() throws {
        Self.setAssistiveAppAttached(true)
        defer { Self.setAssistiveAppAttached(false) }
        for language in MobileApps.Language.allCases {
            var opened: [URL] = []
            var sheetsShown = 0
            let step = OnboardingLinkPhoneStep(language: language, open: { opened.append($0) }) {
                Text(verbatim: "pairing sheet").frame(width: 200, height: 100)
                    .onAppear { sheetsShown += 1 }
            }
            let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 1280, height: 760),
                                  styleMask: [.titled], backing: .buffered, defer: false)
            window.contentView = NSHostingView(rootView: step)
            defer { window.orderOut(nil) }
            spin()
            // The page fits the welcome's window: its minimum size never grows the window (the
            // balanced text once claimed a line a word when asked with no width).
            XCTAssertEqual(window.contentLayoutRect.size, CGSize(width: 1280, height: 760))

            let elements = Self.elements(in: try XCTUnwrap(window.contentView))
            let named = elements.filter { !$0.name.isEmpty }
            let badges = MobileApps.stores.compactMap { $0.badge[language] }
            let expected = [L10n.welcomeLinkPhoneTitle, L10n.welcomeLinkPhoneMessage] + badges.map(\.text)
                + [L10n.pairDevice, L10n.welcomeLinkPhoneLater(settings: L10n.settings, devices: L10n.settingsEngines)]
            XCTAssertEqual(named.map(\.name), expected, "\(language): top to bottom, the badges left to right")

            for (store, badge) in zip(MobileApps.stores, badges) {
                let element = try XCTUnwrap(named.first { $0.name == badge.text })
                XCTAssertEqual(element.frame.height, 40, accuracy: 0.5, badge.text)
                // Accessibility frames come in whole screen pixels.
                XCTAssertEqual(element.frame.width, badge.drawnSize.width, accuracy: 1, badge.text)
                XCTAssertEqual(element.role, .link, "\(badge.text) is a link")
                XCTAssertTrue(element.press())
                spin()
                XCTAssertEqual(opened.last, store.listingURL(language))
            }
            let first = try XCTUnwrap(named.first { $0.name == badges[0].text }).frame
            let second = try XCTUnwrap(named.first { $0.name == badges[1].text }).frame
            XCTAssertEqual(second.minX - first.maxX, 16, accuracy: 0.5, "16 between the badges")
            XCTAssertEqual(first.minY, second.minY, accuracy: 0.5, "in a row")
            // The screen's y grows upwards: a part's top is its frame's maxY.
            let message = try XCTUnwrap(named.first { $0.name == L10n.welcomeLinkPhoneMessage }).frame
            let pairButton = try XCTUnwrap(named.first { $0.name == L10n.pairDevice }).frame
            XCTAssertEqual(message.minY - first.maxY, 12, accuracy: 1, "the badges 12 under the text")
            XCTAssertEqual(first.minY - pairButton.maxY, 24, accuracy: 1, "«Pair device» 24 under the badges")
            XCTAssertEqual((first.minX + second.maxX) / 2, message.midX, accuracy: 0.5, "the badges centred")
            XCTAssertEqual(opened.count, 2)

            XCTAssertEqual(sheetsShown, 0)
            let pair = try XCTUnwrap(named.first { $0.name == L10n.pairDevice })
            XCTAssertTrue(pair.press())
            spin()
            XCTAssertEqual(sheetsShown, 1, "«Pair device» opens the pairing sheet")
            if let sheet = window.attachedSheet { window.endSheet(sheet) }
        }
    }

    // MARK: - The illustration

    // MARK: - Helpers

    /// What an assistive app does when it attaches (VoiceOver, Accessibility Inspector): it sets
    /// the app's AXEnhancedUserInterface, and only then does SwiftUI build its elements. Through
    /// the selector, as that setter is AppKit's old informal API.
    private static func setAssistiveAppAttached(_ attached: Bool) {
        _ = NSApp.perform(NSSelectorFromString("accessibilitySetValue:forAttribute:"),
                          with: NSNumber(value: attached), with: "AXEnhancedUserInterface")
    }

    private func spin() {
        for _ in 0..<10 {
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            NSApp.windows.forEach { $0.contentView?.layoutSubtreeIfNeeded() }
        }
    }

    private struct Element {
        let object: AnyObject
        let name: String
        let role: NSAccessibility.Role?
        let frame: CGRect

        func press() -> Bool { object.accessibilityPerformPress?() ?? false }
    }

    /// The accessibility elements under `view`, top to bottom and left to right, with their
    /// label, or their value for a text. SwiftUI's elements are not `NSAccessibilityProtocol`
    /// to Swift, so they are asked through their Objective-C methods.
    private static func elements(in view: NSView) -> [Element] {
        var found: [Element] = []
        func walk(_ node: AnyObject, depth: Int) {
            guard depth < 40 else { return }
            let children: [Any] = node.accessibilityChildren?() ?? nil ?? []
            for case let child as AnyObject in children {
                let label: String = child.accessibilityLabel?() ?? nil ?? ""
                let rawValue: Any?? = child.accessibilityValue?()
                let value = (rawValue ?? nil) as? String ?? ""
                let role: NSAccessibility.Role? = child.accessibilityRole?() ?? nil
                let name = label.isEmpty && role == .staticText ? value : label
                if child.isAccessibilityElement?() == true || !name.isEmpty {
                    found.append(Element(object: child, name: name, role: role,
                                         frame: child.accessibilityFrame?() ?? .zero))
                }
                // A button's or a link's own text is its name, not another element.
                if role != .button, role != .link {
                    walk(child, depth: depth + 1)
                }
            }
        }
        walk(view, depth: 0)
        // The screen's y grows upwards.
        return found.sorted { abs($0.frame.maxY - $1.frame.maxY) > 0.5 ? $0.frame.maxY > $1.frame.maxY : $0.frame.minX < $1.frame.minX }
    }

}
