// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import SwiftUI
import XCTest
@testable import KoeCode

/// The project icon picker that «Icon…» opens: `ProjectIcon` and its names against the common
/// source (../assets/project-icons/icons.json), what is offered and marked, the keyboard (the
/// desktop's `pickerMove`), choosing the same icon again with a picture, where the panel opens, and
/// the picker as assistive apps read it, laid out as a menu.
@MainActor
final class ProjectIconPickerTests: XCTestCase {

    private struct SourceIcon: Decodable {
        let name: String
        let symbol: String
        let en: String
        let es: String
    }

    /// The common source as it is on disk.
    private static func source() throws -> [SourceIcon] {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("assets/project-icons/icons.json")
        return try JSONDecoder().decode([SourceIcon].self, from: Data(contentsOf: url))
    }

    // MARK: - The list

    func testProjectIconIsTheCommonSourceInItsOrder() throws {
        let source = try Self.source()
        XCTAssertGreaterThan(source.count, 10)
        XCTAssertEqual(ProjectIcon.allCases.map { String(describing: $0) }, source.map(\.name))
        XCTAssertEqual(ProjectIcon.allCases.map(\.rawValue), source.map(\.symbol))
        XCTAssertEqual(ProjectIcon.default.rawValue, source[0].symbol, "the first icon is the default")
    }

    /// Each icon's name in the strings table of each language is the source's, and the app says
    /// the one of its language.
    func testEachIconIsNamedWithTheSourcesNameInEnglishAndSpanish() throws {
        let source = try Self.source()
        for language in ["en", "es"] {
            let path = try XCTUnwrap(Bundle.main.path(forResource: "ProjectIcons", ofType: "strings",
                                                      inDirectory: nil, forLocalization: language), language)
            let table = try XCTUnwrap(NSDictionary(contentsOfFile: path) as? [String: String], language)
            XCTAssertEqual(table.count, source.count, language)
            for icon in source {
                XCTAssertEqual(table[icon.name], language == "en" ? icon.en : icon.es, "\(language): \(icon.name)")
            }
        }
        let spanish = Bundle.main.preferredLocalizations.first?.hasPrefix("es") == true
        for (icon, entry) in zip(ProjectIcon.allCases, source) {
            XCTAssertEqual(icon.localizedName, spanish ? entry.es : entry.en)
        }
    }

    // MARK: - What it offers and marks

    func testTheProjectsIconIsMarkedAndFocusedUnpaintedWithCustomImageUnderTheGrid() {
        let state = ProjectIconPickerState(current: .star, offersIcons: true, offersPicture: true, hasPicture: false)
        XCTAssertEqual(state.icons, ProjectIcon.allCases)
        XCTAssertEqual(state.marked, ProjectIcon.allCases.firstIndex(of: .star))
        XCTAssertEqual(state.focus, .cell(5))
        XCTAssertNil(state.highlighted, "on opening only the project's icon shows marked")
        XCTAssertEqual(state.actions, [.picture], "no picture: nothing to remove")
    }

    /// The desktop's rule: no icon marked while a picture stands for it, the focus on the first;
    /// «Remove custom image» offered. The Mac's own projects build it from their summary.
    func testWithAPictureNoIconIsMarkedAndRemoveCustomImageIsOffered() {
        let picture = ProjectSummary(id: UUID(), name: "Web", color: "blue", icon: "star.fill", customIconData: Data([1]))
        let state = ProjectIconPickerState(project: picture)
        XCTAssertNil(state.marked)
        XCTAssertEqual(state.focus, .cell(0))
        XCTAssertEqual(state.actions, [.picture, .removePicture])

        let plain = ProjectSummary(id: UUID(), name: "Web", color: "blue", icon: "star.fill")
        XCTAssertEqual(ProjectIconPickerState(project: plain).marked, ProjectIcon.allCases.firstIndex(of: .star))
        XCTAssertEqual(ProjectIconPickerState(project: plain).actions, [.picture])
        // A symbol the list does not have (an agent may store any): none marked, not the default.
        let other = ProjectSummary(id: UUID(), name: "Web", color: "blue", icon: "waveform")
        XCTAssertNil(ProjectIconPickerState(project: other).marked)
    }

