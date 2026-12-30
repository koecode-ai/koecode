// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

/// Only completed reads count towards the budget. A small minimum also bounds expired entries.
struct ChatImageCache<Key: Hashable> {
    private let limit: Int
    private var bytes = 0
    private var values: [Key: ChatImageResult] = [:]
    private var order: [Key] = []

    init(limit: Int = 30 * 1024 * 1024) { self.limit = limit }

    mutating func read(_ key: Key) -> ChatImageResult? {
        guard let value = values[key] else { return nil }
        order.removeAll { $0 == key }
        order.append(key)
        return value
    }

    mutating func store(_ value: ChatImageResult, for key: Key) {
        if let old = values.updateValue(value, forKey: key) {
            bytes -= max(1024, old.data.count)
            order.removeAll { $0 == key }
        }
        bytes += max(1024, value.data.count)
        order.append(key)
        while bytes > limit, let oldest = order.first, let removed = values.removeValue(forKey: oldest) {
            order.removeFirst()
            bytes -= max(1024, removed.data.count)
        }
    }
}

/// Converts KoeWire session and chat changes into AppEvents and sends
/// commands with the same translator that receives their results.
///
/// The owner chooses whether to follow the visible chat or every open session.
/// Each watched chat loads its newest page with `chat.history`. A new watch does not resend what arrived while a chat was
/// not watched, so the feed keeps each loaded chat's newest cursor: coming back to a chat, a
/// new connection or a gap ask for what changed with `after`, page by page. A chat that may
/// have missed something stays pending until a load of it ends well under a watch that covers
/// it. A page repeats what the live `chat.upsert`s brought; the translator's revisions keep
/// every item once.
///
/// While the iPhone's session list is on screen its sessions are watched too (`list`), for the
/// last message each row shows under the name, as Android's list does: each one gets its newest
/// page once, and then `after` the cursor it got whenever it may have missed something (it was
/// not watched, or a new connection). Their live items only move that line: their chats are not
/// loaded nor kept.
@MainActor
final class HostSessionFeed {
    private let client: EngineClient
    weak var appState: AppState?
    /// Where the events go (state, voice, the session FSM); nil keeps only the snapshots.
    weak var dispatcher: ActionDispatcher?
    /// The language a dictated prompt asks the engine to answer in (`voice.language`).
    var voiceLanguage: () -> String = { Locale.current.language.languageCode?.identifier ?? "en" }
    /// The connection's engine when the device has several: its sessions' app ids may be
    /// aliases (`EngineSessionAliases`).
    var engineId: () -> UUID? = { nil }

    enum ChatScope { case visible, allOpen }
    private let scope: ChatScope
    private var openChats: Set<UUID> = []
    private var followed: Set<UUID> {
        scope == .allOpen ? openChats : Set(shownSessionId.map { [$0] } ?? [])
    }

    /// The session on screen, also the default destination of a prompt.
    private(set) var shownSessionId: UUID?

    private var translators: [UUID: EngineSessionTranslator] = [:]
    /// Each loaded chat's position. The chats that may have missed
    /// something (no longer watched, or with a load that failed or stopped halfway) stay
    /// pending; the next watch that covers one catches it up.
    private let chatLoads = EngineChatCatchUp()
    /// The engine took this device's credentials on the current connection (its lifecycle's
    /// `connected`): prompts go out; without it they wait in the outbox.
    private(set) var isAuthenticated = false
    private(set) var imageFrameLimit = 1 << 20

    private struct ImageKey: Hashable {
        let engine: UUID?
        let session: UUID
        let image: String
    }
    private var cache = ChatImageCache<ImageKey>()
    private var downloads: [ImageKey: Task<ChatImageResult, Error>] = [:]

    func image(_ id: String, in session: UUID) async throws -> ChatImageResult {
        let key = ImageKey(engine: engineId(), session: session, image: id)
        if let cached = cache.read(key) { return cached }
        if let download = downloads[key] { return try await download.value }
        let params = ChatImageParams(sessionID: EngineID.wire(session), imageID: id)
        let download = Task { [client] in try await client.call(RPCMethods.ChatImage.self, params) }
        downloads[key] = download
        defer { downloads[key] = nil }
        let result = try await download.value
        cache.store(result, for: key)
        return result
    }

    /// Asks for a call whose input the chat holds clipped (`chat.item`) and shows it whole.
    func loadWholeItem(_ itemID: String, in session: UUID) async throws {
        let item = try await client.call(RPCMethods.ChatItem.self,
                                         ChatItemParams(sessionID: EngineID.wire(session), itemID: itemID)).item
        guard let whole = Self.message(for: item) else { return }
        appState?.updateMessage(id: whole.id, for: session) { $0.takeInput(of: whole) }
    }

    private func rememberUpload(_ item: ChatItem, row: String, session: UUID) {
        guard let refs = item.user?.images, !refs.isEmpty,
              let sent = appState?.messages(for: session).first(where: { $0.id == row })?.pendingImages,
              sent.count == refs.count else { return }
        for (ref, photo) in zip(refs, sent.map(\.image)) where ref.size == photo.data.count && ref.mimeType == photo.mimeType {
            let key = ImageKey(engine: engineId(), session: session, image: ref.id)
            cache.store(ChatImageResult(data: photo.data, expired: false), for: key)
        }
    }

    private func publishImages(_ session: KoeWire.Session, id: UUID) {
        let observed = appState?.observedSession(for: id)
        if observed?.imageFeed !== self {
            observed?.imageFeed = self
            observed?.loadChatImage = { [weak self] key in
                guard let self else { throw CancellationError() }
                return try await self.image(key, in: id)
            }
            observed?.loadWholeItem = { [weak self] item in
                guard let self else { throw CancellationError() }
                try await self.loadWholeItem(item, in: id)
            }
        }
        observed?.imageConnection = connection
        observed?.imageInput = session.imageInput == true
    }
    /// The prompts written while the engine is away, and those whose `session.send` lost its
    /// connection.
    private let outbox = PromptOutbox()
    private var draining: Set<UUID> = []
    private var waitingForConnection: Set<UUID> = []
    /// Counts the authenticated connections: a prompt whose send failed on an older one goes
    /// again at once on the one up now.
    private var connection = 0
    private let eventsWorker = EngineMirrorWorker()
    /// The `chat.watch`es in the order they were asked for: each one sends what is watched when
    /// its turn comes, so the engine ends with the last set.
    private var watchChain: Task<Void, Never>?

