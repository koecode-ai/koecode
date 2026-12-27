// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

/// The terminals this device shows of one host: the agent's
/// PTY, a session's shell and a project process (`agent`, `shell`, `process`) over
/// `terminal.subscribe`/`terminal.out`, with what the user types going back as `terminal.in`.
/// It feeds the host's `TerminalStreamService`, which the views and the overlay read.
///
/// Each terminal wanted is remembered with its last size and subscribed again on every
/// connection: the engine drops a connection's subscriptions when it closes and never replays
/// `terminal.out`, so after a reconnection the service's buffer is replaced by the new
/// `buffer` (never appended to). Subscribing again is not idempotent in the engine (it ends
/// the old subscription and takes the size again), so a second view of the same terminal does
/// not send another `terminal.subscribe`.
///
/// A terminal is open on one device at a time (`../engine/docs/protocol.md`, «Terminals: open on
/// one device»): only the user's gesture brings it here (`take`: the Chat/Terminal button, «Abrir
/// aquí» of a terminal with no chat), never a view that appears, a session switch or a
/// reconnection, which subscribes again with `resume` and gets it back from the engine. Open on
/// another device, it is away (`away`): the session shows its chat, and a process's or a shell's
/// view shows where it is open. When the view goes, the terminal stays open here until another
/// device takes it. A preview (the overlay's sources, a take being recorded) watches at the size of
/// the device where it is open, and never sets the size of the user's view.
@MainActor
@Observable
final class HostTerminals {
    nonisolated struct Key: Hashable, Sendable {
        let sessionId: UUID
        let slot: TerminalSlot
    }

    typealias Phase = EngineTerminalPhase

    let streams: TerminalStreamService
    /// A terminal the engine closed (`terminal.closed`) while subscribed; it is not
    /// subscribed again.
    var closedHandlers: [Key: () -> Void] = [:]
    var onClosed: ((Key) -> Void)?
    /// Whether a terminal is away changed (`away(sessionId:slot:)`).
    var onAwayChanged: ((Key, TerminalAway?) -> Void)?

    let subscriptions: EngineTerminalSubscriptions<Key>
    /// Live consumers of each terminal on this host (the interactive view, the overlay's
    /// preview, a take being recorded, a warmed-up source): the engine's subscription is one
    /// per key and only the last consumer to go unsubscribes. Per host, so a new active Mac
    /// starts with none.
    private var consumers: [Key: Int] = [:]
    /// The terminals away from this device, as the engine last said; the views follow it (it is
    /// the one observed property), also once no view follows the terminal.
    private(set) var away: [Key: TerminalAway] = [:]
    /// The engine's sessions that run, as the mirror last said.
    private var runningSessions: [UUID: SessionStatus] = [:]
    /// Sessions whose `session.start` is out (`HostConnection.openAgentTerminal`): the engine
    /// starts nothing on a subscribe and answers `conflict` for a stopped session, so their
    /// agent terminal is subscribed only once the start is answered.
    private var startingSessions: Set<UUID> = []
    private var isStopped = false
    private let client: EngineClient
    /// What waits its turn behind images on their way to a terminal, in the order the user did it.
    private enum Input {
        case typed(Data)
        /// Images, being read since they were pasted.
        case images(Task<[PromptImage]?, Never>, count: Int)
    }

    /// The terminals images are being pasted in, each with what the user did behind them.
    private var pastes: [Key: [Input]] = [:]
    /// The device a session's agent terminal is open on, as its session says it: `away` hears nothing
    /// of a terminal no view follows.
    @ObservationIgnored var agentTerminalOpenOn: (UUID) -> String? = { _ in nil }
    /// Images could not be pasted: why, for the user.
    var onPasteFailed: ((String) -> Void)?

