// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import Foundation

/// Helpers for `TextType` (`defs/Text.json`): its `args` are a free map on
/// the wire, so these read an argument as one of the kinds `texts.yaml`
/// declares, and turn a text into the value it takes as the argument of
/// another.
///
/// Reading never fails on a code the client does not know or an argument of
/// an unexpected kind: the text is kept as it came, and `text` is the English
/// fallback to show.
extension TextType {
    /// A list of texts as a `text_list` argument value.
    public static func listValue(_ texts: [TextType]) -> KoeValue {
        .array(texts.map { $0.toValue() })
    }

    /// The argument `name` as a string.
    public func argString(_ name: String) -> String? {
        args?[name]?.stringValue
    }

    /// The argument `name` as an integer (`int`, `duration_ms`, `time_ms`).
    public func argInt(_ name: String) -> Int64? {
        switch args?[name] {
        case .int(let i): return i
        case .uint(let u): return u <= UInt64(Int64.max) ? Int64(u) : nil
        default: return nil
        }
    }

    /// The argument `name` as a nested text.
    public func argText(_ name: String) -> TextType? {
        guard let v = args?[name], v.mapValue != nil else { return nil }
        return try? TextType(value: v)
    }

    /// The argument `name` as a list of texts, in order.
    public func argTextList(_ name: String) -> [TextType]? {
        guard let items = args?[name]?.arrayValue else { return nil }
        var out: [TextType] = []
        for item in items {
            guard item.mapValue != nil, let t = try? TextType(value: item) else { return nil }
            out.append(t)
        }
        return out
    }
}