    /// Without `project.update` there is no grid; without `project.set_image` no entries.
    func testWhatTheEngineDoesNotTakeIsNotOffered() {
        let noIcons = ProjectIconPickerState(current: .star, offersIcons: false, offersPicture: true, hasPicture: true)
        XCTAssertEqual(noIcons.icons, [])
        XCTAssertNil(noIcons.marked)
        XCTAssertEqual(noIcons.focus, .action(0))
        let noPicture = ProjectIconPickerState(current: .star, offersIcons: true, offersPicture: false, hasPicture: true)
        XCTAssertEqual(noPicture.actions, [])
        let nothing = ProjectIconPickerState(current: nil, offersIcons: false, offersPicture: false, hasPicture: false)
        XCTAssertNil(nothing.focus)
        XCTAssertEqual(nothing.activate(), .none)
    }

    /// Choosing the project's own icon again drops its picture; without one it changes nothing.
    func testTheSameIconAgainStillRemovesThePicture() {
        let picture = ProjectSummary(id: UUID(), name: "Web", color: "blue", icon: "star.fill", customIconData: Data([1]))
        let plain = ProjectSummary(id: UUID(), name: "Web", color: "blue", icon: "star.fill")
        XCTAssertTrue(ProjectIconPickerChoice.icon(.star).changesIcon(of: picture))
        XCTAssertFalse(ProjectIconPickerChoice.icon(.star).changesIcon(of: plain))
        XCTAssertTrue(ProjectIconPickerChoice.icon(.heart).changesIcon(of: plain))
        XCTAssertFalse(ProjectIconPickerChoice.removePicture.changesIcon(of: picture))
    }

    // MARK: - The keyboard

    /// The desktop's `pickerMove`: rows of seven over twenty icons, then two entries.
    func testMoveRowsOfSevenOverTwentyIconsThenTwoEntries() {
        func move(_ key: ProjectIconPickerState.Key, _ from: ProjectIconPickerSpot, stop: Int = 0) -> ProjectIconPickerSpot? {
            ProjectIconPickerState.move(key, from: from, cells: 20, actions: 2, columns: 7, stop: stop)
        }
        XCTAssertEqual(move(.right, .cell(6)), .cell(7))
        XCTAssertEqual(move(.left, .cell(7)), .cell(6))
        XCTAssertNil(move(.right, .cell(19)), "no wrapping at the end")
        XCTAssertNil(move(.left, .cell(0)), "nor at the start")
        XCTAssertEqual(move(.down, .cell(12)), .cell(19), "nothing below, a row further down: the last icon")
        XCTAssertEqual(move(.down, .cell(13)), .cell(19))
        XCTAssertEqual(move(.down, .cell(14)), .action(0), "from the last row to the first entry")
        XCTAssertEqual(move(.up, .cell(16)), .cell(9))
        XCTAssertNil(move(.up, .cell(3)))
        XCTAssertEqual(move(.home, .cell(9)), .cell(0))
        XCTAssertEqual(move(.end, .cell(2)), .cell(19))
        XCTAssertEqual(move(.down, .action(0)), .action(1))
        XCTAssertNil(move(.down, .action(1)))
        XCTAssertEqual(move(.up, .action(1)), .action(0))
        XCTAssertEqual(move(.up, .action(0), stop: 15), .cell(15), "back to the last cell the focus was on")
        XCTAssertEqual(move(.home, .action(1)), .action(0))
        XCTAssertEqual(move(.end, .action(0)), .action(1))
        XCTAssertNil(move(.left, .action(0)))
        XCTAssertNil(ProjectIconPickerState.move(.down, from: .cell(18), cells: 20, actions: 0, columns: 7, stop: 0))
        XCTAssertNil(ProjectIconPickerState.move(.up, from: .action(0), cells: 0, actions: 2, columns: 7, stop: 0))
    }