    init(client: EngineClient, streams: TerminalStreamService) {
        self.client = client
        self.streams = streams
        subscriptions = EngineTerminalSubscriptions(
            client: client,
            address: { EngineTerminalAddress(sessionId: EngineID.wire($0.sessionId), slot: $0.slot) },
            describe: { "\($0.slot.rawValue) of \($0.sessionId.uuidString.prefix(8))" })
        subscriptions.onSubscribed = { [weak self] key, answer, held in
            guard let self else { return }
            self.streams.replaceBuffer(sessionId: key.sessionId, slot: key.slot, with: answer.buffer)
            for data in held { self.streams.receive(sessionId: key.sessionId, slot: key.slot, data: data) }
        }
        subscriptions.onOutput = { [weak self] key, data in
            self?.streams.receive(sessionId: key.sessionId, slot: key.slot, data: data)
        }
        subscriptions.onClosed = { [weak self] key in
            self?.closedHandlers.removeValue(forKey: key)?()
            self?.onClosed?(key)
        }
        subscriptions.onAwayChanged = { [weak self] key, away in
            self?.away[key] = away
            // Nothing that waits goes. Images already on their way bring the terminal back when they
            // arrive, so looking where it is open before each paste is not enough.
            if away != nil { self?.pastes[key]?.removeAll() }
            self?.onAwayChanged?(key, away)
        }
        subscriptions.canSubscribe = { [weak self] key in
            !(key.slot == .agent && self?.startingSessions.contains(key.sessionId) == true)
        }
        subscriptions.follow()
    }

    // MARK: State

    /// Where a terminal's subscription stands; nil when it is not wanted.
    func phase(sessionId: UUID, slot: TerminalSlot) -> Phase? {
        subscriptions.phase(Key(sessionId: sessionId, slot: slot))
    }

    /// The terminals wanted, with their last size.
    var wanted: [Key: (cols: Int?, rows: Int?)] {
        subscriptions.wanted
    }

    /// Live consumers of a terminal (`retain`/`release`).
    func consumerCount(sessionId: UUID, slot: TerminalSlot) -> Int {
        consumers[Key(sessionId: sessionId, slot: slot)] ?? 0
    }

    /// Where a wanted terminal is open; nil when it is not wanted.
    func openOn(sessionId: UUID, slot: TerminalSlot) -> TerminalOpenOn? {
        subscriptions.openOn(Key(sessionId: sessionId, slot: slot))
    }

    /// Whether a terminal is away from this device: open on another device and not being taken here.
    func away(sessionId: UUID, slot: TerminalSlot) -> TerminalAway? {
        away[Key(sessionId: sessionId, slot: slot)]
    }

    /// The user's gesture that brings a terminal here (`EngineTerminalSubscriptions.take`): the
    /// Chat/Terminal button before its view appears, or «Abrir aquí» of a terminal with no chat.
    func take(sessionId: UUID, slot: TerminalSlot) {
        subscriptions.take(Key(sessionId: sessionId, slot: slot))
    }

    /// The user's Chat button: the terminal is no longer this device's
    /// (`EngineTerminalSubscriptions.release`).
    func letGo(sessionId: UUID, slot: TerminalSlot) {
        subscriptions.release(Key(sessionId: sessionId, slot: slot))
    }

    // MARK: Consumers

    /// A consumer of a terminal comes (a view, an overlay source): counted, and the terminal
    /// subscribed at its size (a terminal already wanted sends no second `terminal.subscribe`:
    /// the engine's is not idempotent). It takes nothing (`take`). A `preview` never changes the
    /// size a view asked for: only the user's view says the size the terminal is taken at.
    func retain(sessionId: UUID, slot: TerminalSlot, cols: Int? = nil, rows: Int? = nil, preview: Bool = false) {
        guard !isStopped else { return }
        let key = Key(sessionId: sessionId, slot: slot)
        consumers[key, default: 0] += 1
        subscriptions.want(key, cols: cols, rows: rows, preview: preview)
    }

    /// A consumer goes: only the last one unsubscribes and empties the buffer (the next
    /// subscribe brings a fresh one). A release with no retain is ignored: unsubscribing
    /// «just in case» would cut the stream of the consumers that remain.
    func release(sessionId: UUID, slot: TerminalSlot) {
        guard !isStopped else { return }
        let key = Key(sessionId: sessionId, slot: slot)
        guard let count = consumers[key] else {
            Logger.terminal.warning("Terminal release with no retain for \(slot.rawValue, privacy: .public): ignored")
            return
        }
        guard count <= 1 else {
            consumers[key] = count - 1
            return
        }
        consumers[key] = nil
        unsubscribe(sessionId: sessionId, slot: slot)
        streams.clearBuffer(sessionId: sessionId, slot: slot)
    }

