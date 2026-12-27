// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Testing
import Foundation
import KoeWire
@testable import KoeCode

/// The only `KoeProtocol` is KoeWire's, which app code reaches
/// unqualified.
@Suite("Engine wire")
struct EngineWireTests {
    @Test func unqualifiedKoeProtocolInAppCodeIsKoeWires() {
        #expect(EngineWire.unqualifiedProtocolVersion == KoeWire.KoeProtocol.version)
        #expect(KoeProtocol.version == KoeWire.KoeProtocol.version)
    }

    @Test func koewireKoeProtocolIsReachedQualified() {
        #expect(KoeWire.KoeProtocol.isMessagePack(Data([0x81, 0xa1, 0x74, 0x01])))
        #expect(!KoeWire.KoeProtocol.isMessagePack(Data("{}".utf8)))
        #expect(EngineWire.isMessagePackFrame(Data([0x80])))
    }
}
