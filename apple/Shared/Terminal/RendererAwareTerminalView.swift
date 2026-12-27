// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// SwiftTerm's view as the app's terminals use it: the Mac's engine terminals
// (`MacTerminal`) and the iOS remote terminal.

#if os(macOS) || os(iOS)
import Foundation
import os
import SwiftTerm
#if os(iOS)
import UIKit
#else
import AppKit
#endif

/// Draws with Metal once the view is in a window, since SwiftTerm can only
/// switch renderer then, and lets it go out of any window, where it would
/// only hold memory. Without a Metal device SwiftTerm refuses it
/// (`MetalError.deviceUnavailable`) and the view keeps drawing with Core
/// Graphics, its own default. Used by the Mac's terminals and the iOS
/// remote terminal.
final class RendererAwareTerminalView: SwiftTerm.TerminalView {
    /// Whether terminals draw with Metal. Only the capture tests turn it
    /// off: off screen, and on a virtual machine's GPU, Metal comes out
    /// blank.
    static var drawsWithMetal = true

    /// Takes the clipboard's images, where the terminal's programs cannot read this device's
    /// clipboard: a session's on another computer. Without it a paste is SwiftTerm's.
    var onPasteImages: ((PastedImages) -> Void)?
    /// Ctrl+V pastes them too: it is an agent's own key for the clipboard's image, which it would look
    /// for on its computer. In a shell it is no paste (vim's block selection), and without an image
    /// it is always the key.
    var controlVPastesImages = false

    #if os(macOS)
    override func paste(_ sender: Any) {
        if !pasteImages(from: .general) { super.paste(sender) }
    }

    /// Whether `board`'s paste is of images, now on their way.
    func pasteImages(from board: NSPasteboard) -> Bool {
        guard let onPasteImages, let images = PastedImages(board) else { return false }
        onPasteImages(images)
        return true
    }

    func isControlV(_ event: NSEvent) -> Bool {
        controlVPastesImages && window != nil && event.window === window && window?.firstResponder === self
            && event.modifierFlags.intersection([.control, .command, .option, .shift]) == .control
            && event.charactersIgnoringModifiers?.lowercased() == "v"
    }

    /// SwiftTerm's `keyDown` cannot be overridden: Ctrl+V is seen before any view gets it, while
    /// the terminal is in a window.
    private var controlVMonitor: Any?