    /// The desktop's sequence: the arrows both ways, Home and End, the focus painted from the first
    /// key, and Enter choosing the focused icon.
    func testTheArrowsHomeAndEndPaintTheFocusAndEnterChoosesIt() {
        var state = ProjectIconPickerState(current: .star, offersIcons: true, offersPicture: true, hasPicture: false)
        let last = ProjectIcon.allCases.count - 1
        state.press(.right)
        XCTAssertEqual(state.highlighted, .cell(6))
        state.press(.down)
        XCTAssertEqual(state.focus, .cell(13))
        state.press(.down)
        XCTAssertEqual(state.focus, .cell(last))
        state.press(.down)
        XCTAssertEqual(state.focus, .action(0))
        state.press(.up)
        XCTAssertEqual(state.focus, .cell(last))
        state.press(.home)
        state.press(.up)
        state.press(.left)
        XCTAssertEqual(state.focus, .cell(0))
        state.press(.end)
        state.press(.up)
        state.press(.left)
        XCTAssertEqual(state.focus, .cell(last - ProjectIconPickerState.columns - 1))
        XCTAssertEqual(state.activate(), .choose(.icon(ProjectIcon.allCases[last - ProjectIconPickerState.columns - 1])))
    }

    /// Tab: the grid is one stop (the last cell the focus was on), then each entry, and back.
    func testTabGoesFromTheGridToTheEntriesAndBack() {
        var state = ProjectIconPickerState(current: .star, offersIcons: true, offersPicture: true, hasPicture: true)
        state.press(.right)
        state.tab(backwards: false)
        XCTAssertEqual(state.focus, .action(0))
        XCTAssertEqual(state.activate(), .choose(.picture))
        state.tab(backwards: false)
        XCTAssertEqual(state.focus, .action(1))
        XCTAssertEqual(state.activate(), .choose(.removePicture))
        state.tab(backwards: false)
        XCTAssertEqual(state.focus, .cell(6), "back to the grid's stop")
        state.tab(backwards: true)
        XCTAssertEqual(state.focus, .action(1))

        var unmoved = ProjectIconPickerState(current: nil, offersIcons: true, offersPicture: true, hasPicture: false)
        unmoved.tab(backwards: false)
        XCTAssertEqual(unmoved.highlighted, .action(0), "Tab paints the focus too")
    }

    /// The pointer moves the focus, as in a menu, and paints it.
    func testThePointerMovesAndPaintsTheFocus() {
        var state = ProjectIconPickerState(current: nil, offersIcons: true, offersPicture: true, hasPicture: false)
        XCTAssertNil(state.highlighted)
        state.point(at: .cell(3))
        XCTAssertEqual(state.highlighted, .cell(3))
        state.point(at: .action(0))
        XCTAssertEqual(state.highlighted, .action(0))
        state.press(.up)
        XCTAssertEqual(state.focus, .cell(3), "Up from the entry: the last cell the pointer was on")
        state.point(at: .action(5))
        XCTAssertEqual(state.focus, .cell(3), "nothing there")
    }

    // MARK: - Where it opens

    func testItOpensAsASubmenuPastTheSidebarInsideTheWindow() {
        let window = CGRect(x: 0, y: 0, width: 1200, height: 800)
        let size = CGSize(width: 224, height: 130)
        let row = CGRect(x: 10, y: 600, width: 280, height: 44)
        // Beside the row, 6 past the sidebar's edge, its top on the row's top.
        XCTAssertEqual(ProjectIconPickerPlacement.frame(size: size, anchor: row, clearOf: 300, window: window),
                       CGRect(x: 306, y: 644 - 130, width: 224, height: 130))
        // A row near the bottom: lifted inside the window.
        let low = CGRect(x: 10, y: 20, width: 280, height: 44)
        XCTAssertEqual(ProjectIconPickerPlacement.frame(size: size, anchor: low, clearOf: 300, window: window).minY, 6)
        // A button at the window's trailing edge: under it, its trailing edge on the button's.
        let button = CGRect(x: 1080, y: 700, width: 110, height: 24)
        XCTAssertEqual(ProjectIconPickerPlacement.frame(size: size, anchor: button, clearOf: button.maxX, window: window),
                       CGRect(x: 1190 - 224, y: 700 - 6 - 130, width: 224, height: 130))
    }

    // MARK: - As assistive apps read it