    /// The sessions of the list on screen (the iPhone's), watched with the shown one.
    private(set) var listedSessionIds: Set<UUID> = []
    /// The sessions whose last message is current: loaded while they were watched, and watched
    /// since. The others are loaded again, after the cursor they got.
    private var currentLastMessages: Set<UUID> = []
    /// A listed session whose load failed waits for the next change of the list.
    private var failedLastMessages: Set<UUID> = []
    /// Each session's newest cursor of its last-message loads.
    private var lastMessageCursors: [UUID: String] = [:]
    /// The item each last message comes from: an older item does not replace it.
    private var lastMessageItems: [UUID: (id: String, ts: Int64)] = [:]
    /// The load of a last message in flight (one at a time), and its generation, so one that a
    /// lost connection left behind is dropped.
    private var lastMessageTask: Task<Void, Never>?
    private var lastMessageGeneration = 0
    private let lifecycleWorker = EngineMirrorWorker()

    init(client: EngineClient, scope: ChatScope = .visible) {
        self.scope = scope
        self.client = client
        outbox.onGiveUp = { [weak self] entry in self?.promptNotSent(entry) }
    }

    private var orderedByMirror = false
    private var continuousWatch: Task<Void, Error>?
    private(set) var chatWatchFailed = false
    /// Project the final state only after emitting turn edges to the dispatcher.
    func applyOpenSession(_ engineSession: KoeWire.Session, answeredLocally: Bool, to sessionId: UUID, terminalDevice: String?) {
        publishImages(engineSession, id: sessionId)
        appState?.updateSession(sessionId) { snapshot in
            snapshot.applyTurnState(engine: engineSession, permissionAnsweredLocally: answeredLocally)
            snapshot.applyParity(engine: engineSession)
            snapshot.applyListing(engine: engineSession)
            snapshot.terminalDevice = terminalDevice
        }
        dispatcher?.voiceFSMAdapter?.reconcileVoicePermission(for: sessionId)
    }

    var onState: ((UUID, KoeWire.Session, Bool) -> Void)?
    var onEvent: ((AppEvent) -> Void)?
    func session(_ id: UUID) -> KoeWire.Session? { translators[id]?.session }
    func needsChatCatchUp(_ id: UUID) -> Bool { chatLoads.isPending(id) }

    func start(orderedByMirror: Bool = false) {
        self.orderedByMirror = orderedByMirror
        if !orderedByMirror { startChatEvents() }
        let client = client
        lifecycleWorker.start { [weak self] in
            for await event in await client.lifecycle() {
                await self?.handle(event)
            }
        }
    }

    private func startChatEvents() {
        let client = client
        eventsWorker.start { [weak self] in
            for await event in await client.events([.chatUpsert]) {
                guard let update = event.chatUpdate else { continue }
                await self?.received(update)
            }
        }
    }

    func stop() {
        continuousWatch?.cancel()
        continuousWatch = nil
        eventsWorker.cancel()
        lifecycleWorker.cancel()
        chatLoads.cancel()
        stopLastMessageLoads()
        isAuthenticated = false
        cache = ChatImageCache()
        downloads.removeAll()
        outbox.giveUpAll()
    }

    // MARK: Sessions

    /// The events of each session's new state (in `rev` order), before `AppState` takes the
    /// snapshot. A visible-only host already builds initial state from the listing.
    func apply(sessions: [KoeWire.Session]) {
        var seen: Set<UUID> = []
        var events: [AppEvent] = []
        var changes: [(UUID, KoeWire.Session, Bool)] = []
        for session in sessions {
            guard let id = appID(session.id) else { continue }
            guard scope == .visible || openChats.contains(id) else { continue }
            publishImages(session, id: id)
            seen.insert(id)
            var translator = translators[id] ?? EngineSessionTranslator(appSessionId: id)
            if translator.session == session { continue }
            if let old = translator.session {
                #if os(iOS)
                // Only a transition between engine records confirms a close. The app snapshot
                // can already contain a local open that the engine has not received yet.
                if old.webView != nil && session.webView == nil { appState?.observedSession(for: id).webPreview = nil }
                #endif
                // A restarted engine numbers revisions again.
                events += session.rev <= old.rev ? translator.reload(session: session) : translator.apply(session: session)
            } else {
                let initial = translator.apply(session: session)
                if scope == .allOpen { events += initial }
            }
            translators[id] = translator
            changes.append((id, session, translator.isPendingPermissionAnsweredLocally))
        }
        for id in translators.keys where !seen.contains(id) {
            translators[id] = nil
            chatLoads.forget(id)
            forgetLastMessage(of: id)
        }
        emit(events)
        for (id, session, answered) in changes { onState?(id, session, answered) }
    }

    private func appID(_ wire: String) -> UUID? {
        EngineSessionAliases.shared.local(wire, engine: engineId())
    }

    // MARK: The shown chat

    /// Opening a window session never calls session.start, even for a dormant agent.
    func followsOpenChat(_ id: UUID) -> Bool { openChats.contains(id) }

    func followOpenSessions(_ ids: Set<UUID>) {
        guard scope == .allOpen, ids != openChats else { return }
        let added = ids.subtracting(openChats)
        for id in openChats.subtracting(ids) {
            chatLoads.forget(id)
            translators[id] = nil
            appState?.historyLoadingSessionIds.remove(id)
        }
        openChats = ids
        loadChats(added)
    }

    /// Shows `sessionId`'s chat (nil: none). A chat seen for the first time
    /// loads its newest page; one already loaded gets what it missed. The chat already shown
    /// asks for nothing, unless its last load failed.
    func show(_ sessionId: UUID?) {
        guard scope == .visible else {
            shownSessionId = sessionId
            return
        }
        guard sessionId != shownSessionId else {
            if let sessionId, !chatLoads.isLoading(sessionId), isAuthenticated, chatLoads.isPending(sessionId) { loadChats(followed) }
            return
        }
        // The chat left behind is no longer watched.
        if let left = shownSessionId {
            chatLoads.cancel()
            chatLoads.markPending(left)
            appState?.historyLoadingSessionIds.remove(left)
        }
        shownSessionId = sessionId
        currentLastMessages.formIntersection(watchedSessionIds)
        loadChats(followed)
    }

