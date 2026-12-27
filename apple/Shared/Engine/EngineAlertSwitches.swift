// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

/// One engine's alert switches: read with
/// `alert.settings` when a connection comes up and followed through `alert.settings_changed`.
/// The engine keeps them; the app never stores them as its own.
nonisolated struct EngineAlertSwitchesMirror: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.alertSettingsChanged]

    private(set) var settings: AlertSettings?

    init(settings: AlertSettings? = nil) {
        self.settings = settings
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineAlertSwitchesMirror, events: AsyncStream<EngineEvent>) {
        guard await client.state.info != nil else {
            return (EngineAlertSwitchesMirror(), AsyncStream { $0.finish() })
        }
        let events = await client.events(Self.eventTypes)
        let result = try await client.call(RPCMethods.AlertSettings.self, .init())
        return (EngineAlertSwitchesMirror(settings: result.settings), events)
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        guard settings != nil, case .alertSettingsChanged(let changed) = event.message,
              changed.settings != settings else { return .unchanged }
        settings = changed.settings
        return .changed
    }
}

/// The four alert switches as Settings › Notifications shows them, the same for every engine the
/// app is connected to. Each value carries when it last changed:
/// the newest one seen on any engine is the one in force, and every connected engine that holds an
/// older one is brought up to it (`alert.update_settings` with that `at`, which the engine
/// ignores if it already has something newer). So a change goes to every connected engine, and an
/// engine that connects later gets the latest value. Nothing is kept across launches: on the next
/// one the engines' own values are read again and merged the same way.
@MainActor
@Observable
final class EngineAlertSwitches {
    static let shared = EngineAlertSwitches()

    /// What the switches say now; nil while no engine is connected, and then they cannot be
    /// changed.
    private(set) var settings: AlertSettings?

    /// Changes one engine's switches and returns the settings it keeps after the change.
    typealias Writer = @Sendable (AlertUpdateSettingsParams) async throws -> AlertSettings

    private struct Engine {
        var settings: AlertSettings
        let write: Writer
    }

    /// The connected engines, by the feed that follows each.
    @ObservationIgnored private var engines: [UUID: Engine] = [:]
    /// The newest value seen this launch, kept while no engine is connected so that the next one to
    /// connect gets it.
    @ObservationIgnored private var latest: AlertSettings?
    @ObservationIgnored private let now: @Sendable () -> Int64

    init(now: @escaping @Sendable () -> Int64 = { Int64((Date().timeIntervalSince1970 * 1000).rounded()) }) {
        self.now = now
    }

    var isAvailable: Bool { settings != nil }
    var saveFailed = false

    // MARK: The user's changes

    func setNeedsYou(_ on: Bool) {
        change(AlertUpdateSettingsParams(needsYou: on)) { settings, at in
            settings.needsYou = on
            settings.needsYouAt = at
        }
    }

    func setPlanFinished(_ on: Bool) {
        change(AlertUpdateSettingsParams(planFinished: on)) { settings, at in
            settings.planFinished = on
            settings.planFinishedAt = at
        }
    }

    func setKoeMessage(_ on: Bool) {
        change(AlertUpdateSettingsParams(koeMessage: on)) { settings, at in
            settings.koeMessage = on
            settings.koeMessageAt = at
        }
    }

    func setTurnEnded(_ on: Bool) {
        change(AlertUpdateSettingsParams(turnEnded: on)) { settings, at in
            settings.turnEnded = on
            settings.turnEndedAt = at
        }
    }

    private func change(_ params: AlertUpdateSettingsParams, apply: (inout AlertSettings, Int64) -> Void) {
        guard var current = latest, isAvailable else { return }
        saveFailed = false
        let at = now()
        apply(&current, at)
        latest = current
        settings = current
        var params = params
        params.at = at
        for key in engines.keys { send(params, to: key) }
    }

    // MARK: The engines

    /// The feed `key` read its engine's switches (on connecting, or from its change event).
    func received(_ engineSettings: AlertSettings, from key: UUID, write: @escaping Writer) {
        engines[key] = Engine(settings: engineSettings, write: write)
        let merged = Self.merged(latest, engineSettings)
        latest = merged
        if settings != merged { settings = merged }
        for key in engines.keys { bringUp(key) }
    }

    /// The feed `key`'s engine went away.
    func forget(_ key: UUID) {
        guard engines.removeValue(forKey: key) != nil else { return }
        if engines.isEmpty { settings = nil }
    }

