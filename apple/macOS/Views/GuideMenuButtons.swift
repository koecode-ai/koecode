// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Help menu's ways into the guide on the Mac: the guide and the version history, in the
// guide's sheet over the app's window (`GuideNavigation.open`, `guideSheet()`).

import AppKit
import SwiftUI

/// A Help menu entry that opens the guide's sheet on `page` (or where it was), bringing the app's
/// window forward first: the menu works with the window closed (hidden, `WindowCloseProxy`).
private struct GuideMenuEntry: View {
    let title: String
    var page: GuidePage?
    var shortcut: KeyboardShortcut?
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        Button(title) {
            openWindow(id: KoeCodeApp.mainWindowID)
            if !GuideMenu.open(page, over: NSApp.windows.first(where: { KoeCodeApp.isMainWindow($0) })) {
                NSSound.beep()
            }
        }
        .keyboardShortcut(shortcut)
    }
}

/// The Help menu's way into the guide's sheet.
@MainActor
enum GuideMenu {
    /// Opens the guide over `window`, the app's; with the guide up, it goes to `page`. Not while
    /// another of its sheets is up (a new session, the pairing…): the guide's would only queue behind
    /// it and show by itself once that one closes. False then, and the menu beeps, as AppKit does for
    /// what a sheet blocks.
    @discardableResult
    static func open(_ page: GuidePage?, over window: NSWindow?) -> Bool {
        let navigation = GuideNavigation.shared
        if window?.attachedSheet != nil, !navigation.isPresented {
            return false
        }
        navigation.open(page)
        return true
    }
}

/// Help menu entry, in place of the default "search help" item, which has no
/// help book behind it.
struct GuideMenuButton: View {
    var body: some View {
        GuideMenuEntry(title: L10n.guideOpen, shortcut: KeyboardShortcut("?", modifiers: .command))
    }
}

/// Help menu entry for the version history.
struct WhatsNewMenuButton: View {
    var body: some View {
        GuideMenuEntry(title: L10n.whatsNewMenu, page: .whatsNew)
    }
}
