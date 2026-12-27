// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

/// A terminal of an engine session: the `slot` of `terminal.*`.
nonisolated public enum TerminalSlot: String, Hashable, Sendable {
    /// The agent's PTY.
    case agent
    case shell
    /// A project process; its session id is the process's.
    case process
}

/// A terminal on the wire: the engine's session id (lower-case) and the slot.
nonisolated struct EngineTerminalAddress: Hashable, Sendable {
    let sessionId: String
    let slot: TerminalSlot

    init(sessionId: String, slot: TerminalSlot) {
        self.sessionId = sessionId.lowercased()
        self.slot = slot
    }

    /// A frame's terminal; nil for a slot this app does not show.
    init?(sessionID: String, slot: String) {
        guard let slot = TerminalSlot(rawValue: slot) else { return nil }
        self.init(sessionId: sessionID, slot: slot)
    }
}

/// The one writer of `terminal.in` of a connection, so frames keep the order they were typed
/// in. A paste is split so each frame stays well under any `max_frame_bytes`; when one piece
/// cannot be sent, the rest of that input is dropped.
nonisolated final class EngineTerminalInput: Sendable {
    /// Largest `terminal.in` payload.
    static let chunkBytes = 16 * 1024

    private struct Item: Sendable {
        let address: EngineTerminalAddress
        let data: Data
        let delay: TimeInterval
    }

    private let items: AsyncStream<Item>.Continuation
    private let writer: Task<Void, Never>

    init(client: EngineClient) {
        let (stream, items) = AsyncStream.makeStream(of: Item.self, bufferingPolicy: .unbounded)
        self.items = items
        writer = Task.detached {
            for await item in stream {
                if item.delay > 0 {
                    try? await Task.sleep(for: .seconds(item.delay))
                }
                var offset = 0
                while offset < item.data.count {
                    let end = min(offset + Self.chunkBytes, item.data.count)
                    let chunk = item.data.subdata(in: offset..<end)
                    offset = end
                    do {
                        try await client.sendStream(TerminalIn(sessionID: item.address.sessionId,
                                                               slot: item.address.slot.rawValue, data: chunk))
                    } catch {
                        Logger.engine.info("Terminal input dropped: \(String(describing: error), privacy: .public)")
                        break
                    }
                }
            }
        }
    }

    /// What the user typed, as the terminal produced it (never through `String`), after
    /// `delay` seconds.
    func send(_ data: Data, to address: EngineTerminalAddress, after delay: TimeInterval = 0) {
        guard !data.isEmpty else { return }
        items.yield(Item(address: address, data: data, delay: delay))
    }

    /// Nothing more is written; what is queued is dropped.
    func finish() {
        items.finish()
        writer.cancel()
    }

    deinit {
        finish()
    }
}

/// Where a wanted terminal's subscription stands.
nonisolated enum EngineTerminalPhase: Equatable, Sendable {
    /// Wanted, waiting for an authenticated connection (or for its next try).
    case idle
    /// A `terminal.subscribe` is out.
    case subscribing
    case subscribed
}

/// A device a terminal is open on, as `open_on` names it.
nonisolated struct TerminalDevice: Equatable, Sendable {
    let name: String
    let kind: ClientKind
    let isTablet: Bool

    init(name: String, kind: ClientKind, isTablet: Bool = false) {
        self.name = name
        self.kind = kind
        self.isTablet = isTablet
    }

    init(_ info: ClientInfo) {
        self.init(name: info.deviceName, kind: info.kind, isTablet: info.isTablet == true)
    }
}

/// Where a terminal is open: on one device at a time (`../engine/docs/protocol.md`,
/// «Terminals: open on one device»).
nonisolated enum TerminalOpenOn: Equatable, Sendable {
    /// On this device: its view shows it.
    case here
    /// On another device, connected or away; nil when the engine names it without a name.
    case elsewhere(TerminalDevice?)
    /// On no device: nobody opened it since the engine started, or a client with no device that
    /// comes back (a command-line client) had it. The view shows it; typing in it opens it here.
    case nowhere

    /// Where it is open by `open_on_device`, compared with this device as the engine names it
    /// (`welcome.terminal_device`).
    static func of(terminalDevice: String?, openOn: ClientInfo?, openOnDevice: String?) -> TerminalOpenOn {
        guard let openOnDevice else { return .nowhere }
        if openOnDevice == terminalDevice { return .here }
        // A device the engine names without a name is «another device».
        return .elsewhere(openOn.flatMap { $0.deviceName.isEmpty ? nil : TerminalDevice($0) })
    }
}

