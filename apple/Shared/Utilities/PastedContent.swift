// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Claude Code (2.1.32x) wraps text it takes for a paste in
// `<pasted_content id="abcd">` … `</pasted_content id="abcd">` in the prompt it
// reports (UserPromptSubmit, transcript). Text KoeCode types into the PTY
// arrives fast enough to count as a paste, sometimes in several blocks. The
// user wrote it, so it is shown and matched without the wrapper.

import Foundation

public enum PastedContent {
    /// Opening tag, body, closing tag with the same 4-hex id; up to two
    /// newlines around the block belong to the wrapper (as in the CLI).
    private static let block = try! NSRegularExpression(
        pattern: #"\n{0,2}<pasted_content id="([0-9a-f]{4})">\n([\s\S]*?)\n</pasted_content id="\1">\n{0,2}"#
    )

    /// The prompt as the user wrote it: every block replaced by its body.
    public static func unwrapped(_ text: String) -> String {
        guard text.contains("<pasted_content id=\"") else { return text }
        let range = NSRange(text.startIndex..., in: text)
        return block.stringByReplacingMatches(in: text, range: range, withTemplate: "$2")
    }
}