    /// What `chat.watch` asks for: the shown chat and the listed sessions.
    private var watchedSessionIds: Set<UUID> {
        listedSessionIds.union(followed)
    }

    private func handle(_ event: EngineLifecycleEvent) {
        switch event {
        case .connected(let info):
            isAuthenticated = info.authenticated
            guard info.authenticated else { return }
            connection += 1
            waitingForConnection.removeAll()
            imageFrameLimit = Int(info.maxFrameBytes)
            for (id, translator) in translators {
                if let session = translator.session { publishImages(session, id: id) }
            }
            let previousBoot = chatLoads.bootID
            continuousWatch = nil
            chatLoads.connected(bootID: info.bootID)
            // A new connection watches the chats its hello named: say which again, and fill what they missed.
            currentLastMessages = []
            // A continuous watch gets replay on the same boot. A gap explicitly
            // invalidates it. Other watches may have missed items while narrowed.
            if orderedByMirror && previousBoot == info.bootID && connection > 1 {
                loadChats(followed.filter { chatLoads.isPending($0) })
            } else {
                loadChats(followed)
            }
            flushOutbox()
            loadLastMessages()
        case .reloadNeeded(.newBoot):
            // The welcome above already started the new boot's history loads.
            break
        case .reloadNeeded:
            currentLastMessages = []
            loadChats(followed)
            loadLastMessages()
        case .disconnected:
            isAuthenticated = false
            stopLastMessageLoads()
        }
    }

    private func loadChats(_ ids: Set<UUID>) {
        for id in ids {
            if scope == .allOpen && isAuthenticated { chatLoads.adoptRun(of: id) }
            chatLoads.markPending(id)
        }
        guard isAuthenticated else { return }
        let client = client
        let watch = sendWatch()
        for id in ids {
            let request = chatLoads.begin(id)
            if request.replaces, appState?.sessions[id]?.messages.isEmpty == true {
                appState?.historyLoadingSessionIds.insert(id)
            }
            Task { [weak self] in
                do {
                    try await watch.value
                    let page = try await EngineChatCatchUp.fetch(request, on: client)
                    self?.loaded(page, request: request)
                } catch {
                    self?.loadFailed(error, request: request)
                }
            }
        }
    }

    /// The result of a load. One that the shown chat or the connection has left behind is
    /// dropped whole: its items go to no chat, and its chat stays pending.
    private func loaded(_ page: EngineChatCatchUp.Page, request: EngineChatCatchUp.Request) {
        guard chatLoads.isCurrent(request) else { return }
        let sessionId = request.sessionId
        var translator = translators[sessionId] ?? EngineSessionTranslator(appSessionId: sessionId)
        let voice = dispatcher?.voiceFSMAdapter
        let missed = page.items.filter { $0.kind == .assistant && !translator.hasApplied($0) }
        let sent = chatLoads.prompts(in: sessionId)
        let queued = chatLoads.finish(request, with: page)
        // The snapshot may already contain the reply that arrived live. Let
        // its event reach the dispatcher exactly once instead of consuming it
        // silently as history. Other history must never replay notifications.
        let liveAnswers = Set(queued.compactMap { update -> String? in
            let item = update.item
            guard !update.replayed, item.kind == .assistant, !translator.hasApplied(item) else { return nil }
            return item.id
        })
        let items = page.items.filter { !liveAnswers.contains($0.id) }
        if page.replaces { translator.forgetChatRevisions() }
        for item in items where item.kind == .user {
            rememberUpload(item, row: translator.chatRowId(ofPrompt: item.id), session: sessionId)
        }
        Self.applyHistory(items, replaces: page.replaces, to: appState, sessionId: sessionId,
                          translator: &translator, sentDuringLoad: sent)
        translators[sessionId] = translator
        for item in page.items { noteLastMessage(item, in: sessionId) }
        finishLoad(of: sessionId, queued: queued)
        voice?.recoverVoiceReply(in: sessionId, missed: Set(missed.map(\.id)).subtracting(liveAnswers))
    }

    /// What `chat.history` brought for a chat, shown without events: nothing of it is read
    /// aloud, sounds or changes the session's state. With `replaces` the items are the chat (the newest page; a prompt
    /// this app sent that the page does not hold yet stays); otherwise each item not applied yet
    /// at its revision is added in order, or changed in its place.
    static func applyHistory(_ items: [ChatItem], replaces: Bool, to appState: AppState?, sessionId: UUID,
                             translator: inout EngineSessionTranslator, sentDuringLoad: Set<String> = []) {
        for item in items where item.kind == .user {
            appState?.observedSession(for: sessionId).imageDraft.confirm(translator.chatRowId(ofPrompt: item.id))
        }
        if replaces {
            let previous = appState?.messages(for: sessionId) ?? []
            for item in items { _ = translator.apply(chatItem: item) }
            var messages = Self.messages(for: items) { translator.chatRowId(ofPrompt: $0) }
            let shownIds = Set(messages.map(\.id))
            // A prompt this app sent that the page does not hold yet stays, one still in its
            // outbox, and one it gave up, so the user still sees what was not sent.
            messages += previous.filter {
                $0.type == .user && !shownIds.contains($0.id) &&
                    (sentDuringLoad.contains($0.id) || [.sending, .queued, .failed].contains($0.status))
            }
            appState?.updateSession(sessionId) { $0.messages = messages }
            if let snapshot = appState?.sessions[sessionId], snapshot.isProcessing || snapshot.isCompacting {
                appState?.showThinking(for: sessionId)
            }
            return
        }
        for item in items {
            let applied = translator.appliedRev(ofChatItem: item.id)
            if let applied, item.rev <= applied { continue }
            _ = translator.apply(chatItem: item)
            if item.kind == .subagent, item.subagent?.toolUseID.isEmpty == false {
                if let activity = EngineSessionTranslator.subagentActivity(of: item) {
                    appState?.showSubagent(activity, in: sessionId)
                }
                continue
            }
            guard let message = Self.message(for: item, promptId: translator.chatRowId(ofPrompt: item.id)) else { continue }
            if appState?.containsMessage(id: message.id, for: sessionId) == true {
                // In its place, keeping the card its row carries.
                appState?.updateMessage(id: message.id, for: sessionId) { shown in
                    var changed = message
                    changed.subagent = message.subagent ?? shown.subagent
                    shown = changed
                }
            } else if applied == nil {
                // New while the chat was not watched; a changed item the chat shows under
                // another id (an answer) is already there.
                appState?.appendMessageBeforeThinking(message, for: sessionId)
            }
        }
    }

