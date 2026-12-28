// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The guide on the Mac is a sheet over the app's window, opened through `GuideNavigation.open` from
// every way into it, and closed with «Close» or Esc: never a window of its own.

import AppKit
import SwiftUI
import Testing
@testable import KoeCode

@MainActor
@Suite(.serialized)
struct GuideSheetTests {
    @Test func privacyPolicyUsesEnglishOutsideSpanish() {
        for (language, page) in [("es", "privacy-es"), ("en", "privacy-en"), ("fr", "privacy-en")] {
            #expect(PrivacyPolicyLink.destination(language: language).absoluteString == "https://koecode.ai/\(page)")
        }
    }

    private static let size = CGSize(width: 1100, height: 800)

    @Test func openingTheGuideShowsThePageAskedForOrTheLastOne() {
        let navigation = GuideNavigation.shared
        defer { Self.reset() }
        navigation.close()
        navigation.open(.voice)
        #expect(navigation.isPresented)
        #expect(navigation.selection == .voice)
        navigation.close()
        #expect(!navigation.isPresented)
        navigation.open()
        #expect(navigation.isPresented)
        #expect(navigation.selection == .voice)
    }

    /// The index scrolls to a page chosen from outside it, not to one tapped in it.
    @Test func onlyAPageChosenOutsideTheIndexIsRevealed() {
        let navigation = GuideNavigation.shared
        defer { Self.reset() }
        let start = navigation.revealCount
        navigation.selection = .projects
        #expect(navigation.revealCount == start)
        navigation.open(.whatsNew)
        #expect(navigation.revealCount == start + 1)
        navigation.open()
        #expect(navigation.revealCount == start + 1)
        navigation.show(.koe)
        #expect(navigation.revealCount == start + 2)
        #expect(navigation.selection == .koe)
    }

    @Test func theGuideIsASheetOfTheWindowNotAWindowOfItsOwn() throws {
        let navigation = GuideNavigation.shared
        defer { Self.reset() }
        let window = Self.appWindow(Color.clear.guideSheet())
        defer { Self.discard(window) }
        let before = Set(NSApp.windows.map(ObjectIdentifier.init))

        navigation.open(.voice)
        Self.waitUntil { window.attachedSheet?.isVisible == true }
        let sheet = try #require(window.attachedSheet)
        let others = NSApp.windows.filter { $0.isVisible && $0 !== sheet && !before.contains(ObjectIdentifier($0)) }
        #expect(others.isEmpty, "windows besides the sheet: \(others.map { "\($0.title) \($0.frame)" })")
        #expect(sheet.contentLayoutRect.size == GuideSheetSize.fitting(Self.size))

        navigation.close()
        Self.waitUntil { window.attachedSheet == nil }
    }

