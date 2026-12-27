// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The panel the project icon picker opens in: a popover without an arrow, placed
// as a submenu beside what opened it, and the view that marks where that is.

import AppKit
import SwiftUI

/// Where the picker opens, in screen coordinates (y up). Pure, so it is tested without a window.
enum ProjectIconPickerPlacement {
    /// The gap between the picker and the edge it opens past, and between it and the window's edges.
    static let gap: CGFloat = 6

    /// The picker's frame for its `size`: beside `anchor`, `gap` past `clearOf` (the sidebar's
    /// edge, which it never covers), its top on the anchor's top, as a submenu opens. When it does
    /// not fit there, under the anchor, its trailing edge on the anchor's. Always inside `window`.
    static func frame(size: CGSize, anchor: CGRect, clearOf: CGFloat, window: CGRect) -> CGRect {
        var origin = CGPoint(x: max(clearOf, anchor.minX) + gap, y: anchor.maxY - size.height)
        if origin.x + size.width > window.maxX - gap {
            origin = CGPoint(x: anchor.maxX - size.width, y: anchor.minY - gap - size.height)
        }
        origin.x = max(window.minX + gap, min(origin.x, window.maxX - gap - size.width))
        origin.y = max(window.minY + gap, min(origin.y, window.maxY - gap - size.height))
        return CGRect(origin: origin, size: size)
    }
}

/// The view a picker opens beside: the row, or the button, it is put behind with
/// `projectIconPickerAnchor`.
@MainActor
final class ProjectIconPickerAnchor {
    /// The view the picker opens beside, while it is in a window.
    weak var view: NSView?
}

extension View {
    /// Marks this view as where the picker of `anchor` opens.
    func projectIconPickerAnchor(_ anchor: ProjectIconPickerAnchor) -> some View {
        background(AnchorView(anchor: anchor))
    }
}

private struct AnchorView: NSViewRepresentable {
    let anchor: ProjectIconPickerAnchor

    func makeNSView(context: Context) -> NSView {
        let view = NSView()
        anchor.view = view
        return view
    }

    func updateNSView(_ nsView: NSView, context: Context) {
        anchor.view = nsView
    }
}

/// Opens and closes the picker: one at a time, in a panel that is a child of the anchor's
/// window. It closes when a choice is made (and then hands it over), with Escape, or when the
/// panel stops being the key window (a click anywhere else); the focus goes back to the window.
@MainActor
@Observable
final class ProjectIconPickerPresenter {
    /// The picker is open: the sidebar's row marks itself with the ring of a menu's target.
    private(set) var isOpen = false
    #if DEBUG
    /// A view capture opens the picker of the sidebar's row of the project this notification's
    /// object names, once the window is on screen and active (ViewCaptureTests).
    static let openForCaptures = Notification.Name("ProjectIconPickerPresenter.openForCaptures")
    /// The same for the header's button of the project's tabs (Context's, in the captures).
    static let openInHeaderForCaptures = Notification.Name("ProjectIconPickerPresenter.openInHeaderForCaptures")
    /// The open picker's panel, for the tests.
    var openPanel: ProjectIconPickerPanel? { panel }
    #endif
    @ObservationIgnored private var panel: ProjectIconPickerPanel?
    @ObservationIgnored private var model: ProjectIconPickerModel?
    @ObservationIgnored private var onChoose: ((ProjectIconPickerChoice) -> Void)?
    @ObservationIgnored private var monitors: [Any] = []
    @ObservationIgnored private var observers: [NSObjectProtocol] = []
    /// How the picker tells assistive apps what it shows (the tests record it).
    @ObservationIgnored var postAccessibility: (_ element: Any, _ notification: NSAccessibility.Notification) -> Void = {
        NSAccessibility.post(element: $0, notification: $1)
    }
    /// How the picker gets the app's keys before their window does (the tests keep what it is given).
    @ObservationIgnored var monitorKeys: (_ handle: @escaping (NSEvent) -> NSEvent?) -> Any? = {
        NSEvent.addLocalMonitorForEvents(matching: .keyDown, handler: $0)
    }