    // MARK: Views

    /// Starts receiving a terminal at the view's size; subscribes now when connected, and
    /// again after each reconnection. A terminal already wanted only keeps the new size.
    func subscribe(sessionId: UUID, slot: TerminalSlot, cols: Int? = nil, rows: Int? = nil) {
        guard !isStopped else { return }
        subscriptions.want(Key(sessionId: sessionId, slot: slot), cols: cols, rows: rows)
    }

    /// Stops receiving a terminal: `terminal.unsubscribe` when it was subscribed (or being
    /// subscribed); it is not subscribed again.
    func unsubscribe(sessionId: UUID, slot: TerminalSlot) {
        subscriptions.unsubscribe(Key(sessionId: sessionId, slot: slot))
    }

    /// The view's new size (already debounced by the view): `terminal.resize`, which the
    /// engine applies while this client drives and otherwise keeps for when it does.
    func resize(sessionId: UUID, slot: TerminalSlot, cols: Int, rows: Int) {
        subscriptions.resize(Key(sessionId: sessionId, slot: slot), cols: cols, rows: rows)
    }

    /// What the user typed, as the terminal produced it (never through `String`); dropped while the
    /// terminal is away. While images are being pasted it waits, to go after them.
    @discardableResult
    func send(_ data: Data, sessionId: UUID, slot: TerminalSlot) -> Bool {
        let key = Key(sessionId: sessionId, slot: slot)
        if pastes[key] != nil {
            pastes[key]?.append(.typed(data))
            return true
        }
        return subscriptions.type(data, to: key)
    }

    /// Whether images are on their way to a terminal.
    func isPastingImages(sessionId: UUID, slot: TerminalSlot) -> Bool {
        pastes[Key(sessionId: sessionId, slot: slot)] != nil
    }

    /// Pastes images of this device in a session's terminal, whose programs cannot read this
    /// device's clipboard: the engine saves them on its computer and pastes their paths
    /// (`terminal.paste_images`). Images pasted while others are on their way go after them. When some
    /// fail the user is told, and nothing behind them goes: a Return would send the message without
    /// its image. It all goes on when the terminal's view goes.
    func pasteImages(_ images: PastedImages, sessionId: UUID, slot: TerminalSlot) {
        let key = Key(sessionId: sessionId, slot: slot)
        guard !isStopped, away[key] == nil else { return }
        let count = images.reads.count
        let read = Task { count > PromptImageEncoding.maxCount ? nil : await Self.encoded(images) }
        guard pastes[key] == nil else {
            pastes[key]?.append(.images(read, count: count))
            return
        }
        pastes[key] = [.images(read, count: count)]
        Task { await sendPastes(to: key) }
    }

    private func sendPastes(to key: Key) async {
        while let next = pastes[key]?.first {
            pastes[key]?.removeFirst()
            switch next {
            case .typed(let data):
                if !isElsewhere(key) { subscriptions.type(data, to: key) }
            case .images(let read, let count):
                let problem = await upload(read, count: count, to: key)
                guard !isStopped else { return }
                if let problem {
                    pastes[key] = nil
                    onPasteFailed?(problem)
                }
            }
        }
        pastes[key] = nil
    }

    /// Whether a terminal is open on another device, also when no view follows it.
    private func isElsewhere(_ key: Key) -> Bool {
        if away[key] != nil { return true }
        guard key.slot == .agent, subscriptions.phase(key) == nil, let openOn = agentTerminalOpenOn(key.sessionId) else { return false }
        return openOn != subscriptions.terminalDevice
    }

    /// The images as the engine takes them; nil when one is not an image.
    private static func encoded(_ images: PastedImages) async -> [PromptImage]? {
        var encoded: [PromptImage] = []
        for read in images.reads {
            guard let bytes = await read(), let image = await Task.detached(operation: {
                PromptImageEncoding.decode(bytes).flatMap { PromptImageEncoding.encode($0) }
            }).value else { return nil }
            encoded.append(image)
        }
        return encoded
    }

