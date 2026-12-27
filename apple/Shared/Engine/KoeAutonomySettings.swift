// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the Koe agent picker (Settings › Agents) and «What Koe did» read and do, over the engine's `EngineKoeAgentSource` and
// `EngineAutonomyLog`.

import Foundation
import KoeWire
import Observation

@MainActor
@Observable
final class KoeAutonomySettings {
    @ObservationIgnored private let engine: EngineClientProvider?

    /// The engine's sources; nil without a way to reach the engine.
    private(set) var engineAgent: EngineKoeAgentSource?

    init(engine: EngineClientProvider?) {
        self.engine = engine
        if let engine {
            engineAgent = EngineKoeAgentSource(engine: engine)
        }
    }

    /// Where an engine source stands when it is not ready: nil when all is well,
    /// «offline» without a way to reach it.
    private func engineStatus(_ status: EngineDataStatus?) -> EngineDataStatus? {
        guard let status else { return .offline }
        return status.isReady ? nil : status
    }

    // MARK: Koe's agent

    /// Koe's agent and the agents that could run it, as the engine says; nil until the engine
    /// gave them.
    var koeAgent: KoeAgentSummary? { engineAgent?.summary }

    var koeAgentStatus: EngineDataStatus? { engineStatus(engineAgent?.status) }

    /// A change of agent was sent and the engine has not answered yet.
    var isChangingKoeAgent: Bool { engineAgent?.isChanging ?? false }

    /// The engine's text for the last change of agent it refused or could not get.
    var koeAgentWriteError: String? { engineAgent?.lastWriteError }

    func clearKoeAgentWriteError() {
        engineAgent?.clearWriteError()
    }

    /// One `koe.update_agent`, once the user confirmed the new conversation.
    @discardableResult
    func setKoeAgent(_ id: String) -> Task<Void, Never>? {
        engineAgent?.setAgent(id)
    }

    // MARK: What Koe did

    /// A fresh «Lo que hizo Koe» that reads the engine's `autonomy_log.*`, as the iPhone's
    /// does.
    func engineLog() -> EngineAutonomyLog {
        let log = EngineAutonomyLog()
        log.engine = engine
        log.isConnected = { true }
        return log
    }
}
