// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A tab of the iPad's session bar as a drag source onto the panels (`PanelDropOverlay`), with its
// menu. The drag and the menu are UIKit interactions on one view: on the same view the system
// coordinates them, so a long press shows the menu and moving the finger then lifts the tab and
// closes the menu, while with a trackpad a click and drag drags at once and a secondary click
// shows the menu. SwiftUI's own drag on iOS gives no drag-end callback before iOS 27
// (`onDragSessionUpdated`), and its closure runs on the long press that only opens the menu; the
// interaction's delegate says when the session really begins and when it ends
// (`SessionTabDragMonitor`). What the drag shows under the finger or the pointer is
// `SessionTabDragChip`, the same on the Mac.

import SwiftUI

/// What a dragged tab looks like on its way to the panels, on the Mac and the iPad: its symbol and
/// its name on a small card, so the user sees what they carry and not a copy of the tab bar's
/// button, whose snapshot on the iPad is a black block.
struct SessionTabDragChip: View {
    let tab: SessionTab

    static let cornerRadius: CGFloat = 10

    var body: some View {
        HStack(spacing: 7) {
            Image(systemName: tab.icon)
                .font(.system(size: 15, weight: .semibold))
                .foregroundStyle(Color.accentColor)
            Text(tab.label)
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(.primary)
                .lineLimit(1)
        }
        .padding(.horizontal, 12)
        .frame(height: 36)
        .background(
            RoundedRectangle(cornerRadius: Self.cornerRadius, style: .continuous)
                .fill(Self.background)
        )
        .overlay(
            RoundedRectangle(cornerRadius: Self.cornerRadius, style: .continuous)
                .strokeBorder(Color.primary.opacity(0.12), lineWidth: 1)
        )
    }

    private static var background: Color {
        #if os(macOS)
        Color(nsColor: .windowBackgroundColor)
        #else
        Color(uiColor: .secondarySystemGroupedBackground)
        #endif
    }
}

#if os(iOS)
import UIKit
import UniformTypeIdentifiers

/// Laid over the tab's icon: the view that holds the tab's drag and menu interactions. The tap
/// stays the button's (`TabClickGesture`), and so does what VoiceOver reads.
struct SessionTabDragSource: UIViewRepresentable {
    let tab: SessionTab
    /// The tab's menu (`SessionPanels.menu`); none, no menu.
    let menu: [SessionTabMenuEntry]
    let onSelect: (SessionTabMenuEntry.Kind) -> Void

    func makeCoordinator() -> SessionTabDragCoordinator {
        SessionTabDragCoordinator(tab: tab, monitor: .shared)
    }

    func makeUIView(context: Context) -> UIView {
        let view = UIView()
        view.backgroundColor = .clear
        view.isAccessibilityElement = false
        let drag = UIDragInteraction(delegate: context.coordinator)
        // The iPad only: an iPhone wide enough for the session bar keeps the menu alone.
        drag.isEnabled = UIDevice.current.userInterfaceIdiom == .pad
        view.addInteraction(drag)
        view.addInteraction(UIContextMenuInteraction(delegate: context.coordinator))
        return view
    }

    func updateUIView(_ view: UIView, context: Context) {
        context.coordinator.tab = tab
        context.coordinator.menu = menu
        context.coordinator.onSelect = onSelect
    }
}

/// The delegate of a tab's drag and menu interactions.
@MainActor
final class SessionTabDragCoordinator: NSObject, UIDragInteractionDelegate, UIContextMenuInteractionDelegate {
    var tab: SessionTab
    var menu: [SessionTabMenuEntry] = []
    var onSelect: (SessionTabMenuEntry.Kind) -> Void = { _ in }
    private let monitor: SessionTabDragMonitor

    init(tab: SessionTab, monitor: SessionTabDragMonitor) {
        self.tab = tab
        self.monitor = monitor
    }

    // MARK: Drag

    /// Asked on the lift, which is also the long press that opens the menu: nothing begins here.
    func dragInteraction(_ interaction: UIDragInteraction, itemsForBeginning session: any UIDragSession) -> [UIDragItem] {
        let payload = SessionTabDragPayload(tab: tab)
        let provider = NSItemProvider()
        // Only this process sees the tab: another app's drop gets nothing.
        provider.registerDataRepresentation(forTypeIdentifier: UTType.koeSessionTab.identifier,
                                            visibility: .ownProcess) { completion in
            completion(try? JSONEncoder().encode(payload), nil)
            return nil
        }
        let item = UIDragItem(itemProvider: provider)
        item.localObject = tab
        let style = interaction.view?.traitCollection.userInterfaceStyle ?? .unspecified
        let tab = tab
        item.previewProvider = {
            guard let chip = Self.chip(for: tab, style: style) else { return nil }
            return UIDragPreview(view: chip, parameters: Self.chipParameters(of: chip))
        }
        return [item]
    }

