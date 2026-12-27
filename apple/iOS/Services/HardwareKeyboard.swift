// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Whether a hardware keyboard is connected to the iPhone or iPad, as the
// system reports it.

import Foundation
import GameController

/// Whether a hardware keyboard (a Magic Keyboard, a Smart Keyboard, one over
/// Bluetooth or USB) is connected, from GameController: `GCKeyboard.coalesced`
/// is the one keyboard that stands for all the connected ones, and the system
/// posts `GCKeyboardDidConnect` when the first connects and
/// `GCKeyboardDidDisconnect` when the last goes. It is the system's own
/// answer: nothing here guesses from the on-screen keyboard's frame or from
/// timings.
///
/// Views that put on-screen keys of their own above the keyboard (the
/// terminal's row of Esc, Ctrl and the arrows) hide them while one is
/// connected, since its keys are those. They observe `didChange`.
///
/// It also sees the keyboard's Escape for the voice conversation
/// (`onEscape`, `VoiceEscapeKey`): GameController reports every key of a
/// hardware keyboard to the app, besides the view with the keyboard, which
/// gets it as always. UIKit offers no earlier look: a key command loses the
/// key to the view with the keyboard.
@MainActor
final class HardwareKeyboard {
    static let shared = HardwareKeyboard()

    /// Posted on the main queue, on the monitor's notification center, when
    /// `isConnected` changes.
    static let didChange = Notification.Name("KoeHardwareKeyboardDidChange")

    private(set) var isConnected: Bool

    /// Called on the main actor when the hardware keyboard's Escape goes down.
    var onEscape: (() -> Void)?
    var onKeyDown: (() -> Void)?

    /// Where GameController's notifications are read and `didChange` is posted.
    let center: NotificationCenter
    private var observers: [NSObjectProtocol] = []

    /// `center` is where GameController posts and where `didChange` goes; the
    /// tests pass one of their own and post GameController's notifications.
    init(center: NotificationCenter = .default, isConnected: Bool = GCKeyboard.coalesced != nil) {
        self.center = center
        self.isConnected = isConnected
        observers = [
            center.addObserver(forName: .GCKeyboardDidConnect, object: nil, queue: .main) { [weak self] note in
                let keyboard = note.object as? GCKeyboard
                MainActor.assumeIsolated {
                    self?.update(true)
                    self?.listen(to: keyboard ?? GCKeyboard.coalesced)
                }
            },
            center.addObserver(forName: .GCKeyboardDidDisconnect, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.update(false) }
            },
        ]
        listen(to: GCKeyboard.coalesced)
    }

    deinit {
        observers.forEach(center.removeObserver)
    }

    /// A key of the hardware keyboard went down (`pressed`) or up.
    func keyChanged(_ code: GCKeyCode, pressed: Bool) {
        guard pressed else { return }
        onKeyDown?()
        if code == .escape { onEscape?() }
    }

    private func listen(to keyboard: GCKeyboard?) {
        keyboard?.keyboardInput?.keyChangedHandler = { [weak self] _, _, code, pressed in
            Task { @MainActor in self?.keyChanged(code, pressed: pressed) }
        }
    }

    private func update(_ connected: Bool) {
        guard connected != isConnected else { return }
        isConnected = connected
        center.post(name: Self.didChange, object: self)
    }
}