    /// The grid is a group named «Icon» with a button per icon, named by its name, the project's
    /// selected, then the image actions below the grid.
    func testThePickerAsAssistiveAppsReadItLaidOutAsAMenu() throws {
        Self.setAssistiveAppAttached(true)
        defer { Self.setAssistiveAppAttached(false) }
        let state = ProjectIconPickerState(current: .star, offersIcons: true, offersPicture: true, hasPicture: true)
        var chosen: [ProjectIconPickerChoice] = []
        let panel = ProjectIconPickerPanel(content: ProjectIconPickerView(model: ProjectIconPickerModel(state: state)) {
            chosen.append($0)
        })
        spin()
        XCTAssertEqual(panel.accessibilityRole(), .popover)
        XCTAssertEqual(panel.accessibilityLabel(), L10n.projectIcon)

        let elements = Self.elements(in: try XCTUnwrap(panel.contentView))
        let group = try XCTUnwrap(elements.first { $0.name == L10n.projectIcon }, "the grid's group")
        XCTAssertNotEqual(group.role, .button)
        let cells = elements.filter { $0.role == .button && ProjectIcon.allCases.map(\.localizedName).contains($0.name) }
        XCTAssertEqual(cells.map(\.name), ProjectIcon.allCases.map(\.localizedName), "top to bottom, left to right")
        XCTAssertEqual(cells.filter(\.selected).map(\.name), [ProjectIcon.star.localizedName])
        XCTAssertEqual(cells[7].frame.minX, cells[0].frame.minX, accuracy: 0.5, "seven to a row")

        let entries = elements.filter { [L10n.customImage, L10n.removeCustomImage].contains($0.name) }
        XCTAssertEqual(entries.map(\.name), [L10n.customImage, L10n.removeCustomImage])
        for entry in entries {
            XCTAssertGreaterThanOrEqual(entry.frame.height, 22 - 0.5, entry.name)
        }

        XCTAssertTrue(cells[3].press())
        XCTAssertTrue(entries[1].press())
        XCTAssertEqual(chosen, [.icon(ProjectIcon.allCases[3]), .removePicture])
    }

    // MARK: - Opening and closing

    /// «Icon…» opens it in a child panel of the row's window, beside the row and in the window's
    /// light or dark, which stays the key window, as with a menu; a choice closes it and then
    /// reaches the host; closing it hands over nothing.
    func testItOpensBesideTheRowAndAChoiceOrClosingClosesIt() throws {
        let (window, anchor) = try Self.rowWindow()
        defer { window.orderOut(nil) }
        // Dark whatever the app is: the panel follows its window, not the app.
        window.appearance = NSAppearance(named: .darkAqua)
        let presenter = ProjectIconPickerPresenter()
        var chosen: [ProjectIconPickerChoice] = []
        presenter.open(beside: anchor, pastSidebar: true,
                       state: ProjectIconPickerState(current: .star, offersIcons: true, offersPicture: true, hasPicture: false)) {
            chosen.append($0)
        }
        spin()
        XCTAssertTrue(presenter.isOpen)
        let panel = try XCTUnwrap(window.childWindows?.first as? ProjectIconPickerPanel)
        XCTAssertTrue(panel.isVisible)
        let row = try XCTUnwrap(anchor.view)
        let rowFrame = window.convertToScreen(row.convert(row.bounds, to: nil))
        XCTAssertGreaterThan(panel.frame.minX, rowFrame.maxX, "past the row itself")
        XCTAssertEqual(panel.frame.maxY, rowFrame.maxY, accuracy: 0.5, "its top on the row's")
        XCTAssertEqual(panel.effectiveAppearance.bestMatch(from: [.aqua, .darkAqua]), .darkAqua)

        Self.setAssistiveAppAttached(true)
        defer { Self.setAssistiveAppAttached(false) }
        spin()
        let heart = try XCTUnwrap(Self.elements(in: try XCTUnwrap(panel.contentView))
            .first { $0.name == ProjectIcon.heart.localizedName })
        XCTAssertTrue(heart.press())
        spin()
        XCTAssertFalse(presenter.isOpen)
        XCTAssertNil(window.childWindows?.first)
        XCTAssertFalse(panel.isVisible)
        XCTAssertEqual(chosen, [.icon(.heart)])

        presenter.open(beside: anchor, pastSidebar: true,
                       state: ProjectIconPickerState(current: .star, offersIcons: true, offersPicture: true, hasPicture: false)) {
            chosen.append($0)
        }
        spin()
        XCTAssertTrue(presenter.isOpen)
        presenter.close()
        XCTAssertFalse(presenter.isOpen)
        XCTAssertNil(window.childWindows?.first)
        XCTAssertEqual(chosen, [.icon(.heart)], "closed without a choice")
    }

