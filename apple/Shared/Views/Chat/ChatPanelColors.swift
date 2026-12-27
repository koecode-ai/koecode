// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

#if os(iOS)
import UIKit
#elseif os(macOS)
import AppKit
#endif

/// The grays of the panels a tool shows in the chat, its diff among them.
extension Color {
    static var systemGray5: Color {
        #if os(iOS)
        Color(uiColor: .systemGray5)
        #else
        Color(nsColor: .systemGray).opacity(0.3)
        #endif
    }

    static var systemGray6: Color {
        #if os(iOS)
        Color(uiColor: .systemGray6)
        #else
        Color(nsColor: .systemGray).opacity(0.15)
        #endif
    }

    static var systemGray4: Color {
        #if os(iOS)
        Color(uiColor: .systemGray4)
        #else
        Color(nsColor: .systemGray).opacity(0.4)
        #endif
    }
}
