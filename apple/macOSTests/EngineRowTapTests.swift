// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// A tap on an engine's row in the iPhone's and iPad's Settings › Connection (`EngineLiveState.rowTap`):
/// a connected engine opens its page, as one out of view without Pro does; one without connection, or
/// on its first attempt, tries to connect again. VoiceOver's hint says the same.
final class EngineRowTapTests: XCTestCase {
    func testAConnectedEngineOpensItsPage() {
        XCTAssertEqual(EngineLiveState.connected.rowTap, .openDetail)
        XCTAssertEqual(EngineLiveState.connected.rowTapHint, L10n.engineRowOpensDetailsHint)
    }

    func testAnEngineOutOfViewWithoutProOpensItsPage() {
        XCTAssertEqual(EngineLiveState.needsPro.rowTap, .openDetail)
        XCTAssertEqual(EngineLiveState.needsPro.rowTapHint, L10n.engineRowOpensDetailsHint)
    }

    func testAnEngineWithoutConnectionTriesAgain() {
        for state in [EngineLiveState.offline(nil), .offline("refused"), .connecting] {
            XCTAssertEqual(state.rowTap, .connect, "\(state)")
            XCTAssertEqual(state.rowTapHint, L10n.engineRowConnectsHint, "\(state)")
        }
    }
}