    /// The picker leaves its window the key one (its sidebar keeps an active window's look): the
    /// panel never becomes key nor activates the app, not even when asked to, and it closes when its
    /// window stops being the key one or the app the active one. Whether the window stays key is
    /// checked on a screen, where the app is active (ViewCaptureTests' projectIconPicker): the
    /// tests' app is not, so none of its windows is key.
    func testThePanelNeverTakesTheKeyWindow() throws {
        let (window, anchor) = try Self.rowWindow()
        defer { window.orderOut(nil) }
        let presenter = ProjectIconPickerPresenter()
        let open = {
            presenter.open(beside: anchor, pastSidebar: true,
                           state: ProjectIconPickerState(current: .star, offersIcons: true, offersPicture: true,
                                                         hasPicture: false)) { _ in }
        }
        open()
        spin()
        let panel = try XCTUnwrap(presenter.openPanel)
        XCTAssertFalse(panel.canBecomeKey)
        XCTAssertTrue(panel.styleMask.contains(.nonactivatingPanel))
        panel.makeKey()
        spin()
        XCTAssertFalse(panel.isKeyWindow, "asked to, it still does not take it")

        NotificationCenter.default.post(name: NSWindow.didResignKeyNotification, object: window)
        XCTAssertFalse(presenter.isOpen, "its window no longer key: closed")
        open()
        XCTAssertTrue(presenter.isOpen)
        NotificationCenter.default.post(name: NSApplication.didResignActiveNotification, object: NSApp)
        XCTAssertFalse(presenter.isOpen, "the app no longer active: closed")
    }

    /// While it is open the picker takes the keys its window would get: the arrows move, Enter
    /// chooses, Escape closes; any other key stops there too, and a key with Command closes it and
    /// goes on to the app's menu. A click or the wheel elsewhere closes it.
    func testItTakesTheKeysAndAClickOrTheWheelElsewhereClosesIt() throws {
        let (window, anchor) = try Self.rowWindow()
        defer { window.orderOut(nil) }
        let presenter = ProjectIconPickerPresenter()
        var chosen: [ProjectIconPickerChoice] = []
        let open = {
            presenter.open(beside: anchor, pastSidebar: true,
                           state: ProjectIconPickerState(current: .star, offersIcons: true, offersPicture: true,
                                                         hasPicture: false)) { chosen.append($0) }
        }
        open()
        // Star is the sixth icon: Down goes a row of seven further, to the thirteenth.
        XCTAssertNil(presenter.handle(Self.key(NSDownArrowFunctionKey, code: 125)))
        XCTAssertNil(presenter.handle(Self.key("a", code: 0)), "a letter goes no further")
        XCTAssertNil(presenter.handle(Self.key("\r", code: 36, repeating: true)), "a held Enter chooses nothing")
        XCTAssertTrue(presenter.isOpen)
        XCTAssertNil(presenter.handle(Self.key("\r", code: 36)))
        XCTAssertFalse(presenter.isOpen)
        XCTAssertEqual(chosen, [.icon(ProjectIcon.allCases[12])])

        open()
        XCTAssertNil(presenter.handle(Self.key("\u{1b}", code: 53)))
        XCTAssertFalse(presenter.isOpen)
        let after = Self.key("a", code: 0)
        XCTAssertTrue(presenter.handle(after) === after, "closed, it takes nothing")

        open()
        let paste = Self.key("v", code: 9, modifiers: .command)
        XCTAssertTrue(presenter.handle(paste) === paste, "a Command key goes on to the app's menu")
        XCTAssertFalse(presenter.isOpen, "closed before it acts")

        open()
        let panel = try XCTUnwrap(presenter.openPanel)
        presenter.handlePointer(Self.click(in: panel))
        XCTAssertTrue(presenter.isOpen, "a click on the picker leaves it open")
        presenter.handlePointer(Self.click(in: window))
        XCTAssertFalse(presenter.isOpen)

        open()
        presenter.handlePointer(Self.wheel())
        XCTAssertFalse(presenter.isOpen, "the wheel elsewhere closes it")
        XCTAssertEqual(chosen, [.icon(ProjectIcon.allCases[12])])
    }

