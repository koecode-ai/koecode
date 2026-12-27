// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Every click or tap that lands on a session's panels, wherever it goes: a SwiftUI gesture never
// sees the ones a terminal, a web page, a text field or a list takes for itself, and a panel takes
// the focus with any of them (`PanelTreeView`'s `onFocus`). The other way round, after a keyboard
// shortcut moved the focus, it gives the keyboard to the view drawn in the focused panel.

import SwiftUI
#if os(macOS)
import AppKit
#else
import UIKit
#endif

/// Reports the point (in its own space, top-left origin) of every press that lands within its
/// bounds, without taking it from the view it goes to: placed behind the panels, as large as they
/// are, it is never hit itself. On the Mac it watches the window's mouse-downs (a local event
/// monitor, which sees each one before it is dispatched); on the iPad, the touches that begin in
/// the window (a gesture recognizer on the window that never recognizes, so the touch goes on to
/// its view and to every other recognizer as before).
///
/// Each new `keyboardRequest` gives the keyboard to the view drawn at the middle of `focusedFrame`
/// (in the same space), or to the nearest view around it that takes the keyboard and lies within
/// that panel. The Mac also uses this request when returning to an already visible session.
/// Its terminals receive the request directly through the panel environment.
struct PanelPressTracker {
    let onPress: (CGPoint) -> Void
    var keyboardRequest: Int = 0
    var focusedFrame: CGRect? = nil
    #if os(macOS)
    var primaryOnly = false
    #endif

    /// The request is handled once the update that asked for it is drawn: a panel just opened has
    /// its views in the window only then.
    private func handOff(_ request: Int, from last: inout Int, to give: @escaping @MainActor (CGRect) -> Void) {
        guard request != last else { return }
        last = request
        guard let frame = focusedFrame else { return }
        DispatchQueue.main.async { give(frame) }
    }
}

#if os(macOS)
extension PanelPressTracker: NSViewRepresentable {
    func makeNSView(context: Context) -> PanelPressTrackingView {
        let view = PanelPressTrackingView()
        view.primaryOnly = primaryOnly
        view.onPress = onPress
        view.keyboardRequest = keyboardRequest
        return view
    }

    func updateNSView(_ view: PanelPressTrackingView, context: Context) {
        view.primaryOnly = primaryOnly
        view.onPress = onPress
        handOff(keyboardRequest, from: &view.keyboardRequest) { [weak view] frame in view?.giveKeyboard(to: frame) }
    }

    static func dismantleNSView(_ view: PanelPressTrackingView, coordinator: ()) {
        view.stopWatching()
    }
}

final class PanelPressTrackingView: NSView {
    var onPress: ((CGPoint) -> Void)?
    var keyboardRequest = 0
    var primaryOnly = false
    private var monitor: Any?

    override var isFlipped: Bool { true }

    /// Never the target of a click: the panels in front of it get them all.
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        stopWatching()
        guard window != nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.leftMouseDown, .rightMouseDown, .otherMouseDown]) { [weak self] event in
            MainActor.assumeIsolated { self?.observe(event) }
            return event
        }
    }

    func stopWatching() {
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
    }

    /// A press in this view's window, inside its bounds. Sheets, popovers and menus are windows of
    /// their own, so a press in one of them is never taken for one on the panels below.
    private func observe(_ event: NSEvent) {
        guard let window, event.window === window else { return }
        let point = convert(event.locationInWindow, from: nil)
        guard visibleRect.contains(point), !isHiddenOrHasHiddenAncestor,
              !primaryOnly || event.type == .leftMouseDown else { return }
        onPress?(point)
    }

    /// The keyboard to the view a click at the middle of `panel` (in this view's space) would go
    /// to, or to its nearest ancestor within the panel that takes it; else to the window itself.
    func giveKeyboard(to panel: CGRect) {
        guard let window, window.attachedSheet == nil, !(window.firstResponder is NSText),
              let content = window.contentView else { return }
        let root = content.superview ?? content
        // Closing a split moves the surviving view. Hit-test its new bounds,
        // even if AppKit has not yet laid out the hosting view this turn.
        content.layoutSubtreeIfNeeded()
        let inWindow = convert(panel, to: nil).insetBy(dx: -1, dy: -1)
        let middle = convert(CGPoint(x: panel.midX, y: panel.midY), to: nil)
        var candidate = root.hitTest(root.convert(middle, from: nil))
        while let view = candidate, inWindow.contains(view.convert(view.bounds, to: nil)) {
            if view is RendererAwareTerminalView { return }
            if view.acceptsFirstResponder {
                window.makeFirstResponder(view)
                return
            }
            candidate = view.superview
        }
        window.makeFirstResponder(nil)
    }
}
#else
extension PanelPressTracker: UIViewRepresentable {
    func makeUIView(context: Context) -> PanelPressTrackingView {
        let view = PanelPressTrackingView()
        view.onPress = onPress
        view.keyboardRequest = keyboardRequest
        return view
    }

