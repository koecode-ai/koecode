// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import UIKit
import XCTest

/// What a view on the simulator tells an assistive app.
@MainActor
enum AccessibilityProbe {
    /// SwiftUI builds the UIKit accessibility tree lazily for assistive clients. Automation stays
    /// enabled until the returned function runs.
    static func attachAssistiveApp() throws -> () -> Void {
        let runtime = try XCTUnwrap(dlopen(nil, RTLD_NOW))
        defer { dlclose(runtime) }
        let enabled = unsafeBitCast(try XCTUnwrap(dlsym(runtime, "_AXSAutomationEnabled")),
                                    to: (@convention(c) () -> Bool).self)
        let setEnabled = unsafeBitCast(try XCTUnwrap(dlsym(runtime, "_AXSSetAutomationEnabled")),
                                       to: (@convention(c) (Bool) -> Void).self)
        let initialize = NSSelectorFromString("_accessibilityInit")
        _ = try XCTUnwrap(UIApplication.shared.responds(to: initialize) ? initialize : nil, "UIKit accessibility unavailable")
        let original = enabled()
        setEnabled(true)
        _ = UIApplication.shared.perform(initialize)
        return { setEnabled(original) }
    }

    /// The elements under `node`, in order.
    static func elements(_ node: NSObject, depth: Int = 0) -> [NSObject] {
        guard depth < 30, !node.accessibilityElementsHidden else { return [] }
        if node.isAccessibilityElement { return [node] }
        let count = node.accessibilityElementCount()
        let children = count > 0 && count != NSNotFound
            ? (0..<count).compactMap { node.accessibilityElement(at: $0) as? NSObject }
            : node.accessibilityElements as? [NSObject] ?? (node as? UIView)?.subviews ?? []
        return children.flatMap { elements($0, depth: depth + 1) }
    }
}
