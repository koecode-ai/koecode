// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// The orchestrator is a regular agent session internally, but lives outside
/// projects and coordinates the other sessions.
public enum SessionRole: String, Codable, Sendable {
    case standard
    case orchestrator

    /// Unknown values (a newer build's role after a downgrade) decode as
    /// `.standard` instead of failing the whole saved-sessions array.
    public init(from decoder: Decoder) throws {
        let raw = try decoder.singleValueContainer().decode(String.self)
        self = SessionRole(rawValue: raw) ?? .standard
    }
}
