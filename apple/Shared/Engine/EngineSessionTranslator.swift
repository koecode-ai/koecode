// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// Turns what the engine says about one session (its `Session` after each `session.upsert` or
/// `session.patch`, and its `chat.upsert` items) into the `AppEvent`s a session of the app emits
/// in the same situations. No I/O: `HostSessionFeed` feeds it
/// and emits what it returns.
///
/// Repeats give nothing: a `Session` whose `rev` is not newer than the last one applied, and a
/// chat item whose `rev` is not newer than the last one of the same id (a replay after a
/// `resync`, a reload after the engine restarted).
nonisolated struct EngineSessionTranslator {
    let appSessionId: UUID

    /// The last `Session` applied; nil before the first.
    private(set) var session: KoeWire.Session?
    private var chatRevs: [String: Int64] = [:]
    /// Tool calls whose `toolStarted` / `toolFinished` went out, by chat item id.
    private var startedTools: Set<String> = []
    private var finishedTools: Set<String> = []
    /// The denial reason each finished call last showed, by chat item id.
    private var denialReasons: [String: String] = [:]
    /// Prompts this app sent, by the engine's `message_id` (lower case): the chat already shows
    /// them under the app's own message id.
    private var sentMessages: [String: String] = [:]
    /// The delivery each prompt last showed, by its engine id (lower case).
    private var deliveries: [String: ChatUserDelivery] = [:]
    private var shownForeignMessages: Set<String> = []
    /// `peer` items whose `peerMessage` went out, by id.
    private var shownPeers: Set<String> = []
    /// Assistant items already spoken, by id.
    private var startedAnswers: Set<String> = []
    /// How the agent last started (the `session_started` status item's text: startup, resume,
    /// clear…), for the next `agentSessionStarted`.
    private var startSource: String?
    /// The permission prompt this app answered and the engine has not cleared yet: its
    /// `permissionResponded` already went out from `ActionDispatcher`.
    private var locallyAnsweredPermission: String?
    /// Outcomes of permission prompts as the engine's chat items tell them, by tool use id.
    private var permissionOutcomes: [String: ChatPermissionOutcome] = [:]

    init(appSessionId: UUID) {
        self.appSessionId = appSessionId
    }

    // MARK: Inputs from the app

    /// A prompt this app sent with `session.send`: its chat item is not shown again, and its
    /// delivery acknowledges `appMessageId`.
    mutating func noteSent(engineMessageId: String, appMessageId: String) {
        sentMessages[engineMessageId.lowercased()] = appMessageId
    }

    /// The app answered the permission `requestId` (`permission.answer` or the last part of a
    /// question): when the engine clears it, no second `permissionResponded` goes out.
    mutating func noteAnsweredLocally(_ requestId: String) {
        locallyAnsweredPermission = requestId
    }

    /// Whether the prompt the engine still shows pending is one this app already answered.
    var isPendingPermissionAnsweredLocally: Bool {
        guard let answered = locallyAnsweredPermission else { return false }
        return answered == session?.pendingPermission?.requestID
    }

    /// The app's answer to `requestId` did not reach the engine: while the engine still shows that prompt it is
    /// open again, and its later resolution is the engine's to tell. The answer to another prompt stands.
    mutating func forgetLocalAnswer(to requestId: String) -> PermissionInfo? {
        if locallyAnsweredPermission == requestId { locallyAnsweredPermission = nil }
        guard session?.status == .running, let pending = session?.pendingPermission,
              pending.requestID == requestId else { return nil }
        return Self.permissionInfo(pending)
    }

    // MARK: Session

    /// The events for the session's new state.
    mutating func apply(session new: KoeWire.Session) -> [AppEvent] {
        let old = session
        if let old, new.rev <= old.rev { return [] }
        session = new
        var types: [AppEventType] = []

        let wasRunning = old?.status == .running
        let isRunning = new.status == .running
        let oldActivity: SessionActivity = wasRunning ? (old?.activity ?? .idle) : .idle
        let newActivity: SessionActivity = isRunning ? new.activity : .idle

        if isRunning, let agentId = new.agentSessionID,
           !wasRunning || old?.agentSessionID != agentId {
            types.append(.agentSessionStarted(info: AgentStartInfo(agentSessionId: agentId, source: startSource,
                                                                   model: new.model)))
            startSource = nil
        }

        // A permission that is no longer pending is resolved before the turn moves on.
        let oldKey = wasRunning ? old?.pendingPermission?.requestID : nil
        let newKey = isRunning ? new.pendingPermission?.requestID : nil
        if let oldKey, oldKey != newKey {
            if locallyAnsweredPermission == oldKey {
                locallyAnsweredPermission = nil
            } else {
                let outcome = permissionOutcomes[oldKey]
                types.append(.permissionResponded(requestId: oldKey, granted: outcome != .denied, always: outcome == .allowedAlways))
            }
        }

        // Whose turn it is, before the turn's own events: the chat shows «thinking» or the
        // background line by it. Followed on every change, also in the middle of a turn.
        let wasBackground = old.map(Self.isBackgroundTurn) ?? false
        let isBackground = Self.isBackgroundTurn(new)
        if wasBackground != isBackground { types.append(.turnOriginChanged(background: isBackground)) }

        let wasBusy = Self.isBusy(oldActivity)
        let isBusy = Self.isBusy(newActivity)
        if !wasBusy && isBusy {
            if new.turnOrigin == .background { types.append(.backgroundTurnStarted) }
            types.append(.processingStarted)
        }
        if oldActivity != .compacting && newActivity == .compacting { types.append(.compactingStarted) }
        if oldActivity == .compacting && newActivity != .compacting { types.append(.compactingFinished) }

        if let newKey, newKey != oldKey, let pending = new.pendingPermission {
            types.append(.permissionRequested(permission: Self.permissionInfo(pending)))
        } else if let newKey, newKey == oldKey, locallyAnsweredPermission != newKey,
                  let pending = new.pendingPermission,
                  let previous = old?.pendingPermission, Self.routing(of: previous) != Self.routing(of: pending) {
            // The same request, handed on by Koe or with Koe's note: no new request, but the
            // notifier and the card follow its route.
            types.append(.permissionRouteChanged(permission: Self.permissionInfo(pending),
                                                 wasHeldForKoe: previous.route == .koe))
        }

        let wasTrust = oldActivity == .waitingFolderTrust
        let isTrust = newActivity == .waitingFolderTrust
        if !wasTrust && isTrust { types.append(.folderTrustPending(isPending: true)) }
        if wasTrust && !isTrust { types.append(.folderTrustPending(isPending: false)) }

        if wasBusy && !isBusy { types.append(.processingFinished) }

        if wasRunning && !isRunning && new.status == .stopped {
            types.append(.agentSessionEnded(reason: nil))
        }
        return types.map { AppEvent(sessionId: appSessionId, type: $0) }
    }

    /// The session as a fresh `session.list` gives it (after the engine restarted, or a gap in
    /// the events): applied whatever its `rev`, since a restarted engine numbers revisions again.
    /// Only what differs from the last state applied gives events.
    mutating func reload(session new: KoeWire.Session) -> [AppEvent] {
        if var old = session {
            old.rev = new.rev &- 1
            session = old
        }
        return apply(session: new)
    }

    /// Whether the session's turn in course is the engine's own: it works or compacts with
    /// `turn_origin: background`. A turn that waits for the user is not.
    static func isBackgroundTurn(_ session: KoeWire.Session) -> Bool {
        guard session.status == .running, session.turnOrigin == .background else { return false }
        return session.activity == .working || session.activity == .compacting
    }

    /// Every activity but idle keeps the app's session out of «ready»: a dialog or the folder
    /// trust prompt in the terminal waits for the user, it is not a finished turn.
    private static func isBusy(_ activity: SessionActivity) -> Bool {
        activity != .idle
    }

    /// What the engine says about who has the request: its route, when it was set, and Koe's note.
    private static func routing(of pending: PendingPermission) -> [String?] {
        [pending.route?.rawValue, pending.routedAt.map(String.init), pending.koeNote]
    }

    private static func permissionDetail(_ message: TextType) -> PermissionInfo.Detail? {
        switch message.code {
        case "permission_run":
            guard case .string(let raw)? = message.args?["command"] else { return nil }
            let command = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            return command.isEmpty ? nil : .command(command)
        case "permission_edit", "permission_write":
            guard case .string(let raw)? = message.args?["file"] else { return nil }
            let name = raw.trimmingCharacters(in: .whitespacesAndNewlines)
                .split(whereSeparator: { $0 == "/" || $0 == "\\" }).last
            return name.map { .file(String($0)) }
        default: return nil
        }
    }

    static func permissionInfo(_ pending: PendingPermission) -> PermissionInfo {
        PermissionInfo(requestId: pending.requestID, tool: pending.tool, toolUseId: pending.toolUseID,
                       message: EngineText.display(pending.message), detail: permissionDetail(pending.message),
                       askUserQuestion: pending.question.map(askUserQuestion),
                       allowAlways: pending.allowAlways,
                       route: pending.route?.rawValue, routedAt: pending.routedAt,
                       koeNote: pending.koeNote,
                       options: permissionChoices(pending.options))
    }

    /// A request's options as the card keeps them, in their order; nil when it lists none (a
    /// question).
    static func permissionChoices(_ options: [PermissionOption]?) -> [PermissionChoice]? {
        guard let options, !options.isEmpty else { return nil }
        return options.map {
            PermissionChoice(optionId: $0.optionID, kind: PermissionChoice.Kind(rawValue: $0.kind.rawValue), name: $0.name)
        }
    }

    static func askUserQuestion(_ question: Question) -> AskUserQuestionData {
        AskUserQuestionData(
            questions: question.questions.map { item in
                AskUserQuestionItem(question: item.question, header: item.header,
                                    options: item.options.map { AskUserQuestionOption(label: $0.label, description: $0.description) })
            },
            currentIndex: Int(question.currentIndex),
            answers: question.answers.map { Int($0) })
    }

    // MARK: Chat

    /// Whether this item, at this revision or a later one, was already applied: a page of
    /// `chat.history` repeats what the live events brought.
    func hasApplied(_ item: ChatItem) -> Bool {
        appliedRev(ofChatItem: item.id).map { item.rev <= $0 } ?? false
    }

    /// The revision of the item last applied; nil for an item never seen.
    func appliedRev(ofChatItem id: String) -> Int64? {
        chatRevs[id]
    }

    /// The id the chat shows a prompt's row under: the app's own for one this app sent (the
    /// Mac's differs from the engine's `message_id`), the item's otherwise.
    func chatRowId(ofPrompt itemId: String) -> String {
        sentMessages[itemId.lowercased()] ?? itemId
    }

    /// The engine restarted and numbers its revisions again: the history that replaces the chat
    /// applies whatever its revisions. What already went out (answers, tool calls) stays known.
    mutating func forgetChatRevisions() {
        chatRevs = [:]
    }

    /// The events for a new or changed chat item of this session.
    mutating func apply(chatItem item: ChatItem) -> [AppEvent] {
        if let rev = chatRevs[item.id], item.rev <= rev { return [] }
        chatRevs[item.id] = item.rev
        var types: [AppEventType] = []

        switch item.kind {
        case .user:
            guard let user = item.user else { break }
            let engineId = item.id.lowercased()
            let messageId = sentMessages[engineId] ?? item.id
            // Another client's prompt, or one typed in the terminal: shown once.
            if sentMessages[engineId] == nil, shownForeignMessages.insert(engineId).inserted {
                // A notice an old conversation holds as a prompt: shown, and heard, as its message.
                if let injected = Self.injectedPeer(ofPrompt: user.text, id: messageId) {
                    types.append(.peerMessage(message: injected))
                } else {
                    types.append(.userMessage(text: user.text, messageId: messageId,
                                              source: user.deviceName == nil ? .macos : .ios, isVoice: user.voice))
                }
            }
            // The newest revision says it: a discarded prompt shows cancelled, and one the engine
            // changes again shows what it says now. An unknown value is a sent prompt.
            if deliveries[engineId] != user.delivery {
                deliveries[engineId] = user.delivery
                switch user.delivery {
                case .delivered: types.append(.userMessageAck(messageId: messageId, status: .processing))
                case .discarded: types.append(.userMessageAck(messageId: messageId, status: .discarded))
                case .unknown: types.append(.userMessageAck(messageId: messageId, status: .received))
                case .received: break
                }
            }

        case .assistant:
            // One item per message of the agent; a later revision is not a new answer.
            if let text = item.assistant?.text, startedAnswers.insert(item.id).inserted,
               !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                types.append(.agentResponse(text: text, itemId: item.id))
            }

        case .tool:
            guard let tool = item.tool, let info = Self.toolInfo(of: item) else { break }
            switch tool.state {
            case .running:
                // A later revision of a running call (an ACP agent sends its diff, locations or
                // kind after the start) changes its row in place.
                if startedTools.insert(item.id).inserted {
                    types.append(.toolStarted(tool: info))
                } else if !finishedTools.contains(item.id) {
                    types.append(.toolChanged(tool: info))
                }
            case .succeeded, .failed, .denied:
                startedTools.insert(item.id)
                // A later denial of the same call may bring its reason, or another one: the row
                // is finished again with it.
                let reasonChanged = info.denialReason != nil && denialReasons[item.id] != info.denialReason
                if let reason = info.denialReason { denialReasons[item.id] = reason }
                if finishedTools.insert(item.id).inserted || reasonChanged {
                    types.append(.toolFinished(tool: info, success: tool.state == .succeeded))
                }
            case .unknown:
                break
            }

        case .subagent:
            guard let activity = Self.subagentActivity(of: item) else { break }
            types.append(.subagentActivity(activity: activity))

        case .permission:
            if let permission = item.permission, let outcome = permission.outcome {
                permissionOutcomes[permission.requestID] = outcome
            }
            if let thread = Self.threadItem(of: item) { types.append(.chatThreadItem(item: thread)) }

        case .status:
            guard let status = item.status else { break }
            switch status.code {
            case .cancelled:
                types.append(.userCancelled)
            case .sessionStarted:
                startSource = status.text
            case .commandUnsupported:
                // Shown as an answer of the agent: it is what came of the command.
                if let text = status.message.map(EngineText.display), !text.isEmpty {
                    types.append(.agentResponse(text: text, itemId: item.id))
                }
            case .voiceEnded:
                // A line of the chat, never read aloud: its device already heard the tone.
                if let text = status.message.map(EngineText.display), !text.isEmpty {
                    types.append(.statusLine(text: text, id: item.id))
                }
            default:
                break
            }

        case .error:
            if let notice = Self.terminalNotice(item) {
                if shownPeers.insert(item.id).inserted { types.append(.peerMessage(message: notice)) }
                break
            }
            // As a failed turn of the app's session (StopFailure): the error is the answer.
            if let message = item.error?.message {
                let text = EngineText.display(message)
                if !text.isEmpty { types.append(.agentResponse(text: text, itemId: item.id)) }
            }

        case .peer:
            // Once per item: a later revision is not a new message.
            if let peer = Self.peerInfo(of: item), shownPeers.insert(item.id).inserted {
                types.append(.peerMessage(message: peer))
            }

        // Rows of the work thread, never spoken: a thought is not an answer.
        case .files, .plan, .thought:
            if let thread = Self.threadItem(of: item) { types.append(.chatThreadItem(item: thread)) }

        case .unknown:
            break
        }
        return types.map { AppEvent(sessionId: appSessionId, type: $0) }
    }

    // MARK: Chat items as the app's models (live and in the history)

    static func terminalNotice(_ item: ChatItem) -> PeerMessageInfo? {
        guard let message = item.error?.message, message.code == "agent_terminal_unavailable" else { return nil }
        return PeerMessageInfo(id: item.id, peerName: L10n.appName, isOutgoing: false,
                               text: EngineText.display(message), isSubagent: false, isKoe: false)
    }

    /// The message of a `peer` item. Who sent it comes from its `peer_kind`, never from its
    /// text: an internal message of the engine (`app`) is KoeCode's, not the user's.
    static func peerInfo(of item: ChatItem) -> PeerMessageInfo? {
        guard let peer = item.peer else { return nil }
        return PeerMessageInfo(id: peer.messageID.isEmpty ? item.id : peer.messageID,
                               peerName: peerName(peer.peerKind, sessionName: peer.sessionName),
                               isOutgoing: peer.outgoing, text: peer.text,
                               isSubagent: peer.peerKind == .subagent,
                               isKoe: peer.peerKind == .koe)
    }

    /// The name a peer message shows: nil for a session the agent did not name, and for a kind
    /// this app does not know, which reads as another session's.
    static func peerName(_ kind: ChatPeerKind, sessionName: String?) -> String? {
        switch kind {
        case .app: return L10n.appName
        case .koe: return L10n.orchestratorSessionName
        case .backgroundTask: return L10n.peerMessageBackgroundTask
        case .subagent: return L10n.peerMessageSubagent
        case .session, .unknown:
            let name = sessionName?.trimmingCharacters(in: .whitespacesAndNewlines)
            return name?.isEmpty == false ? name : nil
        }
    }

    /// A prompt that an engine once typed into the agent (a `[KoeCode]` notice, a delegated
    /// message, a task notification), recognised by its text: only conversations from before
    /// the engine delivered them as `peer` items hold these. nil for the user's own prompts.
    static func injectedPeer(ofPrompt text: String, id: String) -> PeerMessageInfo? {
        guard let injected = CrossSessionMessage.injectedPrompt(text) else { return nil }
        return PeerMessageInfo(id: id, peerName: injected.peerName, isOutgoing: false, text: injected.body)
    }

    /// The tool call of a `tool` item, under the id its chat row has. Any `approval`, also one
    /// this app does not know, means the engine approved the call without a card.
    static func toolInfo(of item: ChatItem) -> ToolInfo? {
        guard let tool = item.tool else { return nil }
        return ToolInfo(name: tool.name, input: tool.input.flatMap { String(data: KoeJSON.write(.map($0)), encoding: .utf8) },
                        toolUseId: tool.toolUseID.isEmpty ? item.id : tool.toolUseID,
                        diffData: tool.diff.map(diffData(of:)),
                        agentId: tool.agentID, autoApproved: tool.approval != nil,
                        denialReason: denialReason(of: tool), startedAt: Date(timeIntervalSince1970: Double(item.ts) / 1000),
                        thread: toolThread(of: tool), clippedItem: tool.inputTruncated == true ? item.id : nil)
    }

    /// What the work thread knows of a call besides its diff: nil when the item brings none of
    /// it (an old history), so its row is the plain one.
    static func toolThread(of tool: ChatTool) -> ToolThreadData? {
        guard tool.kind != nil || tool.locations?.isEmpty == false || tool.output != nil || tool.durationMs != nil
        else { return nil }
        return ToolThreadData(
            kind: tool.kind.map(threadKind(_:)),
            locations: (tool.locations ?? []).map { ThreadLocation(path: $0.path, line: $0.line.map { Int($0) }) },
            output: tool.output.map {
                ThreadToolOutput(text: $0.text, truncated: $0.truncated, exitCode: $0.exitCode.map { Int($0) },
                                 signal: $0.signal)
            },
            durationMs: tool.durationMs.map { Int($0) },
            subject: tool.kind.flatMap { subject(of: tool.input, kind: threadKind($0)) })
    }

    /// The input's field that says what a call of that kind works on (`ToolThreadData.subject`):
    /// a string, or a command given as its words.
    static func subject(of input: [String: KoeValue]?, kind: ThreadToolKind) -> String? {
        let fields: [String] = switch kind {
        case .execute: ["command", "cmd"]
        case .search: ["pattern", "query"]
        case .fetch: ["query", "url"]
        default: []
        }
        for field in fields {
            switch input?[field] {
            case .string(let text)? where !text.isEmpty:
                return text
            case .array(let words)?:
                let parts = words.compactMap { word -> String? in
                    if case .string(let part) = word { return part }
                    return nil
                }
                if !parts.isEmpty, parts.count == words.count { return parts.joined(separator: " ") }
            default:
                continue
            }
        }
        return nil
    }

    /// A kind this app does not know is drawn as `other`, as KoeWire asks.
    static func threadKind(_ kind: ChatToolKind) -> ThreadToolKind {
        switch kind {
        case .read: return .read
        case .edit: return .edit
        case .delete: return .delete
        case .move: return .move
        case .search: return .search
        case .execute: return .execute
        case .think: return .think
        case .fetch: return .fetch
        case .switchMode: return .switchMode
        case .other, .unknown: return .other
        }
    }

    /// The row's data of a `thought`, `plan`, `files` or `permission` item; nil for any other
    /// kind, and for one without its payload.
    static func threadItem(of item: ChatItem) -> ChatThreadItem? {
        let payload: ChatThreadPayload
        switch item.kind {
        case .thought:
            guard let thought = item.thought else { return nil }
            payload = .thought(ThreadThought(text: thought.text, durationMs: thought.durationMs.map { Int($0) }))
        case .plan:
            guard let plan = item.plan else { return nil }
            payload = .plan(plan.entries.map { entry in
                let status: ThreadPlanEntry.Status = switch entry.status {
                case .pending: .pending
                case .inProgress: .inProgress
                case .completed: .completed
                case .unknown(let raw): .other(raw)
                }
                return ThreadPlanEntry(content: entry.content, status: status, priority: entry.priority?.rawValue)
            })
        case .files:
            guard let files = item.files else { return nil }
            payload = .files(files.files.map {
                ThreadFileChange(path: $0.path, status: $0.status, additions: Int($0.additions),
                                 deletions: Int($0.deletions))
            })
        case .permission:
            guard let permission = item.permission else { return nil }
            let outcome: ThreadPermission.Outcome? = permission.outcome.map { outcome in
                switch outcome {
                case .allowed: .allowed
                case .allowedAlways: .allowedAlways
                case .denied: .denied
                case .closed: .closed
                case .unknown(let raw): .other(raw)
                }
            }
            payload = .permission(ThreadPermission(
                requestId: permission.requestID, tool: permission.tool, toolUseId: permission.toolUseID.flatMap { $0.isEmpty ? nil : $0 },
                message: EngineText.display(permission.message), options: permissionChoices(permission.options),
                outcome: outcome, optionId: permission.optionID))
        default:
            return nil
        }
        return ChatThreadItem(id: item.id, timestamp: Date(timeIntervalSince1970: Double(item.ts) / 1000),
                              payload: payload)
    }

    /// The engine's diff of an edit as the chat's `DiffView` draws it. Each line carries its
    /// unified prefix (` `, `-`, `+`); a marker such as «\ No newline at end of file» is not a
    /// line of either file and is left out.
    static func diffData(of diff: Diff) -> AgentDiffData {
        AgentDiffData(filePath: diff.filePath, isNewFile: diff.isNewFile, hunks: diff.hunks.map { hunk in
            AgentDiffHunk(oldStart: Int(hunk.oldStart), oldLines: Int(hunk.oldLines),
                          newStart: Int(hunk.newStart), newLines: Int(hunk.newLines),
                          lines: hunk.lines.compactMap(diffLine(_:)))
        }, truncated: diff.truncated == true)
    }

    private static func diffLine(_ line: String) -> AgentDiffLine? {
        guard let prefix = line.first else { return AgentDiffLine(type: .context, content: "") }
        let content = String(line.dropFirst())
        switch prefix {
        case "+": return AgentDiffLine(type: .addition, content: content)
        case "-": return AgentDiffLine(type: .deletion, content: content)
        case " ": return AgentDiffLine(type: .context, content: content)
        case "\\": return nil
        // Not a unified line: shown whole, as context, rather than lost.
        default: return AgentDiffLine(type: .context, content: line)
        }
    }

    /// The reason the agent's automatic mode gave for denying the call, as the engine kept it:
    /// only for a denied call, and nil when blank, so such a row shows as a plain failed one.
    static func denialReason(of tool: ChatTool) -> String? {
        guard tool.state == .denied,
              let reason = tool.denialReason?.trimmingCharacters(in: .whitespacesAndNewlines),
              !reason.isEmpty else { return nil }
        return reason
    }

    /// The card of a `subagent` item, for the row of the call that started it.
    static func subagentActivity(of item: ChatItem) -> SubagentActivity? {
        guard let sub = item.subagent else { return nil }
        return SubagentActivity(agentId: sub.agentID, toolUseId: sub.toolUseID, type: sub.subagentType,
                                description: sub.description, currentTool: sub.currentTool,
                                toolCount: Int(sub.toolCount), isRunning: sub.running)
    }
}
