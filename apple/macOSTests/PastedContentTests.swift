// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Prompts the CLI wrapped as pasted text are shown and matched as typed.

import Testing
import Foundation
@testable import KoeCode

@Suite("Pasted content wrapper")
struct PastedContentTests {
    @Test("A whole prompt taken for a paste comes back as written")
    func wholePrompt() {
        let wrapped = "\n\n<pasted_content id=\"3d56\">\nOye Koe, ¿hasta qué punto…\nsegunda línea\n</pasted_content id=\"3d56\">\n"
        #expect(PastedContent.unwrapped(wrapped) == "Oye Koe, ¿hasta qué punto…\nsegunda línea")
    }

    @Test("A prompt split into several blocks with the same id is joined")
    func splitBlocks() {
        let wrapped = "<pasted_content id=\"a1b2\">\nLee apple/docs\n</pasted_content id=\"a1b2\">\n"
            + "<pasted_content id=\"a1b2\">\n, sobre todo architecture.md\n</pasted_content id=\"a1b2\">\n"
        #expect(PastedContent.unwrapped(wrapped) == "Lee apple/docs, sobre todo architecture.md")
    }

    @Test("Typed text around a paste stays")
    func mixed() {
        let wrapped = "Mira esto:\n<pasted_content id=\"00ff\">\nerror: boom\n</pasted_content id=\"00ff\">\n¿qué es?"
        #expect(PastedContent.unwrapped(wrapped) == "Mira esto:error: boom¿qué es?")
    }

    @Test("Text without the wrapper, or with a malformed one, is untouched")
    func untouched() {
        #expect(PastedContent.unwrapped("hola") == "hola")
        let malformed = "<pasted_content id=\"zz\">\nx\n</pasted_content id=\"zz\">"
        #expect(PastedContent.unwrapped(malformed) == malformed)
    }

    @Test("A KoeCode notice taken for a paste is still recognised as one")
    func appNotice() {
        let notice = "[KoeCode] Changes since 10:42:\n- Motor finished its turn"
        let wrapped = "<pasted_content id=\"beef\">\n" + notice + "\n</pasted_content id=\"beef\">\n"
        #expect(CrossSessionMessage.injectedPrompt(PastedContent.unwrapped(wrapped)) != nil)
    }
}