    func updateUIView(_ view: PanelPressTrackingView, context: Context) {
        view.onPress = onPress
        handOff(keyboardRequest, from: &view.keyboardRequest) { [weak view] frame in view?.giveKeyboard(to: frame) }
    }

    static func dismantleUIView(_ view: PanelPressTrackingView, coordinator: ()) {
        view.stopWatching()
    }
}

final class PanelPressTrackingView: UIView {
    var onPress: ((CGPoint) -> Void)?
    var keyboardRequest = 0
    private var observer: TouchObserver?

    override init(frame: CGRect) {
        super.init(frame: frame)
        // Never the target of a touch: the panels in front of it get them all.
        isUserInteractionEnabled = false
        backgroundColor = .clear
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) is not used")
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        stopWatching()
        guard let window else { return }
        let observer = TouchObserver { [weak self] touch in self?.observe(touch) }
        window.addGestureRecognizer(observer)
        self.observer = observer
    }

    func stopWatching() {
        if let observer { observer.view?.removeGestureRecognizer(observer) }
        observer = nil
    }

    /// A touch inside this view's bounds, on a view of the same screen: a sheet or a popover
    /// presented over the panels is another view controller's view, so a touch in it is not one
    /// on the panels below.
    private func observe(_ touch: UITouch) {
        let point = touch.location(in: self)
        guard bounds.contains(point), let screen = owningScreenView,
              touch.view?.isDescendant(of: screen) == true else { return }
        onPress?(point)
    }

    /// The keyboard to the view a touch at the middle of `panel` (in this view's space) would go
    /// to, or to its nearest ancestor within the panel that takes it; else no view keeps it.
    func giveKeyboard(to panel: CGRect) {
        guard let window else { return }
        let inWindow = convert(panel, to: window).insetBy(dx: -1, dy: -1)
        var candidate = window.hitTest(convert(CGPoint(x: panel.midX, y: panel.midY), to: window), with: nil)
        while let view = candidate, inWindow.contains(view.convert(view.bounds, to: window)) {
            if view.canBecomeFirstResponder, view.becomeFirstResponder() { return }
            candidate = view.superview
        }
        window.endEditing(true)
    }

    /// The root view of the view controller this view is drawn in.
    private var owningScreenView: UIView? {
        var responder: UIResponder? = self
        while let current = responder {
            if let controller = current as? UIViewController { return controller.view }
            responder = current.next
        }
        return nil
    }
}

/// Sees every touch that begins in its window and lets it go on: it fails at once, cancels
/// nothing, delays nothing and goes along with every other recognizer.
private final class TouchObserver: UIGestureRecognizer, UIGestureRecognizerDelegate {
    private let onTouch: (UITouch) -> Void

    init(onTouch: @escaping (UITouch) -> Void) {
        self.onTouch = onTouch
        super.init(target: nil, action: nil)
        cancelsTouchesInView = false
        delaysTouchesBegan = false
        delaysTouchesEnded = false
        delegate = self
    }

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {
        if let touch = touches.first { onTouch(touch) }
        state = .failed
    }

    func gestureRecognizer(_ gestureRecognizer: UIGestureRecognizer,
                           shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool {
        true
    }
}
#endif
