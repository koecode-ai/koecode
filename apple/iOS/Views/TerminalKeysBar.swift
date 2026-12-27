// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The terminal's row of keys above the on-screen keyboard, only while there
// is no hardware keyboard.

import SwiftTerm
import UIKit

/// SwiftTerm gives every terminal a row of the keys the on-screen keyboard
/// lacks (Esc, Ctrl, Tab, the arrows, the function keys), as its
/// `inputAccessoryView`. UIKit shows an input accessory view whenever its
/// view is the first responder, with or without the on-screen keyboard: with
/// a hardware keyboard connected the row floated over the bottom of the
/// screen, with keys the keyboard already has. This keeps the row only while
/// no hardware keyboard is connected (`HardwareKeyboard`), and puts it back
/// when the keyboard goes.
@MainActor
final class TerminalKeysBar {
    private weak var terminal: SwiftTerm.TerminalView?
    /// The row SwiftTerm made for this terminal (its `TerminalAccessory`),
    /// kept while it is off.
    private let keys: UIView?
    private let keyboard: HardwareKeyboard
    private var observer: NSObjectProtocol?

    init(terminal: SwiftTerm.TerminalView, keyboard: HardwareKeyboard? = nil) {
        let keyboard = keyboard ?? .shared
        self.terminal = terminal
        self.keys = terminal.inputAccessoryView
        self.keyboard = keyboard
        apply()
        observer = keyboard.center.addObserver(forName: HardwareKeyboard.didChange, object: keyboard,
                                               queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.apply() }
        }
    }

    deinit {
        if let observer { keyboard.center.removeObserver(observer) }
    }

    private func apply() {
        guard let terminal else { return }
        let wanted = keyboard.isConnected ? nil : keys
        guard terminal.inputAccessoryView !== wanted else { return }
        terminal.inputAccessoryView = wanted
        // UIKit reads a first responder's input views again only when asked:
        // a keyboard connected while the terminal has the focus would leave
        // the row on screen until the focus moved.
        if terminal.isFirstResponder {
            terminal.reloadInputViews()
        }
    }
}