/// A terminal away from this device: open on another device, and not being taken here
/// (`EngineTerminalSubscriptions.take`). The session's view shows its chat instead of its agent's
/// terminal; a terminal with no chat to fall back to (a process's, the Shell tab's) shows where it is
/// open, with «Abrir aquí».
nonisolated struct TerminalAway: Equatable, Sendable {
    /// Where it is open; nil when the engine does not say which.
    let device: TerminalDevice?
}

/// How a failed `terminal.subscribe` is tried again (generic types cannot hold static stored
/// properties, so the policy lives apart from `EngineTerminalSubscriptions`).
nonisolated enum EngineTerminalRetry {
    /// The wait before trying a failed subscribe again: doubling from 250 ms up to 4 s.
    static func delay(afterFailures failures: Int) -> Duration {
        .milliseconds(min(4000, 250 << min(max(failures - 1, 0), 4)))
    }

    /// Tries after a failed subscribe on one connection; after them, `retryIdle(where:)`
    /// (a session that starts running again) or a new connection tries again.
    static let maxTries = 5
}

/// The one client of the engine's terminals, per key, for the
/// Mac's `MacTerminal` and the phone's `HostTerminals`: the subscriptions, the
/// stream frames, who drives the size, and the input.
///
/// Each terminal wanted is remembered with its last size and subscribed again on every
/// authenticated connection: the engine drops a connection's subscriptions when it closes and
/// never replays `terminal.out`. Output that comes while a subscribe is out is newer than its
/// `buffer` (the engine lets the stream flow only once the answer is sent), so it is held and
/// handed over right after the answer. A late answer of an older subscribe (a reconnection or
/// an unsubscribe came meanwhile) is dropped by its generation. A failed subscribe is tried
/// again with a growing wait while the key is still wanted and the connection is up: after an
/// engine restart the session may still be starting.
///
/// A terminal is open on one device at a time, or on none (`../engine/docs/protocol.md`, «Terminals:
/// open on one device»), and that device drives its size. The engine says which device
/// (`open_on_device`, compared with `welcome.terminal_device`); this client keeps no memory of its
/// own of it. The user's gestures move it: `take` (the Terminal button, «Abrir aquí» of a terminal
/// with no chat) is the next subscribe's `drive`, or `terminal.drive` when it is subscribed, and
/// `release` (the Chat button) is `terminal.release`. Opening, showing or hiding a view, a
/// relayout, a session switch or an answer of the engine never move it. A take goes through the
/// connection open when the user made it and dies with it: without a connection it takes nothing,
/// so no intent waits hours for one. Every subscription of a view without `drive` says `resume`, so
/// the engine lets the device's newest view drive the size; a preview says neither.
///
/// Open on another device and not being taken here, a terminal is *away* (`away`,
/// `onAwayChanged`): a terminal with no chat shows where it is open with «Abrir aquí», and what
/// is typed in its view is dropped (`type`). A session's agent view does not look at it: it shows
/// the terminal when the session says it is this device's (`ObservedSession.agentTerminalIsHere`).
@MainActor
final class EngineTerminalSubscriptions<Key: Hashable & Sendable> {
    private struct Entry {
        var cols: Int?
        var rows: Int?
        /// Where it is open, as the engine last said.
        var openOn: TerminalOpenOn = .nowhere
        var phase: EngineTerminalPhase = .idle
        var generation = 0
        /// Failed subscribes on this connection: the next try waits longer.
        var failures = 0
        var held: [Data] = []
        /// Its driver's `client_id` as the engine last said; nil while nobody drives.
        var driver: String?
        /// A view wants it, not only a preview: its subscriptions say `resume`.
        var viewed = false
    }

    /// A subscribe answered: the engine's `buffer` (to paint first) and the output held while
    /// it was out (to paint right after it, in order).
    var onSubscribed: ((Key, TerminalSubscribeResult, _ held: [Data]) -> Void)?
    /// Live output of a subscribed terminal.
    var onOutput: ((Key, Data) -> Void)?
    /// The engine closed a wanted terminal (`terminal.closed`); it is no longer wanted.
    var onClosed: ((Key) -> Void)?
    /// Whether a terminal is away changed (`away`); a terminal no longer wanted is not.
    var onAwayChanged: ((Key, TerminalAway?) -> Void)?
    /// Whether a wanted terminal may be subscribed now. While it says no the terminal stays
    /// idle and nothing goes out; the owner calls `retryIdle(where:)` once it may.
    var canSubscribe: (Key) -> Bool = { _ in true }

