// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import SwiftUI
import XCTest
@testable import KoeCode

/// The island of Settings read from the stack (`SettingsIsland`): the breadcrumbs, whether the
/// back button shows and its label, and the stack's menu that holding it down opens.
final class SettingsIslandTests: XCTestCase {
    private let session = UUID()
    private let engine = UUID()

    private var names: NavigationPlaceNames {
        let session = session, engine = engine
        return NavigationPlaceNames(session: { $0 == session ? "Reconexión del iPad" : nil },
                                    engine: { $0 == engine ? "Mac mini" : nil })
    }

    private func island(_ stack: AppNavigation) -> SettingsIsland { SettingsIsland(stack, names: names) }

    /// The base alone: no breadcrumbs, no back button, an empty menu.
    func testTheBaseAloneHasNoBackButton() {
        let island = island(AppNavigation(layout: .wide, base: .session(session)))
        XCTAssertEqual(island.crumbs, [])
        XCTAssertFalse(island.showsBack)
        XCTAssertNil(island.backLabel)
        XCTAssertNil(island.backHelp(shortcut: "⌘["))
        XCTAssertEqual(island.menu, [])
    }

    /// Settings over a session: back names the session; «Settings» cannot be pressed, the section is current.
    func testASectionOverTheSessionLeadsBackToIt() {
        var stack = AppNavigation(layout: .wide, base: .session(session))
        stack.open()
        stack.section(.engines)
        let island = island(stack)
        XCTAssertEqual(island.crumbs, [
            .init(title: L10n.settings, target: nil, isCurrent: false),
            .init(title: L10n.settingsEngines, target: nil, isCurrent: true),
        ])
        XCTAssertEqual(island.backPlace, .base(.session(session)))
        XCTAssertEqual(island.backLabel, L10n.backTo(place: "Reconexión del iPad"))
        XCTAssertEqual(island.backHelp(shortcut: "⌘["),
                       L10n.backToShortcut(place: "Reconexión del iPad", shortcut: "⌘["))
        XCTAssertEqual(island.backHelp(shortcut: nil), L10n.backTo(place: "Reconexión del iPad"))
    }

    /// Settings › Engines › Mac mini from the list: «Engines» is pressed (up) and back leads to it.
    func testAnEngineFromTheListLeadsBackToEngines() {
        var stack = AppNavigation(layout: .wide, base: .session(session))
        stack.open()
        stack.section(.engines)
        stack.push(.engine(engine))
        let island = island(stack)
        XCTAssertEqual(island.crumbs, [
            .init(title: L10n.settings, target: nil, isCurrent: false),
            .init(title: L10n.settingsEngines, target: .section(.engines), isCurrent: false),
            .init(title: "Mac mini", target: nil, isCurrent: true),
        ])
        XCTAssertEqual(island.backLabel, L10n.backTo(place: L10n.settingsEngines))
        XCTAssertEqual(island.menu.map(\.title), [L10n.settingsEngines, "Reconexión del iPad"])
        XCTAssertEqual(island.menu.map(\.steps), [1, 2])
    }

    /// The engine opened from the session's «Engine details»: the breadcrumbs still say where it
    /// is, back says where you were.
    func testAnEngineFromALinkLeadsBackToTheSession() {
        var stack = AppNavigation(layout: .wide, base: .session(session))
        stack.push(.engine(engine))
        let island = island(stack)
        XCTAssertEqual(island.crumbs.map(\.title), [L10n.settings, L10n.settingsEngines, "Mac mini"])
        XCTAssertEqual(island.crumbs[1].target, .section(.engines))
        XCTAssertEqual(island.backPlace, .base(.session(session)))
        XCTAssertEqual(island.backLabel, L10n.backTo(place: "Reconexión del iPad"))

        // Pressing «Engines» swaps the page for the list; back still leads to the session.
        stack.up(.section(.engines))
        XCTAssertEqual(stack.settings, [.section(.engines)])
        XCTAssertEqual(SettingsIsland(stack, names: names).backPlace, .base(.session(session)))
    }

    /// A license from the list of licenses: each level has its breadcrumb, and back goes up one,
    /// never out of the section.
    func testALicenseHasItsListAndItsSectionAbove() {
        var stack = AppNavigation(layout: .wide, base: .session(session))
        stack.open()
        stack.section(.help)
        stack.push(.licenses)
        XCTAssertEqual(island(stack).crumbs, [
            .init(title: L10n.settings, target: nil, isCurrent: false),
            .init(title: SettingsCategory.help.displayName, target: .section(.help), isCurrent: false),
            .init(title: L10n.settingsLicenses, target: nil, isCurrent: true),
        ])
        stack.push(.license("SwiftTerm"))
        let license = island(stack)
        XCTAssertEqual(license.crumbs.map(\.title), [L10n.settings, SettingsCategory.help.displayName,
                                                     L10n.settingsLicenses, "SwiftTerm"])
        XCTAssertEqual(license.crumbs.map(\.target), [nil, .section(.help), .licenses, nil])
        XCTAssertEqual(license.backLabel, L10n.backTo(place: L10n.settingsLicenses))
        stack.back()
        XCTAssertEqual(stack.top, .licenses)
        stack.back()
        XCTAssertEqual(stack.top, .section(.help))
    }

    /// «Sign In» on an engine that needs Pro: Account over the engine's page, and back returns to it.
    func testSigningInFromAnEngineLeadsBackToIt() {
        var stack = AppNavigation(layout: .wide, base: .session(session))
        stack.open()
        stack.section(.engines)
        stack.push(.engine(engine))
        stack.push(.section(.account))
        XCTAssertEqual(island(stack).crumbs.map(\.title), [L10n.settings, SettingsCategory.account.displayName])
        XCTAssertEqual(island(stack).backLabel, L10n.backTo(place: "Mac mini"))
        stack.back()
        XCTAssertEqual(stack.enginePage, engine)
    }

