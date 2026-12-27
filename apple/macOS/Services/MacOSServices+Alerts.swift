// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

extension MacOSServices {
    /// The engines' alerts on the Mac: the local engine's and each remote engine's go to the one
    /// presenter, which shows and withdraws what the engines decide. With remote engines connected
    /// the subtitle names the engine. The notifications the app made itself before go once.
    func startEngineAlerts() {
        guard localAlertFeed == nil else { return }
        let publish: @Sendable (EngineAlertList) async -> Void = { [weak self] list in
            let several = await MainActor.run { [weak self] in self.map { !$0.macEngines.connections.connections.isEmpty } ?? false }
            await EngineAlertPresenter.shared.present(list, namesEngine: several)
        }
        macEngines.onAlerts = publish
        let engine: EngineClientProvider = { [weak self] in
            guard let self else { throw EngineServiceError.shutDown }
            return try await self.engineService.engine()
        }
        localAlertFeed = EngineAlertFeed(engine: engine, publish: publish)
        // The local engine's alert switches and «Lo que te espera»; each remote engine's follow
        // with its connection.
        localAlertSwitchesFeed = EngineAlertSwitchesFeed(engine: engine)
        localWaitingFeed = EngineWaitingFeed(engine: engine)
    }
}
