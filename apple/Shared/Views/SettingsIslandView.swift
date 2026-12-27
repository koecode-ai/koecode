// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Settings' islands in the centre of the bar, on the Mac and the iPad, as the session's
// (`SessionIslands`): the back button on the left, then the gear and the breadcrumbs
// (Settings › Engines › Mac mini). What they show comes from the window's stack (`SettingsIsland`);
// every way back (the button, Esc, ⌘[ on the Mac, the stack's menu) goes through `AppNavigation`.

import SwiftUI
#if os(macOS)
import AppKit
#else
import UIKit
#endif

struct SettingsIslandView: View {
    /// The stack it draws and acts on, given and not read from the environment: one that did not
    /// reach the bar would leave the buttons moving another stack, and nothing would say so.
    let navigation: AppNavigationModel
    let names: NavigationPlaceNames
    /// The platform's other back shortcut for the tooltip (⌘[ on the Mac), nil for none.
    var backShortcut: String?

    private var island: SettingsIsland { SettingsIsland(navigation.stack, names: names) }
    private var height: CGFloat { SessionIslands<EmptyView>.height }

    var body: some View {
        GlassEffectContainer(spacing: 4) {
            HStack(spacing: 10) {
                if island.showsBack {
                    backButton
                        .frame(width: height, height: height)
                        .glassEffect(.regular, in: .circle)
                }
                title
                    .padding(.leading, 4)
                    .padding(.trailing, 12)
                    .frame(height: height)
                    .glassEffect(.regular, in: .capsule)
            }
        }
    }

    /// Back one level; held down or right-clicked, the stack, the nearest place first.
    private var backButton: some View {
        Menu {
            stackMenu
        } label: {
            Image(systemName: "chevron.left")
                .font(.system(size: 14, weight: .semibold))
                .frame(width: height, height: height)
                .contentShape(Circle())
        } primaryAction: {
            navigation.stack.back()
        }
        .menuIndicator(.hidden)
        .buttonStyle(.plain)
        .contextMenu { stackMenu }
        .accessibilityLabel(island.backLabel ?? "")
        .help(island.backHelp(shortcut: backShortcut) ?? "")
        .accessibilityIdentifier("settings-back")
        #if os(iOS)
        // Esc from a hardware keyboard; the Mac's keys are `SettingsBackKeys`.
        .background(SettingsEscapeKey { navigation.stack.back() })
        #endif
    }

    @ViewBuilder
    private var stackMenu: some View {
        ForEach(Array(island.menu.enumerated()), id: \.offset) { _, entry in
            Button(entry.title) { navigation.stack.back(steps: entry.steps) }
        }
    }

    /// The gear on its grey circle, then the breadcrumbs: the last in the text's colour and bold,
    /// the others grey; those with a page are pressed (`up`).
    private var title: some View {
        HStack(spacing: 6) {
            Image(systemName: "gearshape")
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(.secondary)
                .frame(width: height - 8, height: height - 8)
                .background(Circle().fill(Color.secondary.opacity(0.15)))
                .accessibilityHidden(true)
            ForEach(Array(island.crumbs.enumerated()), id: \.offset) { index, crumb in
                if index > 0 {
                    Image(systemName: "chevron.forward")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(.tertiary)
                        .accessibilityHidden(true)
                }
                crumbView(crumb)
            }
            if let section = navigation.stack.section {
                GuideHelpButton(page: section.guidePage)
            }
        }
        .lineLimit(1)
        .truncationMode(.head)
    }

    @ViewBuilder
    private func crumbView(_ crumb: SettingsIsland.Crumb) -> some View {
        if let target = crumb.target {
            Button(crumb.title) { navigation.stack.up(target) }
                .buttonStyle(.plain)
                .foregroundStyle(.secondary)
        } else {
            Text(crumb.title)
                .fontWeight(crumb.isCurrent ? .semibold : .regular)
                .foregroundStyle(crumb.isCurrent ? .primary : .secondary)
                .accessibilityAddTraits(crumb.isCurrent ? .isHeader : [])
        }
    }
}

/// A row of Settings that opens a page: pushed on the window's stack where Settings is drawn from
/// it (the iPad, whose island has the only way back), or on the `NavigationStack` around it.
struct SettingsPageLink<Label: View, Destination: View>: View {
    let route: SettingsRoute
    @ViewBuilder let destination: () -> Destination
    @ViewBuilder let label: () -> Label
    @Environment(\.appNavigation) private var navigation
    @Environment(\.settingsInIsland) private var settingsInIsland