    /// Opens the picker beside `anchor`'s view, past the sidebar it is in with `pastSidebar` (past
    /// the view itself otherwise), and calls `onChoose` once it has closed with a choice. As a menu
    /// does, it leaves its window the key one: it takes the keys through a monitor of the app's
    /// events while it is open, and closes with a click elsewhere, when its window stops being the
    /// key one or when the app stops being the active one.
    func open(beside anchor: ProjectIconPickerAnchor, pastSidebar: Bool, state: ProjectIconPickerState,
              onChoose: @escaping (ProjectIconPickerChoice) -> Void) {
        close()
        guard let view = anchor.view, let window = view.window else { return }
        let model = ProjectIconPickerModel(state: state)
        let panel = ProjectIconPickerPanel(content: ProjectIconPickerView(model: model) { [weak self] in
            self?.choose($0)
        })
        // The row's window's light or dark, not the app's: a window may have its own.
        panel.appearance = window.effectiveAppearance
        let anchorRect = window.convertToScreen(view.convert(view.bounds, to: nil))
        let edge = (pastSidebar ? Self.sidebarEdge(of: view) : nil)
            .map { window.convertToScreen(CGRect(x: $0, y: 0, width: 0, height: 0)).minX }
        panel.setFrame(ProjectIconPickerPlacement.frame(size: panel.frame.size, anchor: anchorRect,
                                                        clearOf: edge ?? anchorRect.maxX, window: window.frame),
                       display: false)
        window.addChildWindow(panel, ordered: .above)
        panel.orderFront(nil)
        self.panel = panel
        self.model = model
        self.onChoose = onChoose
        isOpen = true
        monitors = [
            monitorKeys { [weak self] event in
                guard let self else { return event }
                return handle(event)
            },
            NSEvent.addLocalMonitorForEvents(matching: [.leftMouseDown, .rightMouseDown, .otherMouseDown, .scrollWheel]) { [weak self] event in
                MainActor.assumeIsolated { self?.handlePointer(event) }
                return event
            },
        ].compactMap { $0 }
        let center = NotificationCenter.default
        observers = [
            center.addObserver(forName: NSWindow.didResignKeyNotification, object: window, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.close() }
            },
            center.addObserver(forName: NSApplication.didResignActiveNotification, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.close() }
            },
        ]
        // VoiceOver goes to it as to a menu: the popover «Icon», then the cell the focus is on. Its
        // window keeps the keyboard's focus, so nothing else would tell it.
        postAccessibility(panel, .created)
        announceFocus()
    }

    /// Closes the picker without a choice.
    func close() {
        monitors.forEach(NSEvent.removeMonitor)
        monitors = []
        observers.forEach(NotificationCenter.default.removeObserver)
        observers = []
        model = nil
        onChoose = nil
        guard let panel else { return }
        self.panel = nil
        isOpen = false
        panel.parent?.removeChildWindow(panel)
        panel.orderOut(nil)
    }

    /// A key pressed while the picker is open: its command goes to the picker, and the key goes no
    /// further. Other keys stop here too, as in a menu, so they never reach the window behind; a
    /// key with Command closes the picker and goes on, to the app's menu.
    func handle(_ event: NSEvent) -> NSEvent? {
        guard let model else { return event }
        guard let command = Self.command(for: event) else {
            guard event.modifierFlags.contains(.command) else { return nil }
            close()
            return event
        }
        let focus = model.state.focus
        switch model.state.apply(command) {
        case .none: if model.state.focus != focus { announceFocus() }
        case .choose(let choice): choose(choice)
        case .close: close()
        }
        return nil
    }

    /// A click or the wheel while the picker is open: elsewhere it closes the picker, as a menu
    /// does (the row would scroll away from it), and goes on to what it lands on.
    func handlePointer(_ event: NSEvent) {
        if event.window !== panel { close() }
    }

    /// Tells assistive apps the focus is on its cell or entry, so VoiceOver reads it.
    private func announceFocus() {
        guard let spot = model?.state.focus, let element = panel?.accessibilityElement(at: spot) else { return }
        postAccessibility(element, .focusedUIElementChanged)
    }

    /// The picker's command for a key without Command, Control or Option: the arrows, Home and End
    /// move, Tab and Shift-Tab go from the grid to the entries, Enter and Space choose (not while
    /// they repeat), Escape closes.
    static func command(for event: NSEvent) -> ProjectIconPickerState.Command? {
        guard event.type == .keyDown, event.modifierFlags.isDisjoint(with: [.command, .control, .option]) else {
            return nil
        }
        switch event.specialKey {
        case .leftArrow?: return .move(.left)
        case .rightArrow?: return .move(.right)
        case .upArrow?: return .move(.up)
        case .downArrow?: return .move(.down)
        case .home?: return .move(.home)
        case .end?: return .move(.end)
        case .tab?: return .tab(backwards: event.modifierFlags.contains(.shift))
        case .backTab?: return .tab(backwards: true)
        case .carriageReturn?, .enter?, .newline?: return event.isARepeat ? nil : .activate
        default: break
        }
        switch event.charactersIgnoringModifiers {
        case " ": return event.isARepeat ? nil : .activate
        case "\u{1b}": return .close
        default: return nil
        }
    }

    private func choose(_ choice: ProjectIconPickerChoice) {
        let onChoose = onChoose
        close()
        onChoose?(choice)
    }

    /// The trailing edge, in its window's coordinates, of the sidebar `view` is in: the split
    /// view's pane that holds it, when it is the first one.
    static func sidebarEdge(of view: NSView) -> CGFloat? {
        var child: NSView = view
        while let parent = child.superview {
            if let split = parent as? NSSplitView, split.isVertical, split.arrangedSubviews.first === child {
                return child.convert(child.bounds, to: nil).maxX
            }
            child = parent
        }
        return nil
    }
}