    private let client: EngineClient
    private let input: EngineTerminalInput
    /// The size and control calls (`terminal.resize`, `terminal.drive`, `terminal.unsubscribe`,
    /// `terminal.close`), sent one after the other in the order made: a Task each let two quick
    /// resizes reach the engine in either order, leaving the PTY at the older size.
    private let controls: AsyncStream<@Sendable (EngineClient) async -> Void>.Continuation
    private let address: (Key) -> EngineTerminalAddress
    private let describe: (Key) -> String
    private let follower = EngineMirrorWorker()
    private var isFollowing = false
    private var entries: [Key: Entry] = [:]
    /// The user's takes (`take`) on this connection that the engine has not answered yet with the
    /// terminal open here: a terminal in it is not away. Emptied when the connection changes.
    private var taking: Set<Key> = []
    /// What `onAwayChanged` last said of each terminal.
    private var reportedAway: [Key: TerminalAway] = [:]
    private(set) var isAuthenticated = false
    /// The connection's `welcome.client_id`.
    private(set) var clientId: String?
    /// This device as the engine names it where terminals are open (`welcome.terminal_device`);
    /// nil while not authenticated.
    private(set) var terminalDevice: String?
    private var isStopped = false
    private var nextGeneration = 0

    /// `address` is a key's terminal on the wire; `describe` names a key in the log.
    init(client: EngineClient, address: @escaping (Key) -> EngineTerminalAddress,
         describe: @escaping (Key) -> String = { String(describing: $0) }) {
        self.client = client
        self.address = address
        self.describe = describe
        input = EngineTerminalInput(client: client)
        let (stream, controls) = AsyncStream.makeStream(of: (@Sendable (EngineClient) async -> Void).self,
                                                        bufferingPolicy: .unbounded)
        self.controls = controls
        Task.detached {
            for await work in stream { await work(client) }
        }
    }

    // Nothing isolated to protect: the queue's end lets its sender finish what was queued.
    nonisolated deinit {
        controls.finish()
    }

    // MARK: State

    func phase(_ key: Key) -> EngineTerminalPhase? {
        entries[key]?.phase
    }

    func isWanted(_ key: Key) -> Bool {
        entries[key] != nil
    }

    /// Where a wanted terminal is open; nil when it is not wanted.
    func openOn(_ key: Key) -> TerminalOpenOn? {
        entries[key]?.openOn
    }

    /// Whether a terminal is away from this device, as `onAwayChanged` last said: open on another
    /// device and not being taken here.
    func away(_ key: Key) -> TerminalAway? {
        reportedAway[key]
    }

    /// The terminals wanted, with their last size.
    var wanted: [Key: (cols: Int?, rows: Int?)] {
        entries.mapValues { ($0.cols, $0.rows) }
    }

    /// A wanted terminal's driver (`client_id`); nil while nobody drives it.
    func driver(_ key: Key) -> String? {
        entries[key]?.driver
    }

    /// Whether this client drives a wanted terminal's size.
    func isDriving(_ key: Key) -> Bool {
        clientId != nil && entries[key]?.driver == clientId
    }

    // MARK: Owner

    /// Follows the connection and the terminals' frames. Idempotent. The streams are registered
    /// before the lifecycle is followed, and nothing is subscribed before the lifecycle says
    /// the connection is authenticated, so no output of a subscription can be missed.
    func follow() {
        guard !isFollowing, !isStopped else { return }
        isFollowing = true
        let client = client
        follower.start { [weak self] in
            let frames = await client.streams([.terminalOut, .terminalDriver, .terminalClosed])
            let reader = Task { [weak self] in
                for await message in frames {
                    guard let self else { return }
                    await self.receive(message)
                }
            }
            let lifecycle = await client.lifecycle()
            await withTaskCancellationHandler {
                for await event in lifecycle {
                    guard let self else { break }
                    await self.handle(event)
                }
            } onCancel: {
                reader.cancel()
            }
            reader.cancel()
        }
    }

