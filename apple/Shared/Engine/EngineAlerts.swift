// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// The engine's alerts in force: loaded with `alert.list` when a connection comes up (and again
/// after a `resync` with a gap), then changed by `alert.upsert` and `alert.removed`. The engine
/// decides every alert; the app only shows and withdraws them (`EngineAlertPresenter`).
///
/// `alert.list` has no `seq`, so the events are followed from before the call and every one is
/// applied on top of the list: both events set a state (an alert in force or not), so applying
/// one the list already reflects changes nothing, and the order of the stream keeps the end
/// result right.
nonisolated struct EngineAlertList: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.alertUpsert, .alertRemoved]

    /// Newest first, as the engine lists them.
    private(set) var alerts: [Alert] = []
    /// A new value for each load: the presenter takes a loaded list as the whole set in force. Nil
    /// before the first load.
    private(set) var load: UUID?
    /// The engine the alerts are of (`welcome.engine.engine_id`) and its name.
    private(set) var engineID = ""
    private(set) var engineName = ""

    init() {}

    init(alerts: [Alert], engineID: String, engineName: String, load: UUID? = UUID()) {
        self.alerts = alerts
        self.engineID = engineID
        self.engineName = engineName
        self.load = load
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineAlertList, events: AsyncStream<EngineEvent>) {
        guard let info = await client.state.info else {
            return (EngineAlertList(), AsyncStream { $0.finish() })
        }
        let events = await client.events(Self.eventTypes)
        let result = try await client.call(RPCMethods.AlertList.self, .init())
        return (EngineAlertList(alerts: result.alerts, engineID: info.engineID,
                                engineName: info.engine.engineName), events)
    }

    /// The list without `alertID`, as it stands otherwise.
    func removing(_ alertID: String) -> EngineAlertList {
        var list = self
        list.alerts.removeAll { $0.id == alertID }
        return list
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        guard load != nil else { return .unchanged }
        switch event.message {
        case .alertUpsert(let upsert):
            let alert = upsert.alert
            if let index = alerts.firstIndex(where: { $0.id == alert.id }) {
                guard alerts[index] != alert else { return .unchanged }
                alerts[index] = alert
            } else {
                alerts.insert(alert, at: 0)
            }
            return .changed
        case .alertRemoved(let removed):
            let before = alerts.count
            alerts.removeAll { $0.id == removed.alertID }
            return alerts.count == before ? .unchanged : .changed
        default:
            return .unchanged
        }
    }
}

/// Follows one engine's alerts for as long as it lives: loads them when the connection comes up and
/// after a gap, and hands every change to `publish` (the app's `EngineAlertPresenter`).
@MainActor
final class EngineAlertFeed {
    private let worker = EngineMirrorWorker()

    init(engine: @escaping EngineClientProvider, publish: @escaping @Sendable (EngineAlertList) async -> Void) {
        worker.start {
            await EngineMirrorLoop.run(EngineAlertList(), engine: engine, reloads: AsyncStream { _ in }) { update in
                guard case .list(let list) = update else { return }
                await publish(list)
            }
        }
    }

    deinit {
        worker.cancel()
    }

    func stop() {
        worker.cancel()
    }
}