    private func loadFailed(_ error: Error, request: EngineChatCatchUp.Request) {
        // Its chat stays pending: loaded again, from the same cursor, the next time it is shown,
        // on the next connection or after a gap.
        Logger.engine.info("Chat could not load: \(String(describing: error), privacy: .public)")
        guard let queued = chatLoads.fail(request) else { return }
        finishLoad(of: request.sessionId, queued: queued)
    }

    private func finishLoad(of sessionId: UUID, queued: [EngineEvent.ChatUpdate]) {
        appState?.historyLoadingSessionIds.remove(sessionId)
        for update in queued { apply(update, in: sessionId) }
    }

    /// A `chat.upsert`'s item (internal for the live-versus-history test).
    func received(_ item: ChatItem) {
        received(.init(item: item, replayed: false))
    }

    func received(_ update: EngineEvent.ChatUpdate) {
        let item = update.item
        guard let sessionId = appID(item.sessionID) else { return }
        if watchedSessionIds.contains(sessionId) { noteLastMessage(item, in: sessionId) }
        guard followed.contains(sessionId) else { return }
        if chatLoads.queue(update, for: sessionId) { return }
        apply(update, in: sessionId)
    }

    /// Only live updates reach the dispatcher. Replayed items use the same rules as history.
    private func apply(_ update: EngineEvent.ChatUpdate, in sessionId: UUID) {
        let item = update.item
        var translator = translators[sessionId] ?? EngineSessionTranslator(appSessionId: sessionId)
        if !update.replayed, item.kind == .user {
            appState?.observedSession(for: sessionId).imageDraft.confirm(translator.chatRowId(ofPrompt: item.id))
        }
        guard !translator.hasApplied(item) else { return }
        rememberUpload(item, row: translator.chatRowId(ofPrompt: item.id), session: sessionId)
        // Replay can arrive before, during or after history. Only the pending
        // dictated turn may speak, even when the mirror needs no history page.
        if update.replayed {
            Self.applyHistory([item], replaces: false, to: appState, sessionId: sessionId, translator: &translator)
            translators[sessionId] = translator
            if item.kind == .assistant {
                dispatcher?.voiceFSMAdapter?.recoverVoiceReply(in: sessionId, missed: [item.id])
            }
            return
        }
        let events = translator.apply(chatItem: item)
        translators[sessionId] = translator
        // The line first, under the item's id: the dispatcher's own for a cancel is then the same.
        if item.kind == .status, Self.isLiveStatusLine(item), let message = Self.message(for: item) {
            addStatusLine(message.text, id: message.id, in: sessionId)
        }
        emit(events)
        if item.kind == .user, let row = Self.message(for: item, promptId: translator.chatRowId(ofPrompt: item.id)),
           !row.imageIDs.isEmpty || item.user?.delivery == .discarded {
            if appState?.containsMessage(id: row.id, for: sessionId) == true {
                appState?.updateMessage(id: row.id, for: sessionId) {
                    $0.imageIDs = row.imageIDs
                    $0.pendingImages = []
                    $0.status = row.status
                }
            } else {
                appState?.appendMessageBeforeThinking(row, for: sessionId)
            }
        }
    }

    private func emit(_ events: [AppEvent]) {
        guard let dispatcher else { return }
        for event in events { dispatcher.processEvent(event); onEvent?(event) }
    }

    // MARK: Watching

    /// Sends `chat.watch` after the ones asked for before, with what is watched when it goes out.
    private func sendWatch() -> Task<Void, Error> {
        if scope == .allOpen, let continuousWatch { return continuousWatch }
        let previous = watchChain
        let client = client
        let call = Task { [weak self] in
            await previous?.value
            guard let self else { return }
            if self.scope == .allOpen {
                let sentOn = self.connection
                do {
                    try await client.watchChats(ChatWatch(all: true))
                    if sentOn == self.connection { self.chatWatchFailed = false }
                } catch {
                    if sentOn == self.connection {
                        self.chatWatchFailed = true
                        self.continuousWatch = nil
                        for id in self.openChats { self.chatLoads.markPending(id) }
                    }
                    throw error
                }
                return
            }
            let ids = self.watchedSessionIds.map(EngineID.wire).sorted()
            try await client.watchChats(ChatWatch(sessionIDs: ids))
        }
        if scope == .allOpen { continuousWatch = call }
        watchChain = Task { _ = try? await call.value }
        return call
    }

    // MARK: The list's last messages

    /// The sessions of the list on screen (empty: none on screen). Their chats are watched with
    /// the shown one, and each one whose last message is not current is loaded, one at a time.
    func list(_ sessionIds: Set<UUID>) {
        // A load that failed is tried again on the next change of the list.
        failedLastMessages = []
        guard sessionIds != listedSessionIds else {
            loadLastMessages()
            return
        }
        listedSessionIds = sessionIds
        // A session no longer watched may miss what it says next.
        currentLastMessages.formIntersection(watchedSessionIds)
        guard isAuthenticated else { return }  // the next connection watches them
        _ = sendWatch()
        loadLastMessages()
    }

    /// Loads the next listed session whose last message is not current, after the watch that
    /// covers it: what it says from then on arrives live.
    private func loadLastMessages() {
        guard isAuthenticated, lastMessageTask == nil else { return }
        let waiting = listedSessionIds.subtracting(currentLastMessages).subtracting(failedLastMessages)
        guard let sessionId = waiting.min(by: { $0.uuidString < $1.uuidString }) else { return }
        let cursor = lastMessageCursors[sessionId]
        let request = EngineChatCatchUp.Request(generation: lastMessageGeneration, sessionId: sessionId,
                                                after: cursor, replaces: cursor == nil, run: nil)
        let watch = watchChain
        let client = client
        lastMessageTask = Task { [weak self] in
            await watch?.value
            let page = try? await EngineChatCatchUp.fetch(request, on: client)
            self?.lastMessageLoaded(page, request: request)
        }
    }