    @Test func escClosesTheGuide() throws {
        let navigation = GuideNavigation.shared
        defer { Self.reset() }
        let window = Self.appWindow(Color.clear.guideSheet())
        defer { Self.discard(window) }

        navigation.open(.quickstart)
        Self.waitUntil { window.attachedSheet?.isVisible == true }
        let sheet = try #require(window.attachedSheet)
        let esc = try #require(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: [], timestamp: 0,
                                                windowNumber: sheet.windowNumber, context: nil, characters: "\u{1b}",
                                                charactersIgnoringModifiers: "\u{1b}", isARepeat: false, keyCode: 53))
        #expect(sheet.performKeyEquivalent(with: esc))
        #expect(!navigation.isPresented)
        Self.waitUntil { window.attachedSheet == nil }
    }

    /// «All versions» in the what's-new sheet: that sheet goes and the guide's comes, on the history.
    @Test func theWhatsNewSheetHandsOverToTheGuide() {
        let navigation = GuideNavigation.shared
        let tracker = WhatsNewTracker.shared
        defer {
            tracker.dismiss()
            Self.reset()
        }
        let window = Self.appWindow(Color.clear.whatsNewPresenter().guideSheet())
        defer { Self.discard(window) }

        tracker.showLatest()
        Self.waitUntil { window.attachedSheet?.contentLayoutRect.width == 640 }
        WhatsNewPresenter.openGuide(.whatsNew)
        Self.waitUntil { window.attachedSheet?.contentLayoutRect.width == GuideSheetSize.fitting(Self.size).width }
        #expect(tracker.presented.isEmpty)
        #expect(navigation.isPresented)
        #expect(navigation.selection == .whatsNew)
        // The keyboard on the index (a table), not on a control of the page.
        Self.waitUntil { window.attachedSheet?.firstResponder is NSTableView }
    }

    /// ⌘? with another sheet up: the guide's would wait behind it and come by itself once it
    /// closes. The menu leaves the guide closed; with the guide up, it moves it to the page.
    @Test func theHelpMenuNeverQueuesTheGuideBehindAnotherSheet() {
        let navigation = GuideNavigation.shared
        defer { Self.reset() }
        let other = Self.appWindow(Color.clear
            .sheet(isPresented: .constant(true)) { Color.clear.frame(width: 300, height: 200) }
            .guideSheet())
        Self.waitUntil { other.attachedSheet?.contentLayoutRect.width == 300 }
        #expect(!GuideMenu.open(.voice, over: other))
        #expect(!navigation.isPresented)
        RunLoop.current.run(until: Date().addingTimeInterval(0.3))
        #expect(other.attachedSheet?.contentLayoutRect.width == 300)
        // Gone before the next window, whose guide it would otherwise queue behind its sheet too.
        Self.discard(other)

        let window = Self.appWindow(Color.clear.guideSheet())
        defer { Self.discard(window) }
        #expect(GuideMenu.open(nil, over: window))
        Self.waitUntil { window.attachedSheet != nil }
        #expect(GuideMenu.open(.koe, over: window))
        #expect(navigation.selection == .koe)
    }

    /// The root that holds the sheet goes with the guide up (the iPad's window turning compact):
    /// the guide closes, and does not come back by itself with the root.
    @Test func theGuideGoesWithItsRoot() {
        let navigation = GuideNavigation.shared
        defer { Self.reset() }
        let window = Self.appWindow(Color.clear.guideSheet())
        defer { Self.discard(window) }
        navigation.open(.voice)
        Self.waitUntil { window.attachedSheet != nil }

        window.contentView = NSHostingView(rootView: Color.clear.frame(width: Self.size.width, height: Self.size.height))
        Self.waitUntil { !navigation.isPresented }
        window.contentView = NSHostingView(rootView: Color.clear.frame(width: Self.size.width, height: Self.size.height)
            .guideSheet())
        RunLoop.current.run(until: Date().addingTimeInterval(0.3))
        #expect(window.attachedSheet == nil)
    }

    @Test func theSheetFitsTheWindow() {
        #expect(GuideSheetSize.fitting(CGSize(width: 1600, height: 1000)) == GuideSheetSize.preferred)
        #expect(GuideSheetSize.fitting(CGSize(width: 900, height: 600)) == CGSize(width: 804, height: 504))
        #expect(GuideSheetSize.fitting(CGSize(width: 500, height: 400)) == GuideSheetSize.minimum)
    }

    // MARK: - Helpers

    private static func reset() {
        GuideNavigation.shared.close()
        GuideNavigation.shared.selection = .quickstart
    }

    /// A window that keeps the frame it is given, off every screen, where AppKit would move a
    /// window onto one.
    private final class OffScreenWindow: NSWindow {
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
    }

    /// A window with `root` as its content, as the app's window has the guide's sheet on its root,
    /// shown far from every screen: nothing appears on the Mac's.
    private static func appWindow(_ root: some View) -> NSWindow {
        let window = OffScreenWindow(contentRect: CGRect(origin: CGPoint(x: -30_000, y: -30_000), size: size),
                                     styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView: root.frame(width: size.width, height: size.height))
        window.orderFront(nil)
        for _ in 0..<10 { RunLoop.current.run(until: Date().addingTimeInterval(0.02)) }
        return window
    }

    /// The window's content and its sheets go with it: nothing left watching the guide's state.
    private static func discard(_ window: NSWindow) {
        window.contentView = nil
        if let sheet = window.attachedSheet { window.endSheet(sheet) }
        window.close()
        RunLoop.current.run(until: Date().addingTimeInterval(0.05))
    }

    private static func waitUntil(_ condition: () -> Bool) {
        let deadline = Date().addingTimeInterval(5)
        while !condition(), Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.05))
        }
        #expect(condition())
    }
}