    /// Why the images were not pasted; nil when they were.
    private func upload(_ read: Task<[PromptImage]?, Never>, count: Int, to key: Key) async -> String? {
        guard count <= PromptImageEncoding.maxCount else { return L10n.chatImageLimit }
        guard let encoded = await read.value else { return L10n.chatImageRefused }
        guard let limit = await client.state.info?.maxFrameBytes else { return L10n.engineActionNotConnected }
        let params = TerminalPasteImagesParams(sessionID: EngineID.wire(key.sessionId), slot: key.slot.rawValue, images: [])
        let request: @Sendable ([PromptImage]) -> TerminalPasteImagesParams = {
            var request = params
            request.images = $0
            return request
        }
        guard let prepared = await Task.detached(operation: { [encoded] in
            PromptImageEncoding.prepare(encoded, for: RPCMethods.TerminalPasteImages.self, limit: Int(limit), request: request)
        }).value else { return L10n.chatImageTooLarge }
        // It moved to another device since the paste: images would take it from there. Nothing is typed
        // in it either.
        guard !isElsewhere(key) else {
            pastes[key]?.removeAll()
            return nil
        }
        do {
            _ = try await client.call(RPCMethods.TerminalPasteImages.self, request(prepared))
            return nil
        } catch {
            Logger.terminal.error("terminal.paste_images failed: \(String(describing: error), privacy: .public)")
            return Self.pasteProblem(error)
        }
    }

    private static func pasteProblem(_ error: Error) -> String {
        if case .engine(let refusal)? = error as? EngineRPCError {
            switch refusal.code {
            // An engine from before the call: what to do, not that it failed.
            case .unknownMethod: return L10n.engineRemedyUpdateEngine
            case .conflict: return L10n.engineActionSessionNotRunning
            default: return L10n.engineActionFailed(reason: refusal.detail.map { EngineText.display($0) } ?? refusal.message)
            }
        }
        return EngineActionKind.message(for: error, kind: .prompt)
            ?? L10n.engineActionFailed(reason: error.localizedDescription)
    }

    /// Closes a terminal on the Mac (the shell's PTY): `terminal.close`, which also ends this
    /// client's subscription in the engine, so it is not subscribed again.
    func close(sessionId: UUID, slot: TerminalSlot) {
        subscriptions.close(Key(sessionId: sessionId, slot: slot))
    }

    /// A session can start elsewhere after our start failed. Its retained terminal
    /// may still be waiting for its very first subscribe: when the session starts, and again
    /// when it is ready.
    func sessionsRunning(_ running: [UUID: SessionStatus]) {
        let started = Set(running.filter { runningSessions[$0.key] != $0.value }.keys)
        runningSessions = running
        guard !started.isEmpty, !isStopped else { return }
        subscriptions.retryIdle { started.contains($0.sessionId) }
    }

    /// A `session.start` goes out for a stopped session: its agent terminal, wanted or not yet,
    /// sends no `terminal.subscribe` until `sessionStartAnswered`.
    func sessionStarting(_ sessionId: UUID) {
        guard !isStopped else { return }
        startingSessions.insert(sessionId)
    }

    /// The `session.start` was answered. `started`: the agent terminal is subscribed now when a
    /// view still wants it; otherwise nothing goes out (the view goes back to the chat), and the
    /// user's take of it ends.
    func sessionStartAnswered(_ sessionId: UUID, started: Bool) {
        guard startingSessions.remove(sessionId) != nil, !isStopped else { return }
        let agent = Key(sessionId: sessionId, slot: .agent)
        guard started else {
            subscriptions.dropTake(agent)
            return
        }
        subscriptions.retryIdle { $0 == agent }
    }

    /// Whether a session's `session.start` is out.
    func isStarting(_ sessionId: UUID) -> Bool {
        startingSessions.contains(sessionId)
    }

    /// The host is let go of: nothing is subscribed again, no consumer is counted and the
    /// buffers are emptied.
    func stop() {
        guard !isStopped else { return }
        isStopped = true
        subscriptions.stop()
        closedHandlers.removeAll()
        consumers.removeAll()
        away.removeAll()
        startingSessions.removeAll()
        pastes.removeAll()
        streams.clearAllBuffers()
    }

    /// One stream frame of the engine. Visible to tests.
    func receive(_ message: Message) {
        subscriptions.receive(message)
    }
}