    private func followControlV() {
        if let controlVMonitor { NSEvent.removeMonitor(controlVMonitor) }
        controlVMonitor = window == nil || !controlVPastesImages ? nil
            : NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
                guard let self, self.isControlV(event), self.pasteImages(from: .general) else { return event }
                return nil
            }
    }
    #else
    override func paste(_ sender: Any?) {
        if !pasteImages(from: .general) { super.paste(sender) }
    }

    /// Whether `board`'s paste is of images, now on their way.
    func pasteImages(from board: UIPasteboard) -> Bool {
        guard let onPasteImages, let images = PastedImages(board) else { return false }
        onPasteImages(images)
        return true
    }

    /// The V after the Ctrl of the keys bar.
    override func insertText(_ text: String) {
        if controlVPastesImages, controlModifier, text.lowercased() == "v", pasteImages(from: .general) {
            controlModifier = false
            return
        }
        super.insertText(text)
    }

    /// A press left out of here is none of SwiftTerm's: it reports the end only of those it reported.
    override func pressesBegan(_ presses: Set<UIPress>, with event: UIPressesEvent?) {
        let pasting = presses.filter { press in
            guard controlVPastesImages, let key = press.key, key.keyCode == .keyboardV else { return false }
            return key.modifierFlags.intersection([.control, .command, .alternate, .shift]) == .control
        }
        guard !pasting.isEmpty, pasteImages(from: .general) else {
            super.pressesBegan(presses, with: event)
            return
        }
        let rest = presses.subtracting(pasting)
        if !rest.isEmpty { super.pressesBegan(rest, with: event) }
    }
    #endif

    #if os(macOS)
    override func viewDidEndLiveResize() {
        super.viewDidEndLiveResize()
        // SwiftTerm defers live grid changes to a render frame that may never arrive
        // after a full-screen transition. Commit the final geometry synchronously.
        super.setFrameSize(frame.size)
    }
    #endif

    /// The terminals' look on the Mac, the iPad and the iPhone: Menlo, the dark theme, and
    /// SwiftTerm's own cursor in the text's color. The cursor follows the focus by itself
    /// (`caretViewTracksFocus`): it blinks while the terminal is the first responder, the view the
    /// keys go to, and shows as a hollow box while it is not. That is the one place that decides
    /// it, on every platform: the Mac's focus and the iPad's keyboard both come down to the first
    /// responder.
    func applyAppearance() {
        #if os(macOS)
        if let menlo = NSFont(name: "Menlo", size: 13) ?? NSFont(name: "Monaco", size: 13) { font = menlo }
        nativeBackgroundColor = NSColor(red: 0.102, green: 0.102, blue: 0.118, alpha: 1) // #1a1a1e
        nativeForegroundColor = NSColor(red: 0.898, green: 0.898, blue: 0.898, alpha: 1) // #e5e5e5
        #else
        // Smaller than the Mac's, for more columns on a phone.
        font = UIFont(name: "Menlo", size: 11) ?? UIFont.monospacedSystemFont(ofSize: 11, weight: .regular)
        nativeBackgroundColor = UIColor(red: 0.102, green: 0.102, blue: 0.118, alpha: 1) // #1a1a1e
        nativeForegroundColor = UIColor(red: 0.898, green: 0.898, blue: 0.898, alpha: 1) // #e5e5e5
        #endif
        caretViewTracksFocus = true
    }

    /// SwiftTerm refuses to drop Metal while a frame is being prepared off
    /// main; the teardown is retried shortly after.
    private static let busyRetryDelay: TimeInterval = 0.1
    private static let busyRetryLimit = 20

    #if os(macOS)
    /// How many terminals out of any window keep their Metal renderer.
    /// Turning Metal back on builds a new command queue, empty glyph atlases
    /// and compiles the shader library from source, which is too slow for a
    /// session switch. Out of a window SwiftTerm's frame driver
    /// is unbound and suspended, so a kept renderer does not draw; it only
    /// holds its drawables and atlases, hence the small bound.
    static let offWindowMetalCapacity = 3

    private struct WeakTerminal {
        weak var view: RendererAwareTerminalView?
    }

    /// Terminals out of any window that still have Metal, least recent first.
    private static var offWindowMetalTerminals: [WeakTerminal] = []

    /// False once the owner stopped the terminal (its session was closed or
    /// deleted): it then drops Metal on leaving the window instead of
    /// waiting among the recent ones.
    var keepsMetalOffWindow = true {
        didSet {
            guard !keepsMetalOffWindow, window == nil else { return }
            releaseOffWindowMetal()
        }
    }

    /// Set by the terminal's owner, which batches the output of a terminal out
    /// of any window.
    var onWindowChanged: (() -> Void)?

    #if os(macOS)
    override func mouseDown(with event: NSEvent) {
        // With Metal the click's hit view is SwiftTerm's drawing surface, which does not
        // accept first responder: AppKit gives it no focus and the event only reaches us up
        // the responder chain. Without this, a click in the terminal does not bring the
        // focus back once it has gone elsewhere (a click in the sidebar).
        if window?.firstResponder !== self {
            _ = window?.makeFirstResponder(self)
        }
        super.mouseDown(with: event)
    }
    #endif

    /// Focus asked for while out of any window. SwiftUI runs `updateNSView`
    /// before it mounts the representable's view, in a later layout pass,
    /// and whatever the caller queued on the main queue can run in between:
    /// without this the request is lost and the keys beep.
    private var takesFocusOnAttach = false

    /// Makes the terminal the first responder, now or as soon as it enters
    /// a window. Returns false when it could not take focus right away.
    @discardableResult
    func requestFocus() -> Bool {
        guard let window else {
            takesFocusOnAttach = true
            return false
        }
        takesFocusOnAttach = false
        guard window.attachedSheet == nil, !(window.firstResponder is NSText) else { return false }
        return window.firstResponder === self || window.makeFirstResponder(self)
    }

    func releasePanelFocus() {
        takesFocusOnAttach = false
        if let window, window.firstResponder === self {
            window.makeFirstResponder(nil)
        }
    }

    /// A pending request only holds for the container it was made in: one
    /// that never reached a window must not take focus on a later mount.
    override func viewWillMove(toSuperview newSuperview: NSView?) {
        super.viewWillMove(toSuperview: newSuperview)
        takesFocusOnAttach = false
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        followControlV()
        onWindowChanged?()
        if window == nil {
            if isUsingMetalRenderer {
                if keepsMetalOffWindow {
                    Self.rememberOffWindow(self)
                } else {
                    releaseOffWindowMetal()
                }
            }
            return
        }
        Self.forgetOffWindow(self)
        syncRenderer()
        if takesFocusOnAttach {
            requestFocus()
        }
    }

    private static func rememberOffWindow(_ view: RendererAwareTerminalView) {
        forgetOffWindow(view)
        offWindowMetalTerminals.append(WeakTerminal(view: view))
        while offWindowMetalTerminals.count > offWindowMetalCapacity {
            offWindowMetalTerminals.removeFirst().view?.releaseOffWindowMetal()
        }
    }

    private static func forgetOffWindow(_ view: RendererAwareTerminalView) {
        offWindowMetalTerminals.removeAll { $0.view == nil || $0.view === view }
    }

    /// Falls back to the CoreText path, where redraws are no-ops without a
    /// window; Metal comes back through syncRenderer on re-attach.
    private func releaseOffWindowMetal() {
        Self.forgetOffWindow(self)
        guard window == nil, isUsingMetalRenderer else { return }
        syncRenderer()
    }
    #else
    /// Whether the program in the terminal tracks the mouse (DECSET 1000, 1002 or 1003), as
    /// SwiftTerm last said (`mouseModeChanged`).
    private(set) var programTracksMouse = false

    /// The tap that gives the keyboard to a terminal whose program tracks the mouse. SwiftTerm hands
    /// a tap on such a terminal without the keyboard to the program as a click and leaves the
    /// keyboard away (only a double tap brings it), so on the iPad and the iPhone nothing typed
    /// reached an agent whose interface tracks the mouse (Qwen Code, OpenCode): the terminal never
    /// became first responder. The tap still reaches the program as a click. Over a program that does
    /// not track the mouse SwiftTerm's own first tap already brings the keyboard, and this one does
    /// nothing. The iOS counterpart of the Mac's `mouseDown`.
    private lazy var keyboardTap: UITapGestureRecognizer = {
        let tap = UITapGestureRecognizer(target: self, action: #selector(tapped(_:)))
        tap.cancelsTouchesInView = false
        tap.delaysTouchesEnded = false
        tap.delegate = TapAlongside.shared
        return tap
    }()

    nonisolated override func mouseModeChanged(source: Terminal) {
        super.mouseModeChanged(source: source)
        let tracks = source.mouseMode != .off
        DispatchQueue.main.async { [weak self] in
            MainActor.assumeIsolated { self?.programTracksMouse = tracks }
        }
    }

    /// The keyboard asked for while out of any window (`requestKeyboard`): taken once the view
    /// enters one.
    private var takesKeyboardOnAttach = false

    /// Makes the terminal the first responder, now or as soon as it enters a window: the iOS
    /// counterpart of the Mac's `requestFocus`. SwiftUI makes the view before it puts it in a
    /// window, so a request made then waits for it. Whether the keyboard may come is its caller's.
    func requestKeyboard() {
        guard window != nil else {
            takesKeyboardOnAttach = true
            return
        }
        takesKeyboardOnAttach = false
        _ = becomeFirstResponder()
    }

    /// A tap on the terminal: the keyboard, when it is away and the program tracks the mouse.
    @objc func tapped(_ tap: UITapGestureRecognizer) {
        guard tap.state == .ended, allowMouseReporting, programTracksMouse, !isFirstResponder else { return }
        _ = becomeFirstResponder()
    }

    weak var panelRequest: PanelKeyboardRequest?

    override func didMoveToWindow() {
        super.didMoveToWindow()
        if keyboardTap.view == nil { addGestureRecognizer(keyboardTap) }
        if window == nil {
            // Same as macOS: out of any window SwiftTerm would keep the
            // MTKView and its screen-sized drawables alive and keep drawing
            // on every update. A terminal that leaves the window (page or
            // chat/terminal toggle on the iPhone) drops to CoreText until
            // it is back in a window.
            syncRenderer()
            return
        }
        syncRenderer()
        deliverPanelKeyboard()
        if takesKeyboardOnAttach {
            takesKeyboardOnAttach = false
            // An automatic reveal can mount the agent while the composer is being edited.
            if window?.isEditingText == false { _ = becomeFirstResponder() }
        }
    }
    #endif

    /// On the Mac, a terminal out of any window that is among the recent
    /// ones keeping Metal.
    private var isKeptOffWindow: Bool {
        #if os(macOS)
        Self.offWindowMetalTerminals.contains { $0.view === self }
        #else
        false
        #endif
    }

    /// Metal while in a window (or kept off-window), CoreText otherwise.
    /// Re-evaluated on each retry, so a later attach or detach wins.
    private func syncRenderer(attempt: Int = 0) {
        let wanted = Self.drawsWithMetal && (window != nil || isKeptOffWindow)
        guard wanted != isUsingMetalRenderer else { return }
        do {
            try setUseMetal(wanted)
        } catch MetalError.rendererBusy {
            guard attempt < Self.busyRetryLimit else {
                Logger.terminal.notice("SwiftTerm Metal renderer still busy, keeping it")
                return
            }
            DispatchQueue.main.asyncAfter(deadline: .now() + Self.busyRetryDelay) { [weak self] in
                self?.syncRenderer(attempt: attempt + 1)
            }
        } catch {
            // No Metal device (or its pipeline failed): SwiftTerm keeps Core Graphics.
            Logger.terminal.error("SwiftTerm Metal renderer unavailable, drawing with Core Graphics: \(String(describing: error), privacy: .public)")
        }
    }
}

#if os(iOS)
/// Lets the keyboard's tap (`RendererAwareTerminalView.keyboardTap`) be recognized alongside
/// SwiftTerm's own taps, which then still hand the tap to the program.
@MainActor
private final class TapAlongside: NSObject, UIGestureRecognizerDelegate {
    static let shared = TapAlongside()

    func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer,
                           shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool {
        true
    }
}
#endif
#endif
