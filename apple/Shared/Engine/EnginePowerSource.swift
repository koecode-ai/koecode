// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import Observation

// Whether the engine's computer runs on battery (`engine.power`, kept by `engine.power_changed`):
// while it sleeps a plan does not go on, and the Plan tab warns of it. It is the engine's computer,
// which may be another than the one the app runs on.

nonisolated struct EnginePowerState: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.enginePowerChanged]

    private(set) var onBattery = false

    func follow(_ client: EngineClient) async throws -> (loaded: EnginePowerState, events: AsyncStream<EngineEvent>) {
        let events = await client.events(Self.eventTypes)
        var loaded = self
        loaded.onBattery = try await client.call(RPCMethods.EnginePower.self, .init()).onBattery
        return (loaded, events)
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        guard case .enginePowerChanged(let changed) = event.message, changed.onBattery != onBattery else { return .unchanged }
        onBattery = changed.onBattery
        return .changed
    }
}

/// One engine's power, followed from the first Plan tab that shows until the engine is left.
@MainActor @Observable
final class EnginePowerSource {
    private(set) var isOnBattery = false
    @ObservationIgnored private let worker = EngineMirrorWorker()

    init(engine: @escaping EngineClientProvider) {
        worker.start { [weak self] in
            await EngineMirrorLoop.run(EnginePowerState(), engine: engine, reloads: AsyncStream { _ in }) { [weak self] update in
                await self?.receive(update)
            }
        }
    }

    deinit {
        worker.cancel()
    }

    func stop() {
        worker.cancel()
    }

    private func receive(_ update: EngineMirrorUpdate<EnginePowerState>) {
        guard case .list(let fresh) = update, fresh.onBattery != isOnBattery else { return }
        isOnBattery = fresh.onBattery
    }
}
