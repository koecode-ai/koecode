// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// Entry point to KoeWire, the engine's protocol. The app declares no `KoeProtocol` of
/// its own, so in a file that imports KoeWire the unqualified name is KoeWire's.
///
/// The engine's project task is generated as `TaskType` in Swift, so `Task` is always Swift's,
/// also in files that import KoeWire.
enum EngineWire {
    static func isMessagePackFrame(_ data: Data) -> Bool {
        KoeProtocol.isMessagePack(data)
    }

    /// What an unqualified `KoeProtocol` names in app code that imports KoeWire; macOSTests
    /// checks it is KoeWire's, so a new app-level `KoeProtocol` would shadow it and fail there.
    static let unqualifiedProtocolVersion = KoeProtocol.version
}