/// The picker's window: borderless, with a menu's material, corners and shadow, sized to its
/// content. Like AppKit's completion lists it never becomes the key window nor activates the app,
/// so its window keeps looking active (a key window's sidebar, not a background one's); a click
/// on it reaches its content at once. It is announced as a popover named «Icon».
final class ProjectIconPickerPanel: NSPanel {
    static let cornerRadius: CGFloat = 12

    init<Content: View>(content: Content) {
        let hosting = FirstMouseHostingView(rootView: content)
        hosting.layoutSubtreeIfNeeded()
        let size = hosting.fittingSize
        super.init(contentRect: CGRect(origin: .zero, size: size), styleMask: [.borderless, .nonactivatingPanel],
                   backing: .buffered, defer: false)
        isReleasedWhenClosed = false
        isOpaque = false
        backgroundColor = .clear
        hasShadow = true
        hidesOnDeactivate = true
        let material = NSVisualEffectView(frame: CGRect(origin: .zero, size: size))
        material.material = .menu
        material.state = .active
        material.blendingMode = .behindWindow
        // The material's own mask: behind a borderless window a layer's corner radius may leave the
        // blur's corners square.
        material.maskImage = Self.roundedMask
        hosting.frame = material.bounds
        hosting.autoresizingMask = [.width, .height]
        material.addSubview(hosting)
        contentView = material
        setAccessibilityRole(.popover)
        setAccessibilityLabel(L10n.projectIcon)
    }

    /// The accessibility element of a cell or entry, by its identifier. SwiftUI builds them only
    /// while an assistive app is attached: nil otherwise.
    func accessibilityElement(at spot: ProjectIconPickerSpot) -> Any? {
        let identifier = ProjectIconPickerView.accessibilityIdentifier(spot)
        func find(in node: AnyObject) -> AnyObject? {
            let children: [Any] = node.accessibilityChildren?() ?? nil ?? []
            for case let child as AnyObject in children {
                if child.accessibilityIdentifier?() == identifier { return child }
                if let found = find(in: child) { return found }
            }
            return nil
        }
        return contentView.flatMap { find(in: $0) }
    }

    /// A rounded rectangle that stretches between its corners.
    private static let roundedMask: NSImage = {
        let side = cornerRadius * 2 + 1
        let image = NSImage(size: CGSize(width: side, height: side), flipped: false) { rect in
            NSColor.black.setFill()
            NSBezierPath(roundedRect: rect, xRadius: cornerRadius, yRadius: cornerRadius).fill()
            return true
        }
        image.capInsets = NSEdgeInsets(top: cornerRadius, left: cornerRadius, bottom: cornerRadius, right: cornerRadius)
        image.resizingMode = .stretch
        return image
    }()

    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }

    /// Its content takes the click that lands on a window that is not the key one.
    private final class FirstMouseHostingView<Root: View>: NSHostingView<Root> {
        override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }
    }
}