    private func lastMessageLoaded(_ page: EngineChatCatchUp.Page?, request: EngineChatCatchUp.Request) {
        guard request.generation == lastMessageGeneration else { return }
        lastMessageTask = nil
        let sessionId = request.sessionId
        if let page, listedSessionIds.contains(sessionId) {
            for item in page.items { noteLastMessage(item, in: sessionId) }
            lastMessageCursors[sessionId] = page.cursor
            if page.complete { currentLastMessages.insert(sessionId) }
        } else if page == nil {
            Logger.engine.info("Last message of a listed session could not load")
            failedLastMessages.insert(sessionId)
        }
        loadLastMessages()
    }

    private func stopLastMessageLoads() {
        lastMessageTask?.cancel()
        lastMessageTask = nil
        lastMessageGeneration += 1
        currentLastMessages = []
    }

    private func forgetLastMessage(of sessionId: UUID) {
        currentLastMessages.remove(sessionId)
        failedLastMessages.remove(sessionId)
        lastMessageCursors[sessionId] = nil
        lastMessageItems[sessionId] = nil
        appState?.sessionLastMessages[sessionId] = nil
    }

    /// `item` as the session's last message, when it is a message no older than the one held.
    private func noteLastMessage(_ item: ChatItem, in sessionId: UUID) {
        guard let text = Self.lastMessageLine(of: item) else { return }
        if let held = lastMessageItems[sessionId], held.id != item.id, item.ts < held.ts { return }
        lastMessageItems[sessionId] = (item.id, item.ts)
        if appState?.sessionLastMessages[sessionId] != text {
            appState?.sessionLastMessages[sessionId] = text
        }
    }

    /// The longest last message a row keeps: it shows two lines at most.
    nonisolated static let lastMessageLength = 300

