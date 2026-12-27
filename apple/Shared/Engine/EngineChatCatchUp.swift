// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// Catching a chat up with `chat.history` after it may have missed items: a gap, an engine
/// restart, a watch that did not cover it, a load that failed. Each followed chat has its own cursor.
///
/// The rule is `chat.history {after}`'s: each chat keeps the newest cursor it got and the engine
/// run (`boot_id`) it belongs to.
/// - A chat with no position asks for the newest page, which replaces it.
/// - A chat whose position is of another run sends that cursor anyway; the engine answers a
///   cursor of another run with its newest page, which replaces the chat.
/// - Otherwise it asks `after` its cursor, page by page while `has_more`, up to `maxPages`; a
///   chat of this run with no cursor yet gets the newest page, merged.
///
/// While a load is in flight the live items of its chat wait for it, and a load that a newer one
/// overtook is dropped whole. A chat stays pending until a load of it ends complete.
@MainActor
final class EngineChatCatchUp {
    nonisolated static let pageSize: Int64 = 100
    /// The pages one catch-up asks for at most.
    nonisolated static let maxPages = 20

    /// What a load asks for; `fetch` runs it and `finish`/`fail` take its result.
    struct Request: Sendable {
        let generation: Int
        let sessionId: UUID
        let after: String?
        /// The page is the whole chat.
        let replaces: Bool
        /// The engine run the load was asked in.
        let run: String?
    }

    struct Page: Sendable {
        let items: [ChatItem]
        let cursor: String?
        /// False when it stopped at the page limit with more to come.
        let complete: Bool
        let replaces: Bool
    }

    /// The engine run of the connection, from its welcome.
    private(set) var bootID: String?
    private var positions: [UUID: Position] = [:]
    private var pending: Set<UUID> = []
    private var loads: [UUID: Load] = [:]
    private var generation = 0

    private struct Position {
        let cursor: String?
        let run: String?
    }

    private struct Load {
        let generation: Int
        var queued: [EngineEvent.ChatUpdate] = []
        var prompts: Set<String> = []
    }

    func connected(bootID: String?) {
        self.bootID = bootID
    }

    /// The chat already shows this run's items, with no cursor yet (the Mac's chat, built from
    /// live events): its first catch-up merges the newest page instead of replacing the chat.
    func adoptRun(of sessionId: UUID) {
        if positions[sessionId] == nil { positions[sessionId] = Position(cursor: nil, run: bootID) }
    }

    func isPending(_ sessionId: UUID) -> Bool { pending.contains(sessionId) }

    func markPending(_ sessionId: UUID) { pending.insert(sessionId) }

    /// A replacement page can predate the acknowledgement of a prompt sent
    /// while the page was in flight. Its chat row must survive either order.
    func sent(_ messageId: String, in id: UUID) {
        loads[id]?.prompts.insert(messageId)
    }

    func prompts(in id: UUID) -> Set<String> { loads[id]?.prompts ?? [] }

    /// The session is gone.
    func forget(_ sessionId: UUID) {
        loads[sessionId] = nil
        positions[sessionId] = nil
        pending.remove(sessionId)
    }

    func isLoading(_ id: UUID) -> Bool { loads[id] != nil }

    /// Drops every in-flight load and its live items.
    func cancel() {
        loads.removeAll()
    }

    /// A new load of `sessionId`'s chat, which overtakes only its own previous load. The live items a
    /// load of the same chat held keep waiting.
    func begin(_ sessionId: UUID) -> Request {
        generation += 1
        let queued = loads[sessionId]?.queued ?? []
        loads[sessionId] = Load(generation: generation, queued: queued, prompts: prompts(in: sessionId))
        pending.insert(sessionId)
        let held = positions[sessionId]
        let replaces = held == nil || held?.run != bootID
        return Request(generation: generation, sessionId: sessionId, after: held?.cursor, replaces: replaces,
                       run: bootID)
    }

    /// A live item of the chat being loaded waits for the load; false when no load holds it.
    func queue(_ item: EngineEvent.ChatUpdate, for sessionId: UUID) -> Bool {
        guard isLoading(sessionId) else { return false }
        loads[sessionId]?.queued.append(item)
        return true
    }

    /// Whether the load is still the one in flight.
    func isCurrent(_ request: Request) -> Bool {
        loads[request.sessionId]?.generation == request.generation
    }

    /// Takes a page of the load in flight: records the chat's position and ends the load.
    /// Returns the live items that waited for it, to apply after the page.
    func finish(_ request: Request, with page: Page) -> [EngineEvent.ChatUpdate] {
        guard isCurrent(request) else { return [] }
        if page.cursor != nil || page.replaces {
            positions[request.sessionId] = Position(cursor: page.cursor, run: request.run)
        }
        if page.complete { pending.remove(request.sessionId) }
        return end(request.sessionId)
    }

    /// A load that failed: its chat stays pending, from the same position. Returns the live items
    /// that waited for it, or nil when a newer load overtook it.
    func fail(_ request: Request) -> [EngineEvent.ChatUpdate]? {
        guard isCurrent(request) else { return nil }
        return end(request.sessionId)
    }

    private func end(_ id: UUID) -> [EngineEvent.ChatUpdate] {
        loads.removeValue(forKey: id)?.queued ?? []
    }

    /// Runs the load's `chat.history` calls.
    nonisolated static func fetch(_ request: Request, on client: EngineClient) async throws -> Page {
        let sessionID = EngineID.wire(request.sessionId)
        var items: [ChatItem] = []
        var cursor = request.after
        let pagesOn = !request.replaces && request.after != nil
        var pages = 0
        while true {
            pages += 1
            let page = try await client.call(RPCMethods.ChatHistory.self,
                                             .init(sessionID: sessionID, after: cursor, limit: pageSize))
            // A reset supersedes even earlier pages of this load. Its hasMore points backwards.
            if request.replaces || page.reset == true {
                return Page(items: page.items, cursor: page.cursor, complete: true, replaces: true)
            }
            items += page.items
            cursor = page.cursor ?? cursor
            let complete = !pagesOn || !page.hasMore
            if complete || page.cursor == nil || pages == maxPages {
                return Page(items: items, cursor: cursor, complete: complete, replaces: false)
            }
        }
    }
}
