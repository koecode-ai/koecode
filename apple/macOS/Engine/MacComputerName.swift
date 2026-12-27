// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import SystemConfiguration

/// The Mac's name as the user set it in System Settings, for the pairing advertisement and a
/// new identity's common name.
enum MacComputerName {
    /// Read from the local configuration, without DNS: `Host.current().localizedName` does a
    /// reverse lookup that can block the main thread for 30+ seconds on a slow network.
    static var current: String {
        if let name = SCDynamicStoreCopyComputerName(nil, nil) as? String, !name.isEmpty {
            return name
        }
        return "Mac"
    }
}