    /// A prompt, an answer or a peer message on one line, as a session row shows it (Android's
    /// `messageOneLine`): its markdown gone (`MarkdownSanitizer.plainText`), its lines joined.
    /// nil for any other item, and for a message with no words.
    static func lastMessageLine(of item: ChatItem) -> String? {
        guard item.kind == .user || item.kind == .assistant || item.kind == .peer,
              let message = message(for: item) else { return nil }
        let line = MarkdownSanitizer.plainText(message.text)
            .split(whereSeparator: \.isNewline)
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }
            .joined(separator: " ")
        return line.isEmpty ? nil : String(line.prefix(lastMessageLength))
    }

    // MARK: Chat items as messages

    /// The status lines the live events do not already show (a session start is
    /// `agentSessionStarted`'s line).
    private static func isLiveStatusLine(_ item: ChatItem) -> Bool {
        item.status?.code == .cancelled || item.status?.code == .contextCleared
    }

    /// A page of the chat as the live events show it: each row comes from the same factory
    /// (`ChatMessage.toolCall`, `.thread`, `.peer`, `.agentStartLine`) and the same conversions
    /// of the translator (`toolInfo(of:)`, `threadItem(of:)`, `subagentActivity(of:)`) that
    /// `ActionDispatcher` uses.
    static func messages(for items: [ChatItem], promptId: (String) -> String = { $0 }) -> [ChatMessage] {
        var messages: [ChatMessage] = []
        for item in items {
            if item.kind == .subagent, item.subagent?.toolUseID.isEmpty == false {
                // `ChatEventHandler.updateSubagentActivity`: the card goes on the row of its call.
                if let activity = EngineSessionTranslator.subagentActivity(of: item),
                   let index = messages.firstIndex(where: { $0.id == activity.toolUseId }) {
                    messages[index].subagent = activity
                    continue
                }
            }
            guard var message = message(for: item, promptId: promptId(item.id)) else { continue }
            if let index = messages.firstIndex(where: { $0.id == message.id }) {
                message.subagent = message.subagent ?? messages[index].subagent
                messages[index] = message
            } else {
                messages.append(message)
            }
        }
        return messages
    }

    /// One chat item as the chat shows it, under the id the live events use for it; nil for
    /// what the chat does not show as a row.
    static func message(for item: ChatItem, promptId: String? = nil) -> ChatMessage? {
        let date = Date(timeIntervalSince1970: Double(item.ts) / 1000)
        switch item.kind {
        case .user:
            guard let user = item.user else { return nil }
            if let injected = EngineSessionTranslator.injectedPeer(ofPrompt: user.text, id: promptId ?? item.id) {
                return ChatMessage.peer(injected, timestamp: date)
            }
            var row = ChatMessage(id: promptId ?? item.id, text: user.text, type: .user, timestamp: date,
                               status: Self.status(of: user.delivery))
            row.imageIDs = user.images?.map(\.id) ?? []
            return row
        case .assistant:
            guard let text = item.assistant?.text,
                  !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
            return ChatMessage(id: item.id, text: text, type: .assistant, timestamp: date)
        case .tool:
            // A subagent's calls are not rows of the main chat.
            guard let state = item.tool?.state, let tool = EngineSessionTranslator.toolInfo(of: item),
                  tool.agentId == nil || state == .denied else { return nil }
            return ChatMessage.toolCall(name: tool.name, inputJSON: tool.input, id: tool.toolUseId ?? item.id,
                                        success: state != .failed && state != .denied,
                                        isComplete: state != .running, autoApproved: tool.autoApproved,
                                        denialReason: tool.denialReason, diffData: tool.diffData,
                                        thread: tool.thread, clippedItem: tool.clippedItem, timestamp: date)
        case .peer:
            return EngineSessionTranslator.peerInfo(of: item).map { ChatMessage.peer($0, timestamp: date) }
        case .status:
            guard let status = item.status else { return nil }
            let text: String?
            switch status.code {
            case .cancelled: text = L10n.chatStatusCancelled
            case .contextCleared: text = L10n.chatStatusContextCleared
            // The item's text is how the agent started; its model is the session's, not the item's.
            case .sessionStarted: text = ChatMessage.agentStartLine(source: status.text, model: nil)
            // The engine's text names the agent and the command it did not send, or says that
            // the agent turned voice mode off and why.
            case .commandUnsupported, .voiceEnded:
                text = status.message.map(EngineText.display).flatMap { $0.isEmpty ? nil : $0 }
            default: text = nil
            }
            return text.map { ChatMessage(id: item.id, text: $0, type: .info, timestamp: date) }
        case .error:
            if let notice = EngineSessionTranslator.terminalNotice(item) {
                return ChatMessage.peer(notice, timestamp: date)
            }
            guard let message = item.error?.message else { return nil }
            let text = EngineText.display(message)
            return text.isEmpty ? nil : ChatMessage(id: item.id, text: text, type: .assistant, timestamp: date)
        case .permission, .files, .plan, .thought:
            return EngineSessionTranslator.threadItem(of: item).map(ChatMessage.thread(_:))
        case .subagent:
            guard let activity = EngineSessionTranslator.subagentActivity(of: item) else { return nil }
            return .subagentCard(activity, timestamp: date)
        case .unknown:
            return nil
        }
    }

    /// A prompt's mark as its item's delivery says; a value the app does not know is a sent one.
    static func status(of delivery: ChatUserDelivery) -> MessageStatus {
        switch delivery {
        case .delivered: return .delivered
        case .discarded: return .cancelled
        case .received, .unknown: return .sent
        }
    }

    // MARK: Actions (one rpc each)

    /// A prompt for the shown session, as the chat input and the voice hand it over
    /// (`ActionDispatcher.onTranscriptionReady`): shown at once under the `message_id` it goes
    /// out with, which is also its chat item's id, so the engine's item does not show it twice.
    @discardableResult
    func sendPrompt(_ text: String, isVoice: Bool, images: [PromptImage] = []) -> String? {
        guard let sessionId = appState?.activeSessionId else { return nil }
        return sendPrompt(text, to: sessionId, isVoice: isVoice, images: images)
    }

    /// A prompt for one session of this engine, shown or not: the Mac routes each prompt by
    /// its session's engine rather than by the one session a device shows. Without the engine
    /// it waits in the outbox, shown «En cola», and goes out when the engine is back.
    /// `images` go with it (the web preview's annotated screenshot). Nil: there is nothing to send.
    @discardableResult
    func sendPrompt(_ text: String, to sessionId: UUID, isVoice: Bool, images: [PromptImage] = [],
                    messageId: String = EngineSessionCommands.messageId(for: nil)) -> String? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty || !images.isEmpty else { return nil }
        if appState?.containsMessage(id: messageId, for: sessionId) == true { return messageId }
        appState?.onUserInteraction?(sessionId)
        dispatcher?.voiceFSMAdapter?.trackVoicePrompt(isVoice ? messageId : nil, in: sessionId)
        outbox.appState = appState
        let entry = outbox.entry(trimmed, messageId: messageId, sessionId: sessionId, isVoice: isVoice,
                                 images: images)
        var row = ChatMessage(id: messageId, text: trimmed, type: .user, status: isAuthenticated ? .sending : .queued)
        row.pendingImages = images.map(ChatAttachment.init)
        appState?.appendMessageBeforeThinking(row, for: sessionId)
        guard isAuthenticated else {
            outbox.add(entry)
            return messageId
        }
        enqueue(entry)
        return messageId
    }

    /// «Reintentar» of a prompt not sent: the same text under the same `message_id`, so an
    /// engine that took it the first time does not take it twice. Without the engine it waits in
    /// the outbox, «En cola», like a new one. False for a row that is no prompt not sent.
    @discardableResult
    func retryPrompt(_ messageId: String, in sessionId: UUID) -> Bool {
        guard let appState,
              let prompt = appState.messages(for: sessionId).first(where: { $0.id == messageId && $0.type == .user }),
              prompt.status == .failed else { return false }
        appState.onUserInteraction?(sessionId)
        outbox.appState = appState
        let entry = outbox.entry(prompt.text, messageId: messageId, sessionId: sessionId, isVoice: false, images: prompt.pendingImages.map(\.image))
        guard isAuthenticated else {
            appState.updateMessageStatus(messageId: messageId, for: sessionId, status: .queued)
            outbox.add(entry)
            return true
        }
        appState.updateMessageStatus(messageId: messageId, for: sessionId, status: .sending)
        enqueue(entry)
        return true
    }

    /// `session.send` for a prompt already in the chat under its `messageId`. One that ends
    /// without the engine's answer goes to the outbox, which says whether it goes again now,
    /// waits «En cola» for the next connection, or is given up («No enviado»).
    private func send(_ prompt: PromptOutbox.Entry) async {
        var entry = prompt
        let sessionId = entry.sessionId
        chatLoads.sent(entry.messageId, in: sessionId)
        if scope == .allOpen && !entry.announced {
            entry.announced = true
            dispatcher?.processEvent(.userMessage(text: entry.text, sessionId: sessionId, messageId: entry.messageId,
                                                  source: .macos, isVoice: entry.isVoice))
        }
        claimBackgroundTurn(sessionId)
        let call = withTranslator(sessionId) {
            EngineSessionCommands(sessionId: sessionId).send(entry.text, messageId: entry.messageId,
                                                             voiceLanguage: entry.isVoice ? voiceLanguage() : nil,
                                                             images: entry.images, translator: &$0)
        }
        let sentOn = connection
        do {
            try await call.run(on: client)
            sent(entry)
        } catch {
            sendFailed(entry, error: error, sentOn: sentOn)
        }
    }

    private func sent(_ entry: PromptOutbox.Entry) {
        guard let appState,
              appState.messages(for: entry.sessionId).first(where: { $0.id == entry.messageId })?.status == .sending
        else { return }
        appState.updateMessageStatus(messageId: entry.messageId, for: entry.sessionId, status: .sent)
    }

    private func sendFailed(_ entry: PromptOutbox.Entry, error: Error, sentOn: Int) {
        Logger.engine.error("session.send failed for \(entry.sessionId) (\(entry.messageId, privacy: .public)): \(String(describing: error), privacy: .public)")
        if case .engine(let rpc) = error as? EngineRPCError, let detail = rpc.detail,
           detail.code == "session_input_in_use" {
            addInfo(EngineText.display(detail), in: entry.sessionId)
            if entry.images.isEmpty, let state = appState,
               state.observedSession(for: entry.sessionId).imageDraft.images.isEmpty,
               let drafts = dispatcher?.promptDrafts?(entry.sessionId), drafts.draft(for: entry.sessionId).isEmpty {
                drafts.setDraft(entry.text, for: entry.sessionId)
                state.updateSession(entry.sessionId) { session in
                    session.messages.removeAll { $0.id == entry.messageId }
                }
                Self.promptNotSent(entry.messageId, in: entry.sessionId, dispatcher: dispatcher, state: state)
                return
            }
        } else if !entry.images.isEmpty, case .engine(let rpc) = error as? EngineRPCError {
            let reason: String = switch rpc.detail?.code {
            case "session_image_channel_unsupported": L10n.chatImageChannelUnsupported
            case "session_image_refused": L10n.chatImageRefused
            case "session_image_not_saved": L10n.chatImageNotSaved
            default: SessionActionFailure.reason(for: error)
            }
            addInfo(reason, in: entry.sessionId)
            appState?.observedSession(for: entry.sessionId).imageDraft.problem = reason
        } else if PromptOutbox.retry(after: error) == .never,
           let text = EngineActionKind.message(for: error, kind: .prompt) {
            addInfo(text, in: entry.sessionId)
        }
        let again = outbox.deliveryFailed(entry, error: error, connected: isAuthenticated,
                                          newerConnection: connection != sentOn)
        if again { outbox.add(entry) }
        else if connection == sentOn, PromptOutbox.retry(after: error) == .nextConnection {
            waitingForConnection.insert(entry.sessionId)
        }
    }

    private func promptNotSent(_ entry: PromptOutbox.Entry) {
        if !entry.images.isEmpty, let state = appState,
           state.observedSession(for: entry.sessionId).imageDraft.restore(entry) {
            state.updateSession(entry.sessionId) { session in
                session.messages.removeAll { $0.id == entry.messageId }
            }
        }
        Self.promptNotSent(entry.messageId, in: entry.sessionId, dispatcher: dispatcher, state: appState)
    }

    /// Also used when the window closed before the prompt could reach the feed.
    static func promptNotSent(_ messageId: String, in sessionId: UUID, dispatcher: ActionDispatcher?, state: AppState?) {
        dispatcher?.processEvent(AppEvent(sessionId: sessionId, type: .promptNotSent(messageId: messageId)))
        if state?.sessions[sessionId]?.isProcessing == true {
            state?.updateSession(sessionId) { $0.isProcessing = false }
        }
    }

    private func claimBackgroundTurn(_ sessionId: UUID) {
        guard appState?.sessions[sessionId]?.isBackgroundTurn == true else { return }
        appState?.updateSession(sessionId) { $0.claimTurnForUser() }
        appState?.showThinking(for: sessionId)
    }

    private func enqueue(_ entry: PromptOutbox.Entry) {
        if draining.contains(entry.sessionId) || waitingForConnection.contains(entry.sessionId) {
            outbox.add(entry)
        } else {
            // The first prompt goes out now. Claim the turn before the writer task yields.
            // Queued prompts claim it only when their send starts.
            claimBackgroundTurn(entry.sessionId)
            drain(entry.sessionId, first: entry)
        }
    }

    private func flushOutbox() {
        for id in Set(outbox.entries.map(\.sessionId)) { drain(id) }
    }

    /// A session has one writer. Other sessions can progress while this one starts.
    private func drain(_ id: UUID, first: PromptOutbox.Entry? = nil) {
        guard draining.insert(id).inserted else { return }
        Task {
            defer { draining.remove(id) }
            if let first { await send(first) }
            while isAuthenticated, !waitingForConnection.contains(id), !Task.isCancelled, let entry = outbox.takeNext(in: id) {
                appState?.updateMessageStatus(messageId: entry.messageId, for: id, status: .sending)
                if entry.images.isEmpty { await send(entry) }
                else { await resumeImages(entry) }
            }
        }
    }

    private func resumeImages(_ entry: PromptOutbox.Entry) async {
        let generation = connection
        let id = EngineID.wire(entry.sessionId)
        var started = false
        let reason = L10n.chatImageUnavailable
        do {
            for _ in 0..<60 {
                let list = try await client.call(RPCMethods.SessionList.self, .init())
                guard generation == connection, isAuthenticated else {
                    sendFailed(entry, error: EngineRPCError.notConnected, sentOn: generation)
                    return
                }
                guard let session = list.sessions.first(where: { $0.id == id }) else { break }
                publishImages(session, id: entry.sessionId)
                if session.status == .stopped {
                    if !started {
                        guard await startSession(entry.sessionId) else { break }
                        started = true
                    }
                } else if session.status == .running, session.imageInput == true {
                    await send(entry)
                    return
                }
                try await Task.sleep(for: .milliseconds(500))
            }
        } catch {
            sendFailed(entry, error: error, sentOn: generation)
            return
        }
        addInfo(reason, in: entry.sessionId)
        appState?.updateMessageStatus(messageId: entry.messageId, for: entry.sessionId, status: .failed)
        promptNotSent(entry)
    }

    /// `ActionDispatcher.onRespondPermission`: `permission.answer` with allow, allow always or
    /// deny, and a card's `optionId` (`onRespondPermissionOption`); accepting a question sends
    /// nothing (`EngineSessionCommands.sendsNothing`).
    func respondPermission(sessionId: UUID, granted: Bool, always: Bool, optionId: String? = nil) {
        let pending = appState?.sessions[sessionId]
        guard !EngineSessionCommands.sendsNothing(granted: granted, tool: pending?.pendingPermissionTool,
                                                  question: pending?.pendingAskUserQuestion),
              let requestId = pending?.pendingPermissionRequestId else { return }
        let call = withTranslator(sessionId) {
            EngineSessionCommands(sessionId: sessionId).answerPermission(
                EngineSessionCommands.response(granted: granted, always: always), optionId: optionId,
                requestId: requestId, translator: &$0)
        }
        perform(call, .permission, answering: requestId, in: sessionId)
    }

    /// `ActionDispatcher.onAnswerAskUserQuestion`: one `question.answer` with the part answered and
    /// the option chosen.
    func answerQuestion(sessionId: UUID, questionIndex: Int, optionIndex: Int) {
        guard let requestId = appState?.sessions[sessionId]?.pendingPermissionRequestId else { return }
        let call = withTranslator(sessionId) {
            EngineSessionCommands(sessionId: sessionId).answerQuestion(requestId: requestId, questionIndex: questionIndex,
                                                                       optionIndex: optionIndex, translator: &$0)
        }
        perform(call, .question, answering: requestId, in: sessionId)
    }

    /// `ActionDispatcher.onCancelExecution`: `session.cancel`, and the chat's «cancelled»
    /// line once the engine took it (its `cancelled` item shows the same line, once).
    func cancel(sessionId: UUID) {
        // A turn the engine opened is not the user's to stop.
        guard appState?.sessions[sessionId]?.isBackgroundTurn != true else { return }
        perform(EngineSessionCommands(sessionId: sessionId).cancel, .cancel, in: sessionId) { [weak self] in
            self?.addStatusLine(L10n.chatStatusCancelled, in: sessionId)
        }
    }

    /// `session.set_permission_mode` out of `plan` with `continue`. Awaited, so the card waits
    /// for the answer; a refusal is said in the chat with the engine's own text.
    func approvePlan(sessionId: UUID, agentDefault: KoeWire.PermissionMode?) async {
        do {
            try await EngineSessionCommands(sessionId: sessionId).approvePlan(agentDefault: agentDefault).run(on: client)
        } catch {
            Logger.engine.error("session.set_permission_mode failed for \(sessionId): \(String(describing: error), privacy: .public)")
            addInfo(SessionActionFailure.reason(for: error), in: sessionId)
        }
    }

    /// A status line, unless the chat already shows the same one after its last prompt.
    private func addStatusLine(_ text: String, id: String = UUID().uuidString, in sessionId: UUID) {
        appState?.appendStatusLineOnce(text, id: id, for: sessionId)
    }

    /// A concurrent start on another device also leaves the session running.
    /// Other failures belong in the originating chat.
    func startSession(_ id: UUID) async -> Bool {
        do {
            try await EngineSessionCommands(sessionId: id).start.run(on: client)
            return true
        } catch where EngineActionKind.isAlreadyRunning(error) {
            return true
        } catch {
            Logger.engine.error("session.start failed for \(id): \(String(describing: error), privacy: .public)")
            if let text = EngineActionKind.message(for: error, kind: .start) { addInfo(text, in: id) }
            return false
        }
    }

    /// `session.close`; the screen moves to another running session, or to the list.
    func closeSession(_ sessionId: UUID) {
        perform(EngineSessionCommands(sessionId: sessionId).close, nil, in: sessionId)
        guard let appState, appState.activeSessionId == sessionId else { return }
        appState.activeSessionId = appState.sortedSessions.first { $0.id != sessionId && $0.isRunning }?.id
    }

    /// `session.clear`: the engine starts a new agent session; the screen stays on it.
    func clearSession(_ sessionId: UUID) {
        perform(EngineSessionCommands(sessionId: sessionId).clear, nil, in: sessionId)
    }

    /// `session.delete`: the engine removes the session; the screen goes back to the list.
    func deleteSession(_ sessionId: UUID) {
        perform(EngineSessionCommands(sessionId: sessionId).delete, nil, in: sessionId)
        if appState?.activeSessionId == sessionId { appState?.activeSessionId = nil }
    }

    /// The session's translator, made when it has none yet, for a command to take note on.
    private func withTranslator<T>(_ sessionId: UUID, _ body: (inout EngineSessionTranslator) -> T) -> T {
        var translator = translators[sessionId] ?? EngineSessionTranslator(appSessionId: sessionId)
        defer { translators[sessionId] = translator }
        return body(&translator)
    }

    // MARK: Failures

    /// Runs one rpc; a failure is said in the chat (`EngineActionKind.message`), and an answer
    /// to `requestId` that did not land opens its card again with what the engine holds.
    private func perform(_ call: EngineSessionCommands.Call, _ kind: EngineActionKind?, answering requestId: String? = nil,
                         in sessionId: UUID,
                         onSuccess: (@MainActor () -> Void)? = nil) {
        if requestId != nil { appState?.onUserInteraction?(sessionId) }
        let client = client
        Task { @MainActor [weak self] in
            do {
                try await call.run(on: client)
                onSuccess?()
            } catch {
                self?.failed(error, kind: kind, answering: requestId, in: sessionId)
            }
        }
    }

    private func failed(_ error: Error, kind: EngineActionKind?, answering requestId: String?, in sessionId: UUID) {
        Logger.engine.error("Engine action \(String(describing: kind), privacy: .public) failed for \(sessionId): \(String(describing: error), privacy: .public)")
        guard let kind else {
            if let text = EngineActionKind.message(for: error, kind: .cancel) { addInfo(text, in: sessionId) }
            return
        }
        if let requestId { reopenCard(of: requestId, in: sessionId) }
        if let text = EngineActionKind.message(for: error, kind: kind) { addInfo(text, in: sessionId) }
    }

    private func addInfo(_ text: String, in sessionId: UUID) {
        appState?.appendMessageBeforeThinking(ChatMessage(text: text, type: .info), for: sessionId)
    }

    private func reopenCard(of requestId: String, in sessionId: UUID) {
        guard let info = translators[sessionId]?.forgetLocalAnswer(to: requestId) else { return }
        if appState?.sessions[sessionId]?.isWaitingPermission == true {
            appState?.updateSession(sessionId) { snapshot in
                guard snapshot.pendingPermissionRequestId == info.requestId else { return }
                snapshot.pendingAskUserQuestion = info.askUserQuestion
            }
            dispatcher?.voiceFSMAdapter?.questionPartReopened(in: sessionId)
        } else {
            dispatcher?.processEvent(AppEvent(sessionId: sessionId, type: .permissionRequested(permission: info)))
        }
    }
}