    /// The home and Koe are named as places too.
    func testTheHomeAndKoeAreNamed() {
        var home = AppNavigation(layout: .wide)
        home.open()
        XCTAssertEqual(island(home).backLabel, L10n.backTo(place: L10n.navigationHome))
        var koe = AppNavigation(layout: .wide, base: .koe)
        koe.open()
        XCTAssertEqual(island(koe).backLabel, L10n.backTo(place: L10n.settingsKoe))
    }

    /// The stack's menu: the nearest place first, and choosing one goes there through `back`.
    func testChoosingFromTheMenuGoesThere() {
        var stack = AppNavigation(layout: .phone, base: .session(session))
        stack.open()
        stack.section(.engines)
        stack.push(.engine(engine))
        let menu = island(stack).menu
        XCTAssertEqual(menu.map(\.place), [.settings(.section(.engines)), .settings(.root), .base(.session(session))])
        XCTAssertEqual(menu.map(\.title), [SettingsCategory.engines.displayName, L10n.settings, "Reconexión del iPad"])

        var toRoot = stack
        toRoot.back(steps: menu[1].steps)
        XCTAssertEqual(toRoot.settings, [.root])

        var toBase = stack
        toBase.back(steps: menu[2].steps)
        XCTAssertFalse(toBase.isInSettings)
        XCTAssertEqual(toBase.base, .session(session))
    }
}

/// The keyboard in Settings on the Mac, over the session that stays mounted under it
/// (`SettingsBackKeys`), in a window off screen.
@MainActor
final class SettingsBackKeysTests: XCTestCase {
    @MainActor @Observable
    final class Screen {
        var inSettings = false
        var backs = 0
        var draft = ""
        var address = ""
    }

    private struct Window: View {
        @Bindable var screen: Screen

        var body: some View {
            ZStack {
                ChatBarTextView(text: $screen.draft, height: .constant(40), onSubmit: {})
                    .opacity(screen.inSettings ? 0 : 1)
                if screen.inSettings {
                    TextField("", text: $screen.address)
                        .background(SettingsBackKeys(returnsToSession: { !screen.inSettings },
                                                     back: { screen.backs += 1 }))
                }
            }
            .frame(width: 400, height: 300)
        }
    }

    private let screen = Screen()
    private var window: NSWindow!

    override func setUp() async throws {
        try await super.setUp()
        window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 400, height: 300), styleMask: [.titled],
                          backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView: Window(screen: screen))
        settle()
    }

    override func tearDown() async throws {
        window.contentView = nil
        window = nil
        try await super.tearDown()
    }

    private func settle() {
        for _ in 0..<6 {
            RunLoop.main.run(until: Date().addingTimeInterval(0.03))
            window.contentView?.layoutSubtreeIfNeeded()
        }
    }

    private func find<T: NSView>(_ type: T.Type, in view: NSView? = nil) -> T? {
        guard let view = view ?? window.contentView else { return nil }
        if let found = view as? T { return found }
        return view.subviews.lazy.compactMap { self.find(type, in: $0) }.first
    }

    private func key(_ characters: String, code: UInt16, _ flags: NSEvent.ModifierFlags = [], in window: NSWindow? = nil) throws -> NSEvent {
        try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: flags, timestamp: 0,
                                       windowNumber: (window ?? self.window).windowNumber, context: nil,
                                       characters: characters, charactersIgnoringModifiers: characters,
                                       isARepeat: false, keyCode: code))
    }

    /// Writing in the chat, then Settings: the keyboard leaves the hidden field, so Esc and ⌘[ go
    /// back; on the session again, the chat has it as before.
    func testTheHiddenChatFieldLosesTheKeyboard() throws {
        let chat = try XCTUnwrap(find(NSTextView.self))
        XCTAssertTrue(window.makeFirstResponder(chat))

        screen.inSettings = true
        settle()
        XCTAssertFalse(window.firstResponder is NSText, "what is typed would go to the hidden field")
        let keys = try XCTUnwrap(find(SettingsBackKeys.KeysView.self))
        XCTAssertTrue(keys.handles(try key("\u{1b}", code: 53)))
        XCTAssertTrue(keys.handles(try key("[", code: 33, .command)))
        XCTAssertFalse(keys.handles(try key("\u{1b}", code: 53, .shift)))
        XCTAssertFalse(keys.handles(try key("a", code: 0)))

        screen.inSettings = false
        settle()
        XCTAssertTrue(window.firstResponder === chat)
    }

    /// A field of Settings itself keeps its keys.
    func testAFieldOfSettingsKeepsItsKeys() throws {
        screen.inSettings = true
        settle()
        let keys = try XCTUnwrap(find(SettingsBackKeys.KeysView.self))
        let field = try XCTUnwrap(find(NSTextField.self))
        XCTAssertTrue(window.makeFirstResponder(field))
        settle()
        XCTAssertTrue(window.firstResponder is NSText)
        XCTAssertFalse(keys.handles(try key("\u{1b}", code: 53)))
    }

    /// The rule both platforms ask: not from a text field, nor under a dialog.
    func testTheRule() {
        XCTAssertTrue(SettingsBackKeyRule.goesBack(editingText: false, coveredByDialog: false))
        XCTAssertFalse(SettingsBackKeyRule.goesBack(editingText: true, coveredByDialog: false))
        XCTAssertFalse(SettingsBackKeyRule.goesBack(editingText: false, coveredByDialog: true))
    }
}