    /// Wants a terminal: subscribes now when the connection is authenticated, and again after
    /// each reconnection; it takes nothing (only `take` does). A view's subscription says `resume`
    /// (the engine gives the terminal back when it is still this device's); a `preview`'s (the
    /// overlay's sources) does not, and never changes the size of the user's view. A view that
    /// comes to a terminal only a preview wanted subscribes again, with `resume`, replacing the
    /// preview's subscription in one step. Returns whether it was new.
    @discardableResult
    func want(_ key: Key, cols: Int?, rows: Int?, preview: Bool = false) -> Bool {
        guard !isStopped else { return false }
        if let entry = entries[key] {
            guard !preview else { return false }
            setSize(key, cols: cols, rows: rows)
            if !entry.viewed {
                entries[key]?.viewed = true
                if isAuthenticated, entry.phase != .idle { send(key) }
            }
            return false
        }
        var entry = Entry(cols: cols, rows: rows)
        entry.viewed = !preview
        entries[key] = entry
        if isAuthenticated { send(key) }
        return true
    }

    /// The user's gesture that brings a terminal here: the Chat/Terminal button, or «Abrir aquí» of
    /// a terminal with no chat. Subscribed, it is `terminal.drive` at the size it is wanted at;
    /// otherwise the next subscribe on this connection carries `drive` (the view the gesture opens
    /// wants it right after). It is no longer away at once. Without a connection it takes nothing,
    /// and one already open here and driven by this connection needs nothing; open here but driven
    /// by another connection of this device (one the engine has not let go yet), it takes the size.
    func take(_ key: Key) {
        guard !isStopped, isAuthenticated, !(entries[key]?.openOn == .here && isDriving(key)),
              taking.insert(key).inserted else { return }
        reportAway(key)
        guard let entry = entries[key], entry.phase == .subscribed else { return }
        drive(key)
    }

    /// The user's Chat button: the terminal is no longer this device's (`terminal.release`), also
    /// when it is not subscribed; a take still in flight ends.
    func release(_ key: Key) {
        guard !isStopped, isAuthenticated else { return }
        dropTake(key)
        let wire = address(key)
        call("terminal.release") { client in
            _ = try await client.call(RPCMethods.TerminalRelease.self,
                                      .init(sessionID: wire.sessionId, slot: wire.slot.rawValue))
        }
    }

    /// The user's take of a terminal whose view will not come (a stopped session that could not
    /// start): it no longer waits for a subscribe.
    func dropTake(_ key: Key) {
        guard taking.remove(key) != nil else { return }
        reportAway(key)
    }

    /// The size the next subscribe asks for; nothing goes out.
    func setSize(_ key: Key, cols: Int?, rows: Int?) {
        guard let cols, let rows, entries[key] != nil else { return }
        entries[key]?.cols = cols
        entries[key]?.rows = rows
    }

    /// Stops wanting a terminal; returns the phase it had (nil when it was not wanted). Nothing
    /// follows it any more, so it is not away.
    @discardableResult
    func remove(_ key: Key) -> EngineTerminalPhase? {
        taking.remove(key)
        let phase = entries.removeValue(forKey: key)?.phase
        setReportedAway(key, nil)
        return phase
    }

    /// Stops wanting a terminal, with `terminal.unsubscribe` when one was out or done.
    func unsubscribe(_ key: Key) {
        guard let phase = remove(key), phase != .idle, !isStopped else { return }
        let wire = address(key)
        call("terminal.unsubscribe") { client in
            _ = try await client.call(RPCMethods.TerminalUnsubscribe.self,
                                      .init(sessionID: wire.sessionId, slot: wire.slot.rawValue))
        }
    }

    /// Closes a terminal in the engine (`terminal.close`), which also ends this client's
    /// subscription there, so it is not subscribed again.
    func close(_ key: Key) {
        guard !isStopped else { return }
        remove(key)
        let wire = address(key)
        call("terminal.close") { client in
            _ = try await client.call(RPCMethods.TerminalClose.self,
                                      .init(sessionID: wire.sessionId, slot: wire.slot.rawValue))
        }
    }

    /// A wanted terminal's new size. Once subscribed it is `terminal.resize`, which the engine
    /// applies while this client drives and otherwise keeps for when it does: a relayout never
    /// takes the terminal.
    func resize(_ key: Key, cols: Int, rows: Int) {
        guard cols > 0, rows > 0, entries[key] != nil else { return }
        setSize(key, cols: cols, rows: rows)
        guard entries[key]?.phase == .subscribed, !isStopped else { return }
        let wire = address(key)
        call("terminal.resize") { client in
            _ = try await client.call(RPCMethods.TerminalResize.self,
                                      .init(sessionID: wire.sessionId, slot: wire.slot.rawValue,
                                            cols: Int64(cols), rows: Int64(rows)))
        }
    }