    var body: some View {
        if settingsInIsland {
            Button {
                navigation.stack.push(route)
            } label: {
                // As a `NavigationLink`'s row, with its chevron.
                HStack {
                    label()
                    Spacer(minLength: 8)
                    Image(systemName: "chevron.forward")
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(.tertiary)
                        .accessibilityHidden(true)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        } else {
            NavigationLink(destination: destination, label: label)
        }
    }
}

/// Whether a back key is Settings': not while a text field has the keyboard, where Esc belongs to
/// the field, nor with a sheet, an alert or a menu open over the window.
enum SettingsBackKeyRule {
    static func goesBack(editingText: Bool, coveredByDialog: Bool) -> Bool {
        !editingText && !coveredByDialog
    }
}

#if os(iOS)
/// The iPad's Esc in Settings: back one level, as the button it sits behind.
private struct SettingsEscapeKey: View {
    let back: () -> Void
    @State private var place = WindowPlace()

    var body: some View {
        Button {
            if let window = place.view?.window, window.settingsBackKeyGoesBack { back() }
        } label: { EmptyView() }
            .keyboardShortcut(.escape, modifiers: [])
            .opacity(0)
            .accessibilityHidden(true)
            .background(WindowPlaceView(place: place))
    }
}

/// Where the key is, to look at its own window: the iPad may have several.
private final class WindowPlace {
    weak var view: UIView?
}

private struct WindowPlaceView: UIViewRepresentable {
    let place: WindowPlace

    func makeUIView(context: Context) -> UIView {
        let view = UIView()
        view.isUserInteractionEnabled = false
        place.view = view
        return view
    }

    func updateUIView(_ uiView: UIView, context: Context) {}
}

extension UIWindow {
    /// `SettingsBackKeyRule` on what this window has now.
    var settingsBackKeyGoesBack: Bool {
        SettingsBackKeyRule.goesBack(editingText: isEditingText,
                                     coveredByDialog: rootViewController?.presentedViewController != nil)
    }

    var isEditingText: Bool { Self.firstResponder(in: self) is UITextInput }

    private static func firstResponder(in view: UIView) -> UIView? {
        if view.isFirstResponder { return view }
        return view.subviews.lazy.compactMap { firstResponder(in: $0) }.first
    }
}
#endif

#if os(macOS)
/// Esc and ⌘[ in Settings: back one level, as the island's button (`SettingsBackKeyRule`). It goes
/// behind Settings' page and not in the island: in full screen the toolbar is in a window of its
/// own, and the keys arrive at the content's.
///
/// Settings is drawn over the session, which stays mounted: coming in, the keyboard leaves what
/// had it there (the chat's field, the terminal), or the keys and what is typed would go to a view
/// that is not seen. It goes back to it when Settings gives way to the session again.
struct SettingsBackKeys: NSViewRepresentable {
    /// Read when Settings goes: the session is what shows now.
    let returnsToSession: () -> Bool
    let back: () -> Void

    func makeNSView(context: Context) -> KeysView {
        let view = KeysView()
        updateNSView(view, context: context)
        return view
    }

    func updateNSView(_ view: KeysView, context: Context) {
        view.returnsToSession = returnsToSession
        view.back = back
    }

    static func dismantleNSView(_ view: KeysView, coordinator: ()) {
        view.stop()
    }

    final class KeysView: NSView {
        var returnsToSession: () -> Bool = { false }
        var back: () -> Void = {}
        private var monitor: Any?
        /// What had the keyboard under Settings.
        private weak var covered: NSView?

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            guard let window else { return }
            if monitor == nil {
                monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
                    guard let self, self.handles(event) else { return event }
                    self.back()
                    return nil
                }
            }
            guard let holder = window.firstResponder, holder !== window else { return }
            // A field editor is shared by the window's fields: there is no field to go back to.
            covered = (holder as? NSText)?.isFieldEditor == true ? nil : holder as? NSView
            // After SwiftUI's update, and only if no field of Settings took the keyboard meanwhile.
            DispatchQueue.main.async { [weak self] in
                guard let window = self?.window, window.firstResponder === holder else { return }
                window.makeFirstResponder(nil)
            }
        }

        override func viewWillMove(toWindow newWindow: NSWindow?) {
            super.viewWillMove(toWindow: newWindow)
            guard newWindow == nil, let window, let covered else { return }
            self.covered = nil
            let returnsToSession = returnsToSession
            DispatchQueue.main.async { [weak covered] in
                guard let covered, covered.window === window, returnsToSession(),
                      window.firstResponder === window else { return }
                window.makeFirstResponder(covered)
            }
        }

        func stop() {
            if let monitor { NSEvent.removeMonitor(monitor) }
            monitor = nil
        }

        func handles(_ event: NSEvent) -> Bool {
            guard let window, event.window === window, Self.isBackKey(event) else { return false }
            return SettingsBackKeyRule.goesBack(
                editingText: window.firstResponder is NSText,
                coveredByDialog: window.attachedSheet != nil || NSApp.modalWindow != nil)
        }

        /// Esc with no modifier, or ⌘[.
        static func isBackKey(_ event: NSEvent) -> Bool {
            let flags = event.modifierFlags.intersection([.command, .option, .control, .shift])
            if event.keyCode == 53 { return flags.isEmpty }
            return flags == .command && event.charactersIgnoringModifiers == "["
        }
    }
}
#endif

struct SettingsVersionRow: View {
    var body: some View {
        let info = Bundle.main.infoDictionary
        let version = info?["CFBundleShortVersionString"] as? String ?? "?"
        let build = info?["CFBundleVersion"] as? String ?? "?"
        LabeledContent(L10n.aboutVersion, value: "\(version) (\(build))")
    }
}
