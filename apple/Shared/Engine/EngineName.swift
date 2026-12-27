// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation

// The name the engine gives itself (`EngineInfo.engine_name`) and its colour
// (`EngineInfo.engine_color`): read from each connection's `welcome`, followed live with
// `engine.changed`, and changed with `engine.rename` and `engine.set_color`. With them, the kind of
// computer the engine runs on (`EngineInfo.machine`), drawn beside its name; none when it does not
// know it.

nonisolated struct EngineNameState: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.engineChanged]

    /// nil until a connection's `welcome`.
    private(set) var name: String?
    /// The engine's colour, the one it says; nil until a connection's `welcome`.
    private(set) var color: EngineColor?
    /// The kind of computer the engine runs on, the one it says; nil when it does not
    /// know it.
    private(set) var machine: MachineKind?

    init() {}

    init(name: String?, color: EngineColor? = nil, machine: MachineKind? = nil) {
        self.name = name
        self.color = color
        self.machine = machine
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineNameState, events: AsyncStream<EngineEvent>) {
        guard case .connected(let info) = await client.state else {
            return (EngineNameState(), AsyncStream { $0.finish() })
        }
        let events = await client.events(Self.eventTypes)
        return (EngineNameState(name: info.engine.engineName, color: info.engine.engineColor,
                                machine: info.engine.machine), events)
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        guard case .engineChanged(let renamed) = event.message else { return .unchanged }
        return apply(renamed.engine) ? .changed : .unchanged
    }

    /// Takes the name, colour and computer of `engine` (the event's, or `engine.rename`'s or
    /// `engine.set_color`'s answer).
    mutating func apply(_ engine: EngineInfo) -> Bool {
        guard name != engine.engineName || color != engine.engineColor || machine != engine.machine else { return false }
        name = engine.engineName
        color = engine.engineColor
        machine = engine.machine
        return true
    }
}

/// What the user typed as the engine's new name: trimmed, and refused when blank (the engine
/// would take a blank name as «back to the default one», which is not what an emptied field
/// means) unless `blankRestoresDefault` says it is. The engine checks the rest (length,
/// control characters) and its refusal is shown.
nonisolated enum EngineNameEdit: Equatable, Sendable {
    /// Nothing to send: the same name the engine has.
    case unchanged
    case blank
    /// An empty name: the engine goes back to its default one.
    case restoreDefault
    case rename(String)

    init(_ typed: String, current: String?, blankRestoresDefault: Bool = false) {
        let trimmed = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty {
            self = blankRestoresDefault ? .restoreDefault : .blank
        } else if trimmed == current {
            self = .unchanged
        } else {
            self = .rename(trimmed)
        }
    }
}

/// One engine's name, kept for the views while `start` runs it.
@MainActor @Observable
final class EngineName {
    private(set) var state = EngineNameState()
    /// A rename in flight.
    private(set) var isRenaming = false
    /// The last rename the engine refused or could not get, or a blank name, localized.
    private(set) var lastError: String?

    var name: String? { state.name }
    var color: EngineColor? { state.color }
    var machine: MachineKind? { state.machine }
    /// A colour in flight.
    private(set) var isChoosingColor = false
    /// An emptied name is sent, and the engine goes back to its default name (the Mac's page
    /// of a remote engine); otherwise it is refused as blank.
    var blankRestoresDefault = false

    /// Called on the main actor with each new name the engine gives (a rename from this app,
    /// from another client, or a reconnection's `welcome`).
    @ObservationIgnored var onRenamed: ((String) -> Void)?
    /// Called on the main actor with each new colour the engine gives, as `onRenamed`.
    @ObservationIgnored var onColorChanged: ((EngineColor) -> Void)?
    @ObservationIgnored private var engine: EngineClientProvider?
    @ObservationIgnored private let worker = EngineMirrorWorker()

    init() {}

    func start(engine: @escaping EngineClientProvider) {
        self.engine = engine
        worker.start { [weak self] in
            await EngineMirrorLoop.run(EngineNameState(), engine: engine,
                                       reloads: AsyncStream { _ in }) { [weak self] update in
                await self?.apply(update)
            }
        }
    }

    func stop() {
        worker.cancel()
    }

    func apply(_ update: EngineMirrorUpdate<EngineNameState>) {
        // A lost connection keeps the last name shown, as the list of paired engines does.
        guard case .list(let fresh) = update, fresh.name != nil else { return }
        show(fresh)
    }

    /// Sends `typed` as the engine's new name. Returns the error shown, nil when the engine took
    /// it or nothing had to go.
    @discardableResult
    func rename(_ typed: String) async -> String? {
        lastError = nil
        let name: String
        switch EngineNameEdit(typed, current: state.name, blankRestoresDefault: blankRestoresDefault) {
        case .unchanged: return nil
        case .blank:
            lastError = L10n.engineNameBlank
            return lastError
        case .restoreDefault: name = ""
        case .rename(let trimmed): name = trimmed
        }
        guard state.name != nil, let engine else { return nil }
        isRenaming = true
        defer { isRenaming = false }
        do {
            let client = try await engine()
            let result = try await client.call(RPCMethods.EngineRename.self, EngineRenameParams(name: name))
            var fresh = state
            if fresh.apply(result.engine) { show(fresh) }
            return nil
        } catch {
            lastError = EngineDataError.message(error)
            return lastError
        }
    }

    /// Sends `color` as the engine's colour. Returns the error shown, nil when the engine took
    /// it or nothing had to go.
    @discardableResult
    func setColor(_ color: EngineColor) async -> String? {
        lastError = nil
        guard state.name != nil, color != state.color, let engine else { return nil }
        isChoosingColor = true
        defer { isChoosingColor = false }
        do {
            let client = try await engine()
            let result = try await client.call(RPCMethods.EngineSetColor.self, EngineSetColorParams(color: color))
            var fresh = state
            if fresh.apply(result.engine) { show(fresh) }
            return nil
        } catch {
            lastError = EngineDataError.message(error)
            return lastError
        }
    }

    func clearError() {
        lastError = nil
    }

    private func show(_ fresh: EngineNameState) {
        guard fresh != state else { return }
        let renamed = fresh.name != state.name
        let recoloured = fresh.color != state.color
        state = fresh
        if renamed, let name = fresh.name { onRenamed?(name) }
        if recoloured, let color = fresh.color { onColorChanged?(color) }
    }
}