    /// What the picker's monitor gives back is what the window behind gets: nothing of a key it takes.
    func testTheKeysItTakesNeverReachTheWindowBehind() throws {
        let (window, anchor) = try Self.rowWindow()
        defer { window.orderOut(nil) }
        let presenter = ProjectIconPickerPresenter()
        var monitor: ((NSEvent) -> NSEvent?)?
        presenter.monitorKeys = { monitor = $0; return nil }
        presenter.open(beside: anchor, pastSidebar: true,
                       state: ProjectIconPickerState(current: .star, offersIcons: true, offersPicture: true,
                                                     hasPicture: false)) { _ in }
        defer { presenter.close() }
        let handle = try XCTUnwrap(monitor)
        XCTAssertNil(handle(Self.key("a", code: 0)))
        XCTAssertNil(handle(Self.key(NSDownArrowFunctionKey, code: 125)))
        let paste = Self.key("v", code: 9, modifiers: .command)
        XCTAssertTrue(handle(paste) === paste, "a Command key goes on to the app's menu")
    }

    /// VoiceOver follows the keys, as in a menu, though the panel never takes the keyboard's
    /// focus: on opening the picker announces itself and the cell the focus is on (the project's
    /// icon), and each key that moves the focus announces the cell or entry it lands on; one that
    /// does not move it announces nothing.
    func testVoiceOverIsToldWhereTheFocusGoes() throws {
        Self.setAssistiveAppAttached(true)
        defer { Self.setAssistiveAppAttached(false) }
        let (window, anchor) = try Self.rowWindow()
        defer { window.orderOut(nil) }
        let presenter = ProjectIconPickerPresenter()
        var posted: [(AnyObject, NSAccessibility.Notification)] = []
        presenter.postAccessibility = { posted.append(($0 as AnyObject, $1)) }
        presenter.open(beside: anchor, pastSidebar: true,
                       state: ProjectIconPickerState(current: .star, offersIcons: true, offersPicture: true, hasPicture: false)) { _ in }
        let panel = try XCTUnwrap(presenter.openPanel)
        func announced() -> [String] {
            defer { posted = [] }
            return posted.map { element, notification in
                element === panel ? "\(notification.rawValue) popover"
                    : "\(notification.rawValue) \(element.accessibilityLabel?() ?? nil ?? "?")"
            }
        }
        let focused = NSAccessibility.Notification.focusedUIElementChanged.rawValue
        XCTAssertEqual(announced(), ["\(NSAccessibility.Notification.created.rawValue) popover",
                                     "\(focused) \(ProjectIcon.star.localizedName)"])
        _ = presenter.handle(Self.key(NSRightArrowFunctionKey, code: 124))
        XCTAssertEqual(announced(), ["\(focused) \(ProjectIcon.heart.localizedName)"])
        _ = presenter.handle(Self.key(NSHomeFunctionKey, code: 115))
        XCTAssertEqual(announced(), ["\(focused) \(ProjectIcon.allCases[0].localizedName)"])
        _ = presenter.handle(Self.key(NSHomeFunctionKey, code: 115))
        XCTAssertEqual(announced(), [], "already there: the focus stays, nothing to tell")
        _ = presenter.handle(Self.key("\t", code: 48))
        XCTAssertEqual(announced(), ["\(focused) \(L10n.customImage)"])
        presenter.close()
    }

    /// The keys as the picker reads them: Tab and Shift-Tab, Space, Home and End; not with Control,
    /// Option or Command.
    func testTheKeysCommands() {
        typealias C = ProjectIconPickerState.Command
        XCTAssertEqual(ProjectIconPickerPresenter.command(for: Self.key("\t", code: 48)), C.tab(backwards: false))
        XCTAssertEqual(ProjectIconPickerPresenter.command(for: Self.key("\t", code: 48, modifiers: .shift)), C.tab(backwards: true))
        XCTAssertEqual(ProjectIconPickerPresenter.command(for: Self.key(NSBackTabCharacter, code: 48, modifiers: .shift)),
                       C.tab(backwards: true))
        XCTAssertEqual(ProjectIconPickerPresenter.command(for: Self.key(" ", code: 49)), C.activate)
        XCTAssertEqual(ProjectIconPickerPresenter.command(for: Self.key(NSHomeFunctionKey, code: 115)), C.move(.home))
        XCTAssertEqual(ProjectIconPickerPresenter.command(for: Self.key(NSEndFunctionKey, code: 119)), C.move(.end))
        XCTAssertEqual(ProjectIconPickerPresenter.command(for: Self.key(NSLeftArrowFunctionKey, code: 123)), C.move(.left))
        XCTAssertNil(ProjectIconPickerPresenter.command(for: Self.key(NSLeftArrowFunctionKey, code: 123, modifiers: .option)))
        XCTAssertNil(ProjectIconPickerPresenter.command(for: Self.key(NSLeftArrowFunctionKey, code: 123, modifiers: .control)))
    }