    /// `terminal.drive` of a take (`take`) at the size the terminal is wanted at. Where it is open
    /// then comes in the engine's `terminal.driver`, which the engine sends this client too: never
    /// assumed from the answer. A drive that fails ends the take.
    private func drive(_ key: Key) {
        guard !isStopped, let entry = entries[key], let cols = entry.cols, let rows = entry.rows,
              cols > 0, rows > 0 else {
            dropTake(key)
            return
        }
        let wire = address(key)
        call("terminal.drive", failed: { [weak self] in self?.dropTake(key) }) { client in
            _ = try await client.call(RPCMethods.TerminalDrive.self,
                                      .init(sessionID: wire.sessionId, slot: wire.slot.rawValue,
                                            cols: Int64(cols), rows: Int64(rows)))
        }
    }

    /// What the user typed in a terminal's view; false when it was dropped, while the terminal is
    /// away: typing would take it, which only the user's gesture does (`take`).
    @discardableResult
    func type(_ data: Data, to key: Key) -> Bool {
        if reportedAway[key] != nil { return false }
        send(data, to: key)
        return true
    }

    /// Input the app itself writes in a terminal (a shell's command), after `delay` seconds; it
    /// goes out wherever the terminal is open.
    func send(_ data: Data, to key: Key, after delay: TimeInterval = 0) {
        guard !isStopped else { return }
        input.send(data, to: address(key), after: delay)
    }

    /// Include requests held back by canSubscribe before the first attempt.
    func retryIdle(where matching: (Key) -> Bool) {
        guard isAuthenticated, !isStopped else { return }
        for (key, entry) in entries
        where entry.phase == .idle && matching(key) {
            send(key)
        }
    }

    /// Nothing is subscribed again, followed or written.
    func stop() {
        isStopped = true
        follower.cancel()
        input.finish()
        entries.removeAll()
        taking.removeAll()
        reportedAway.removeAll()
    }

    // MARK: Engine

    private func handle(_ event: EngineLifecycleEvent) {
        guard !isStopped else { return }
        switch event {
        case .connected(let info):
            clientId = info.clientID
            isAuthenticated = info.authenticated
            terminalDevice = info.terminalDevice
            dropTakes()
            for key in entries.keys {
                entries[key]?.phase = .idle
                entries[key]?.held = []
                entries[key]?.failures = 0
                if info.authenticated { send(key) }
            }
        case .disconnected:
            isAuthenticated = false
            dropTakes()
            for key in entries.keys {
                entries[key]?.phase = .idle
                entries[key]?.held = []
            }
        case .reloadNeeded:
            break
        }
    }

    /// One stream frame of the engine. Visible to tests.
    func receive(_ message: Message) {
        guard !isStopped else { return }
        switch message {
        case .terminalOut(let out):
            guard let key = key(out.sessionID, out.slot), let entry = entries[key] else { return }
            // Held while its subscribe is out, handed over once subscribed, dropped otherwise.
            switch entry.phase {
            case .subscribing: entries[key]?.held.append(out.data)
            case .subscribed: onOutput?(key, out.data)
            case .idle: break
            }
        case .terminalDriver(let frame):
            guard let key = key(frame.sessionID, frame.slot), entries[key] != nil else { return }
            entries[key]?.driver = frame.driverClientID
            setOpenOn(key, .of(terminalDevice: terminalDevice, openOn: frame.openOn, openOnDevice: frame.openOnDevice))
        case .terminalClosed(let closed):
            guard let key = key(closed.sessionID, closed.slot), remove(key) != nil else { return }
            Logger.engine.info("Terminal \(self.describe(key), privacy: .public) closed: \(closed.reason.description, privacy: .public)")
            // Closed, it is open nowhere.
            setReportedAway(key, nil)
            onClosed?(key)
        default:
            break
        }
    }

    /// Where a wanted terminal is open, as the engine says it (an answer or `terminal.driver`):
    /// open here ends a take, and whether it is away is looked at again each time.
    private func setOpenOn(_ key: Key, _ openOn: TerminalOpenOn) {
        guard entries[key] != nil else { return }
        entries[key]?.openOn = openOn
        if openOn == .here { taking.remove(key) }
        reportAway(key)
    }

    /// The one rule of away: open on another device, as the engine last said, and not being taken
    /// here.
    private func reportAway(_ key: Key) {
        if taking.contains(key) {
            setReportedAway(key, nil)
        } else if let entry = entries[key] {
            if case .elsewhere(let device) = entry.openOn {
                setReportedAway(key, TerminalAway(device: device))
            } else {
                setReportedAway(key, nil)
            }
        }
    }

