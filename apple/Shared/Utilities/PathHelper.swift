// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Utilities to display paths in a readable way

import Foundation

extension URL {
    /// Returns the path with the home directory replaced by `~`
    /// e.g. "/Users/demo/Projects/foo" → "~/Projects/foo"
    var tildeAbbreviatedPath: String {
        (path as NSString).abbreviatingWithTildeInPath
    }
}