    // MARK: - Helpers

    /// A window that keeps the frame it is given, off every screen, where AppKit would move a
    /// window onto one.
    private final class OffScreenWindow: NSWindow {
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
    }

    /// A window with a row the picker opens beside, shown, as a row's window is, but far from every
    /// screen: nothing appears on the Mac's.
    private static func rowWindow() throws -> (NSWindow, ProjectIconPickerAnchor) {
        let anchor = ProjectIconPickerAnchor()
        let window = OffScreenWindow(contentRect: CGRect(x: -30_000, y: -30_000, width: 900, height: 600),
                                     styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView: VStack {
            Text(verbatim: "Web").frame(width: 200, height: 40).projectIconPickerAnchor(anchor)
            Spacer()
        }.padding(.top, 100).frame(width: 900, height: 600, alignment: .topLeading))
        window.orderFront(nil)
        for _ in 0..<10 { RunLoop.current.run(until: Date().addingTimeInterval(0.02)) }
        return (window, anchor)
    }

    private static func key(_ character: Int, code: UInt16, modifiers: NSEvent.ModifierFlags = []) -> NSEvent {
        key(String(Character(UnicodeScalar(UInt16(character))!)), code: code, modifiers: modifiers)
    }

    private static func key(_ characters: String, code: UInt16, modifiers: NSEvent.ModifierFlags = [],
                            repeating: Bool = false) -> NSEvent {
        NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: modifiers, timestamp: 0, windowNumber: 0,
                         context: nil, characters: characters, charactersIgnoringModifiers: characters,
                         isARepeat: repeating, keyCode: code)!
    }

    /// The wheel turned, over no window of the app.
    private static func wheel() -> NSEvent {
        NSEvent(cgEvent: CGEvent(scrollWheelEvent2Source: nil, units: .pixel, wheelCount: 1,
                                 wheel1: -3, wheel2: 0, wheel3: 0)!)!
    }

    private static func click(in window: NSWindow) -> NSEvent {
        NSEvent.mouseEvent(with: .leftMouseDown, location: CGPoint(x: 10, y: 10), modifierFlags: [], timestamp: 0,
                           windowNumber: window.windowNumber, context: nil, eventNumber: 0, clickCount: 1, pressure: 1)!
    }

    /// What an assistive app does when it attaches (VoiceOver, Accessibility Inspector): it sets
    /// the app's AXEnhancedUserInterface, and only then does SwiftUI build its elements.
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
        let selected: Bool
        let frame: CGRect

        func press() -> Bool { object.accessibilityPerformPress?() ?? false }
    }

    /// The accessibility elements under `view`, top to bottom and left to right, with their label.
    /// SwiftUI's elements are asked through their Objective-C methods.
    private static func elements(in view: NSView) -> [Element] {
        var found: [Element] = []
        func walk(_ node: AnyObject, depth: Int) {
            guard depth < 40 else { return }
            let children: [Any] = node.accessibilityChildren?() ?? nil ?? []
            for case let child as AnyObject in children {
                let label: String = child.accessibilityLabel?() ?? nil ?? ""
                let role: NSAccessibility.Role? = child.accessibilityRole?() ?? nil
                if child.isAccessibilityElement?() == true || !label.isEmpty {
                    found.append(Element(object: child, name: label, role: role,
                                         selected: child.isAccessibilitySelected?() ?? false,
                                         frame: child.accessibilityFrame?() ?? .zero))
                }
                if role != .button { walk(child, depth: depth + 1) }
            }
        }
        walk(view, depth: 0)
        // The screen's y grows upwards.
        return found.sorted { abs($0.frame.maxY - $1.frame.maxY) > 0.5 ? $0.frame.maxY > $1.frame.maxY : $0.frame.minX < $1.frame.minX }
    }
}