    /// The tab never leaves the app: no other app, and no new window at the screen's edge.
    func dragInteraction(_ interaction: UIDragInteraction, sessionIsRestrictedToDraggingApplication session: any UIDragSession) -> Bool {
        true
    }

    /// The tab is lifted and the finger, or the pointer, starts moving it away.
    func dragInteraction(_ interaction: UIDragInteraction, sessionWillBegin session: any UIDragSession) {
        monitor.dragSessionWillBegin(tab)
    }

    /// After the drop, or the cancel, and its animation.
    func dragInteraction(_ interaction: UIDragInteraction, session: any UIDragSession, didEndWith operation: UIDropOperation) {
        monitor.dragSessionDidEnd()
    }

    /// The tab lifts into its chip, where it is: the system grows it from the tab, and the drag
    /// carries it (`previewProvider`).
    func dragInteraction(_ interaction: UIDragInteraction, previewForLifting item: UIDragItem, session: any UIDragSession) -> UITargetedDragPreview? {
        guard let view = interaction.view,
              let chip = Self.chip(for: tab, style: view.traitCollection.userInterfaceStyle) else { return nil }
        return UITargetedDragPreview(view: chip, parameters: Self.chipParameters(of: chip),
                                     target: UIDragPreviewTarget(container: view, center: view.bounds.center))
    }

    // MARK: Menu

    func contextMenuInteraction(_ interaction: UIContextMenuInteraction,
                                configurationForMenuAtLocation location: CGPoint) -> UIContextMenuConfiguration? {
        guard !menu.isEmpty else { return nil }
        let entries = menu
        return UIContextMenuConfiguration(identifier: nil, previewProvider: nil) { [weak self] _ in
            UIMenu(children: Self.menuElements(entries) { self?.onSelect($0) })
        }
    }

    func contextMenuInteraction(_ interaction: UIContextMenuInteraction,
                                configuration: UIContextMenuConfiguration,
                                highlightPreviewForItemWithIdentifier identifier: any NSCopying) -> UITargetedPreview? {
        guard let view = interaction.view, let snapshot = Self.snapshot(of: view) else { return nil }
        return UITargetedPreview(view: snapshot, parameters: Self.previewParameters(of: view),
                                 target: UIPreviewTarget(container: view, center: view.bounds.center))
    }

    /// The menu's entries in their order, the whole window's in a submenu and «Close panel» after a
    /// separator, as the Mac draws them.
    static func menuElements(_ entries: [SessionTabMenuEntry],
                             select: @escaping (SessionTabMenuEntry.Kind) -> Void) -> [UIMenuElement] {
        entries.map { entry in
            let image = UIImage(systemName: entry.kind.systemImage)
            guard entry.submenu.isEmpty else {
                return UIMenu(title: entry.kind.title, image: image, children: menuElements(entry.submenu, select: select))
            }
            let action = UIAction(title: entry.kind.title, image: image,
                                  attributes: entry.isEnabled ? [] : .disabled) { _ in select(entry.kind) }
            return entry.kind == .closePanel ? UIMenu(options: .displayInline, children: [action]) : action
        }
    }

    // MARK: Previews

    /// The tab as it is drawn: the icon is SwiftUI's, under this clear view.
    private static func snapshot(of view: UIView) -> UIView? {
        guard let window = view.window else { return nil }
        return window.resizableSnapshotView(from: view.convert(view.bounds, to: window),
                                            afterScreenUpdates: false, withCapInsets: .zero)
    }

    private static func previewParameters(of view: UIView) -> UIPreviewParameters {
        let parameters = UIPreviewParameters()
        parameters.visiblePath = UIBezierPath(roundedRect: view.bounds, cornerRadius: 8)
        return parameters
    }

    /// The tab's chip (`SessionTabDragChip`) drawn into an image view in the tab bar's light or dark
    /// look. Drawn once, by `ImageRenderer`: a hosting view out of any window, as a drag preview's
    /// is, may not have drawn yet when the system takes it.
    static func chip(for tab: SessionTab, style: UIUserInterfaceStyle) -> UIImageView? {
        let renderer = ImageRenderer(content: SessionTabDragChip(tab: tab)
            .environment(\.colorScheme, style == .dark ? .dark : .light))
        renderer.scale = UITraitCollection.current.displayScale > 0 ? UITraitCollection.current.displayScale : 2
        guard let image = renderer.uiImage else { return nil }
        let view = UIImageView(image: image)
        view.frame = CGRect(origin: .zero, size: image.size)
        return view
    }

    /// The chip's rounded card, without the corners the image leaves clear.
    static func chipParameters(of chip: UIView) -> UIDragPreviewParameters {
        let parameters = UIDragPreviewParameters()
        parameters.visiblePath = UIBezierPath(roundedRect: chip.bounds, cornerRadius: SessionTabDragChip.cornerRadius)
        parameters.backgroundColor = .clear
        return parameters
    }
}

private extension CGRect {
    var center: CGPoint { CGPoint(x: midX, y: midY) }
}
#endif