    /// Sends the engine `key` each value that is newer here than there.
    private func bringUp(_ key: UUID) {
        guard let latest, let engine = engines[key] else { return }
        let theirs = engine.settings
        if Self.isNewer(latest.needsYouAt, than: theirs.needsYouAt) {
            send(AlertUpdateSettingsParams(needsYou: latest.needsYou, at: latest.needsYouAt), to: key)
        }
        if Self.isNewer(latest.planFinishedAt, than: theirs.planFinishedAt) {
            send(AlertUpdateSettingsParams(at: latest.planFinishedAt, planFinished: latest.planFinished), to: key)
        }
        if Self.isNewer(latest.koeMessageAt, than: theirs.koeMessageAt) {
            send(AlertUpdateSettingsParams(at: latest.koeMessageAt, koeMessage: latest.koeMessage), to: key)
        }
        if Self.isNewer(latest.turnEndedAt, than: theirs.turnEndedAt) {
            send(AlertUpdateSettingsParams(at: latest.turnEndedAt, turnEnded: latest.turnEnded), to: key)
        }
    }

    private func send(_ params: AlertUpdateSettingsParams, to key: UUID) {
        guard var engine = engines[key] else { return }
        let previous = engine.settings
        // Taken as sent right away, so a second reading before the answer does not send it again.
        if let value = params.needsYou {
            engine.settings.needsYou = value
            engine.settings.needsYouAt = params.at
        }
        if let value = params.planFinished {
            engine.settings.planFinished = value
            engine.settings.planFinishedAt = params.at
        }
        if let value = params.koeMessage {
            engine.settings.koeMessage = value
            engine.settings.koeMessageAt = params.at
        }
        if let value = params.turnEnded {
            engine.settings.turnEnded = value
            engine.settings.turnEndedAt = params.at
        }
        engines[key] = engine
        let write = engine.write
        Task {
            do {
                let kept = try await write(params)
                guard engines[key] != nil else { return }
                received(kept, from: key, write: write)
            } catch {
                guard engines[key]?.settings == engine.settings else { return }
                engines[key]?.settings = previous
                saveFailed = true
                latest = engines.values.map(\.settings).reduce(nil as AlertSettings?) { Self.merged($0, $1) }
                settings = latest
                Logger.engine.info("Alert switches not changed on an engine: \(String(describing: error), privacy: .public)")
            }
        }
    }

    // MARK: Merging

    /// Each switch with the newer of its two values; a value never changed (no `at`) is the oldest.
    /// On a tie the engine's reading wins: it is the one the engine keeps.
    nonisolated static func merged(_ known: AlertSettings?, _ engine: AlertSettings) -> AlertSettings {
        guard let known else { return engine }
        var result = engine
        if isNewer(known.needsYouAt, than: engine.needsYouAt) {
            result.needsYou = known.needsYou
            result.needsYouAt = known.needsYouAt
        }
        if isNewer(known.planFinishedAt, than: engine.planFinishedAt) {
            result.planFinished = known.planFinished
            result.planFinishedAt = known.planFinishedAt
        }
        if isNewer(known.koeMessageAt, than: engine.koeMessageAt) {
            result.koeMessage = known.koeMessage
            result.koeMessageAt = known.koeMessageAt
        }
        if isNewer(known.turnEndedAt, than: engine.turnEndedAt) {
            result.turnEnded = known.turnEnded
            result.turnEndedAt = known.turnEndedAt
        }
        return result
    }

    nonisolated static func isNewer(_ at: Int64?, than other: Int64?) -> Bool {
        guard let at else { return false }
        guard let other else { return true }
        return at > other
    }
}

/// Follows one engine's alert switches for as long as it lives and hands them to
/// `EngineAlertSwitches`: read when the connection comes up, followed through its event, and
/// forgotten while the engine is away.
@MainActor
final class EngineAlertSwitchesFeed {
    private let worker = EngineMirrorWorker()
    private let key = UUID()
    private weak var switches: EngineAlertSwitches?

    init(engine: @escaping EngineClientProvider) {
        let switches = EngineAlertSwitches.shared
        self.switches = switches
        let key = key
        let write: EngineAlertSwitches.Writer = { params in
            try await engine().call(RPCMethods.AlertUpdateSettings.self, params).settings
        }
        worker.start { [switches] in
            await EngineMirrorLoop.run(EngineAlertSwitchesMirror(), engine: engine, reloads: AsyncStream { _ in }) { update in
                await MainActor.run {
                    switch update {
                    case .list(let mirror):
                        if let settings = mirror.settings {
                            switches.received(settings, from: key, write: write)
                        } else {
                            switches.forget(key)
                        }
                    case .status(let status):
                        if status != .ready, status != .loading { switches.forget(key) }
                    }
                }
            }
        }
    }

    deinit {
        worker.cancel()
        let key = key
        Task { @MainActor [switches] in switches?.forget(key) }
    }

    func stop() {
        worker.cancel()
        switches?.forget(key)
    }
}
