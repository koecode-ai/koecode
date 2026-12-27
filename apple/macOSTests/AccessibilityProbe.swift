// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit

/// What a window off screen holds, found and pressed as an assistive app would.
@MainActor
enum AccessibilityProbe {
    /// SwiftUI only builds its accessibility elements once an assistive app attaches.
    static func setAssistiveAppAttached(_ attached: Bool) {
        _ = NSApp.perform(NSSelectorFromString("accessibilitySetValue:forAttribute:"),
                          with: NSNumber(value: attached), with: "AXEnhancedUserInterface")
    }

    /// The button (or another `role`) with that label under `node`, asked through the elements'
    /// Objective-C methods.
    static func element(named name: String, role wanted: NSAccessibility.Role = .button, in node: AnyObject,
                        depth: Int = 0) -> AnyObject? {
        guard depth < 40 else { return nil }
        let children: [Any] = node.accessibilityChildren?() ?? nil ?? []
        for case let child as AnyObject in children {
            let label: String = child.accessibilityLabel?() ?? nil ?? ""
            let role: NSAccessibility.Role? = child.accessibilityRole?() ?? nil
            if role == wanted, label == name { return child }
            if let found = element(named: name, role: wanted, in: child, depth: depth + 1) { return found }
        }
        return nil
    }

    /// The first button whose label has `text` in it.
    static func button(containing text: String, in node: AnyObject, depth: Int = 0) -> AnyObject? {
        guard depth < 40 else { return nil }
        let children: [Any] = node.accessibilityChildren?() ?? nil ?? []
        for case let child as AnyObject in children {
            let label: String = child.accessibilityLabel?() ?? nil ?? ""
            let role: NSAccessibility.Role? = child.accessibilityRole?() ?? nil
            if role == .button, label.contains(text) { return child }
            if let found = button(containing: text, in: child, depth: depth + 1) { return found }
        }
        return nil
    }

    /// SwiftUI sidebar rows sit behind AXOutline proxies. Ask their mounted row views.
    static func rowButton(named label: String, in view: NSView) -> AnyObject? {
        if let row = view as? NSTableRowView { return element(named: label, in: row) }
        return view.subviews.lazy.compactMap { rowButton(named: label, in: $0) }.first
    }

    /// The mounted rows of the sidebar's list under `view`, from the top.
    static func rows(in view: NSView?) -> [NSTableRowView] {
        guard let view else { return [] }
        if let table = view as? NSTableView {
            return table.subviews.compactMap { $0 as? NSTableRowView }.sorted { $0.frame.minY < $1.frame.minY }
        }
        return view.subviews.flatMap { rows(in: $0) }
    }

    /// Whether an element under `node` says `text`, as its value or its label.
    static func contains(text: String, in node: AnyObject, depth: Int = 0) -> Bool {
        guard depth < 40 else { return false }
        let children: [Any] = node.accessibilityChildren?() ?? nil ?? []
        for case let child as AnyObject in children {
            let label: String = child.accessibilityLabel?() ?? nil ?? ""
            let value: Any? = child.accessibilityValue?() ?? nil
            if label.contains(text) || (value as? String)?.contains(text) == true || contains(text: text, in: child, depth: depth + 1) { return true }
        }
        return false
    }
}
