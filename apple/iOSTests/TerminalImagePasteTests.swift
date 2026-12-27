// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import UIKit
import XCTest
@testable import iOS

/// The remote terminal's paste takes an image of the clipboard and leaves text to the terminal.
/// Each test has a pasteboard of its own, never the general one.
@MainActor
final class TerminalImagePasteTests: XCTestCase {
    func testTheTerminalTakesAnImageAndLeavesTextAlone() async throws {
        let board = UIPasteboard.withUniqueName()
        defer { UIPasteboard.remove(withName: board.name) }
        let terminal = RendererAwareTerminalView(frame: .zero)
        board.image = UIGraphicsImageRenderer(size: CGSize(width: 20, height: 20)).image {
            UIColor.red.setFill()
            $0.fill(CGRect(x: 0, y: 0, width: 20, height: 20))
        }
        XCTAssertFalse(terminal.pasteImages(from: board), "a process's terminal takes no images")

        var pasted: [PastedImages] = []
        terminal.onPasteImages = { pasted.append($0) }
        XCTAssertTrue(terminal.pasteImages(from: board))
        let read = try XCTUnwrap(pasted.first?.reads.first)
        let bytes = await read()
        XCTAssertNotNil(PromptImageEncoding.decode(try XCTUnwrap(bytes)))

        board.string = "text"
        XCTAssertFalse(terminal.pasteImages(from: board))
        XCTAssertEqual(pasted.count, 1)
    }
}