    private func setReportedAway(_ key: Key, _ away: TerminalAway?) {
        guard reportedAway[key] != away else { return }
        reportedAway[key] = away
        onAwayChanged?(key, away)
    }

    /// The connection changed: the takes made on it go with it.
    private func dropTakes() {
        let dropped = taking
        taking.removeAll()
        for key in dropped { reportAway(key) }
    }

    /// The wanted key of a frame's terminal.
    private func key(_ sessionID: String, _ slot: String) -> Key? {
        guard let wire = EngineTerminalAddress(sessionID: sessionID, slot: slot) else { return nil }
        return entries.keys.first { address($0) == wire }
    }

    private func send(_ key: Key) {
        guard var entry = entries[key], canSubscribe(key) else { return }
        nextGeneration += 1
        let generation = nextGeneration
        entry.generation = generation
        entry.phase = .subscribing
        entry.held = []
        entries[key] = entry
        let client = client
        let wire = address(key)
        let drives = taking.contains(key)
        // A view's subscription: the engine gives the terminal back when it is still this
        // device's (a view that comes back, a reconnection, the app started again).
        let resume = !drives && entry.viewed
        let params = TerminalSubscribeParams(sessionID: wire.sessionId, slot: wire.slot.rawValue,
                                             cols: entry.cols.map { Int64($0) }, rows: entry.rows.map { Int64($0) },
                                             drive: drives ? true : nil, resume: resume ? true : nil)
        Task { [weak self] in
            let result: Result<TerminalSubscribeResult, Error>
            do {
                result = .success(try await client.call(RPCMethods.TerminalSubscribe.self, params))
            } catch {
                result = .failure(error)
            }
            self?.subscribed(key, result, generation: generation, drove: drives)
        }
    }

    private func subscribed(_ key: Key, _ result: Result<TerminalSubscribeResult, Error>, generation: Int,
                            drove: Bool) {
        guard !isStopped, var entry = entries[key], entry.generation == generation,
              entry.phase == .subscribing else { return }
        let held = entry.held
        entry.held = []
        switch result {
        case .failure(let error):
            entry.phase = .idle
            entry.failures += 1
            entries[key] = entry
            if drove { dropTake(key) }
            Logger.engine.info("Terminal \(self.describe(key), privacy: .public) could not subscribe: \(String(describing: error), privacy: .public)")
            if entry.failures <= EngineTerminalRetry.maxTries {
                retry(key, after: EngineTerminalRetry.delay(afterFailures: entry.failures), generation: generation)
            }
        case .success(let answer):
            entry.phase = .subscribed
            entry.failures = 0
            entry.driver = answer.driverClientID
            entries[key] = entry
            onSubscribed?(key, answer, held)
            guard let clientId, let now = entries[key], now.generation == generation else { return }
            setOpenOn(key, .of(terminalDevice: terminalDevice, openOn: answer.openOn, openOnDevice: answer.openOnDevice))
            // A subscribe with `drive` is the take's answer, whatever it says.
            if drove { dropTake(key) }
            if !drove, taking.contains(key) {
                // Taken while a subscribe without `drive` was out: it opens here now.
                drive(key)
            } else if answer.driverClientID == clientId, let cols = now.cols, let rows = now.rows,
                      Int64(cols) != answer.cols || Int64(rows) != answer.rows {
                // It drives at a size the view no longer has: the view was laid out while the
                // subscribe was out (an agent terminal the engine starts on demand answers only
                // once its session is ready), and that size was only kept for the next subscribe.
                resize(key, cols: cols, rows: rows)
            }
        }
    }

    /// Tries a failed subscribe again while it is still wanted, idle since that failure, and
    /// the connection is up (a new connection subscribes everything by itself).
    private func retry(_ key: Key, after delay: Duration, generation: Int) {
        Task { [weak self] in
            try? await Task.sleep(for: delay)
            guard let self, !self.isStopped, self.isAuthenticated,
                  let entry = self.entries[key],
                  entry.phase == .idle, entry.generation == generation else { return }
            self.send(key)
        }
    }

    /// `failed` runs on the main actor when `work` throws.
    private func call(_ what: String, failed: (@MainActor @Sendable () -> Void)? = nil,
                      _ work: @escaping @Sendable (EngineClient) async throws -> Void) {
        controls.yield { client in
            do {
                try await work(client)
            } catch {
                Logger.engine.info("\(what, privacy: .public) failed: \(String(describing: error), privacy: .public)")
                if let failed { await failed() }
            }
        }
    }
}
