// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Testing
@testable import KoeCode

@MainActor
struct SessionActionFailureTests {
    @Test func aFailureWithoutTheEngineSaysSo() {
        let failure = SessionActionFailure(title: "t", error: EngineRPCError.notConnected)
        #expect(failure.message == L10n.engineNotConnectedReason)
    }

    /// The engine's reason reaches the alert: its message when it gives no detail.
    @Test func aFailureOfTheEngineShowsItsReason() {
        let error = EngineRPCError.engine(RPCError(code: .notFound, message: "project not found"))
        #expect(SessionActionFailure(title: "t", error: error).message == "project not found")
    }
}
