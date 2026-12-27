// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// A session's chat as the iPhone shows it live (each `chat.upsert`
/// through `HostSessionFeed`, the translator, `ActionDispatcher` and `ChatEventHandler`) and
/// as it shows it after reloading its history (`HostSessionFeed.messages(for:)` on the newest
/// revision of each item, which is what `chat.history` returns) are the same rows.
@MainActor
final class ChatHistoryParityTests: XCTestCase {
    private let appId = UUID()
    private var engineId: String { EngineID.wire(appId) }

    private func item(_ id: String, rev: Int64 = 1, ts: Int64, kind: ChatItemKind, user: ChatUser? = nil,
                      assistant: ChatAssistant? = nil, tool: ChatTool? = nil, subagent: ChatSubagent? = nil,
                      peer: ChatPeer? = nil, permission: ChatPermission? = nil, files: ChatFiles? = nil,
                      status: ChatStatus? = nil, error: ChatError? = nil, plan: ChatPlan? = nil,
                      thought: ChatThought? = nil) -> ChatItem {
        ChatItem(id: id, sessionID: engineId, rev: rev, ts: ts, kind: kind, user: user, assistant: assistant,
                 tool: tool, subagent: subagent, peer: peer, permission: permission, files: files, status: status,
                 error: error, plan: plan, thought: thought)
    }

    private func session(rev: Int64, status: SessionStatus, activity: SessionActivity = .idle) -> KoeWire.Session {
        // No model: a history item does not say which model the agent started with, so the
        // start line of a reloaded chat has none (the live one adds the session's).
        KoeWire.Session(id: engineId, rev: rev, name: "S", kind: .agent, path: "~/p", fullPath: "/tmp/p",
                          sortOrder: 0, isOrchestrator: false, agentSessionID: status == .running ? "agent-1" : nil,
                          status: status, activity: activity, turnOrigin: nil,
                          activeSubagentIDs: [], pendingPermission: nil, holdingPeerMessage: false)
    }

    /// A turn with a prompt from another device, an answer, a tool, a subagent and its own
    /// call, a `SendMessage`, a message from another session, a failed tool, an error and the
    /// status lines, in the order its `chat.upsert`s arrive (later revisions included).
    private func fixture() -> [ChatItem] {
        let bash = ChatTool(toolUseID: "tu-bash", name: "Bash", input: ["command": .string("ls -la")], state: .running)
        let agent = ChatTool(toolUseID: "tu-agent", name: "Agent",
                             input: ["description": .string("Buscar"), "subagent_type": .string("Explore"),
                                     "prompt": .string("busca")], state: .running)
        let subRead = ChatTool(toolUseID: "tu-sub-read", name: "Read", agentID: "sub-1",
                               input: ["file_path": .string("/tmp/p/a.swift")], state: .running)
        let send = ChatTool(toolUseID: "tu-send", name: CrossSessionMessage.sendMessageToolName,
                            input: ["to": .string("@otra"), "message": .string("¿Has terminado?")], state: .running)
        let edit = ChatTool(toolUseID: "tu-edit", name: "Edit",
                            input: ["file_path": .string("/tmp/p/b.swift"), "old_string": .string("a"),
                                    "new_string": .string("b")], state: .running)
        func finished(_ tool: ChatTool, _ state: ChatToolState) -> ChatTool {
            var tool = tool
            tool.state = state
            return tool
        }
        let unknownCode = TextType(code: "not_a_known_code_for_tests", text: "Algo falló")
        return [
            item("st-start", ts: 1, kind: .status, status: ChatStatus(code: .sessionStarted, text: "startup")),
            item("u1", ts: 2, kind: .user, user: ChatUser(text: "hola", voice: false, delivery: .received, deviceName: "iPad")),
            item("u1", rev: 2, ts: 2, kind: .user, user: ChatUser(text: "hola", voice: false, delivery: .delivered, deviceName: "iPad")),
            item("a1", ts: 3, kind: .assistant, assistant: ChatAssistant(text: "Voy a mirar")),
            item("tu-bash", ts: 4, kind: .tool, tool: bash),
            item("tu-bash", rev: 2, ts: 4, kind: .tool, tool: finished(bash, .succeeded)),
            item("tu-agent", ts: 5, kind: .tool, tool: agent),
            item("sub-1", ts: 6, kind: .subagent, subagent: ChatSubagent(
                agentID: "sub-1", toolUseID: "tu-agent", subagentType: "Explore", description: "Buscar",
                currentTool: "Read", toolCount: 1, running: true)),
            item("tu-sub-read", ts: 7, kind: .tool, tool: subRead),
            item("tu-sub-read", rev: 2, ts: 7, kind: .tool, tool: finished(subRead, .succeeded)),
            item("sub-1", rev: 2, ts: 6, kind: .subagent, subagent: ChatSubagent(
                agentID: "sub-1", toolUseID: "tu-agent", subagentType: "Explore", description: "Buscar",
                toolCount: 1, running: false)),
            item("tu-agent", rev: 2, ts: 5, kind: .tool, tool: finished(agent, .succeeded)),
            item("tu-send", ts: 8, kind: .tool, tool: send),
            item("tu-send", rev: 2, ts: 8, kind: .tool, tool: finished(send, .succeeded)),
            item("p1", ts: 9, kind: .peer, peer: ChatPeer(messageID: "p1", text: "Sí, listo", outgoing: false,
                                                           peerKind: .session, sessionName: "otra")),
            item("p-app", ts: 9, kind: .peer, peer: ChatPeer(messageID: "p-app", text: "Plan A\n- bloqueado\n\nPlan B\n- terminado",
                                                              outgoing: false, peerKind: .app)),
            item("p-koe", ts: 9, kind: .peer, peer: ChatPeer(messageID: "p-koe", text: "Revisa los tests",
                                                              outgoing: false, peerKind: .koe)),
            item("p-task", ts: 9, kind: .peer, peer: ChatPeer(messageID: "p-task", text: "La compilación terminó",
                                                               outgoing: false, peerKind: .backgroundTask)),
            // A notice an old history holds as a prompt: recognised by its text, live and in the history.
            item("u-old", ts: 9, kind: .user, user: ChatUser(text: "[KoeCode] Una sesión terminó", voice: false,
                                                             delivery: .delivered)),
            item("tu-edit", ts: 10, kind: .tool, tool: edit),
            item("tu-edit", rev: 2, ts: 10, kind: .tool, tool: finished(edit, .failed)),
            item("e1", ts: 11, kind: .error, error: ChatError(message: unknownCode)),
            item("st-cancel", ts: 12, kind: .status, status: ChatStatus(code: .cancelled)),
            item("st-clear", ts: 13, kind: .status, status: ChatStatus(code: .contextCleared)),
            item("a2", ts: 14, kind: .assistant, assistant: ChatAssistant(text: "Hecho")),
        ]
    }

    /// What the chat shows of a message (its id aside: a live answer gets an id of its own).
    private struct Row: Equatable, CustomStringConvertible {
        let type: KoeCode.MessageType
        let text: String
        let isComplete: Bool
        let subagent: SubagentActivity?
        let diffData: AgentDiffData?
        let toolThread: ToolThreadData?
        let threadItem: ChatThreadPayload?

        init(_ message: ChatMessage) {
            type = message.type
            text = message.text
            isComplete = message.isComplete
            subagent = message.subagent
            diffData = message.diffData
            toolThread = message.toolThread
            threadItem = message.threadItem
        }

        var description: String {
            "\(type) «\(text)»\(isComplete ? "" : " …")\(subagent.map { " [\($0.type)]" } ?? "")"
                + (toolThread.map { " \($0)" } ?? "") + (threadItem.map { " \($0)" } ?? "")
        }
    }

    private func rows(_ messages: [ChatMessage]) -> [Row] {
        messages.filter { $0.type != .thinking }.map(Row.init)
    }

    /// The chat the phone shows after the live `chat.upsert`s of `items`.
    private func liveMessages(_ items: [ChatItem], shown: [ChatMessage] = []) -> [ChatMessage] {
        let state = AppState()
        state.upsertSession(SessionSnapshot(id: appId))
        for message in shown { state.appendMessage(message, for: appId) }
        state.activeSessionId = appId
        let dispatcher = ActionDispatcher(state: state)
        let chat = ChatEventHandler(appState: state)
        let tts = MockTTSService()
        dispatcher.chatEventHandler = chat
        dispatcher.ttsService = tts
        dispatcher.voiceFSMAdapter?.speechOverride = tts
        // Never connected: nothing loads, so the items go straight to the live path.
        let feed = HostSessionFeed(client: EngineClient(configuration: FakeEngine().configuration()))
        feed.appState = state
        feed.dispatcher = dispatcher
        feed.apply(sessions: [session(rev: 1, status: .stopped)])
        feed.show(appId)

        for (index, item) in items.enumerated() {
            feed.received(item)
            // The agent starts once its start item is in: the session's start line.
            if index == 0 { feed.apply(sessions: [session(rev: 2, status: .running, activity: .working)]) }
        }
        feed.apply(sessions: [session(rev: 3, status: .running)])
        withExtendedLifetime((chat, tts)) {}
        return state.messages(for: appId)
    }

    /// `chat.history`: the newest revision of each item, in the order they first appeared.
    private func historyPage(_ items: [ChatItem]) -> [ChatItem] {
        var order: [String] = []
        var newest: [String: ChatItem] = [:]
        for item in items {
            if newest[item.id] == nil { order.append(item.id) }
            if (newest[item.id]?.rev ?? .min) < item.rev { newest[item.id] = item }
        }
        return order.compactMap { newest[$0] }
    }

    func testDelayedLaunchLinkReplacesTheProvisionalCard() {
        var items = fixture()
        if let i = items.firstIndex(where: { $0.kind == .subagent }) {
            items[i].subagent?.toolUseID = ""
        }
        let live = liveMessages(items)
        XCTAssertEqual(live.filter { $0.subagent != nil }.map(\.id), ["tu-agent"])
        XCTAssertEqual(rows(live), rows(HostSessionFeed.messages(for: historyPage(items))))
        let card = items.last { $0.kind == .subagent }!
        XCTAssertEqual(HostSessionFeed.messages(for: [card]).first?.subagent?.agentId, "sub-1")
        XCTAssertEqual(L10n.subagentTypeLabel("unknown"), L10n.chatPeerSubagent)
    }

    func testIndependentSubagentCardSurvivesItsLaunchAndUpdatesInPlace() {
        let items = fixture().map { original in
            var item = original
            item.subagent?.toolUseID = ""
            return item
        }
        let live = liveMessages(items)
        let cards = live.compactMap(\.subagent)
        XCTAssertEqual(cards.map(\.agentId), ["sub-1"])
        XCTAssertEqual(cards.first?.isRunning, false)
        XCTAssertFalse(live.contains { $0.type.toolName == "Read" })
        XCTAssertEqual(rows(live), rows(HostSessionFeed.messages(for: historyPage(items))))
    }

    func testTheReloadedHistoryShowsWhatTheLiveChatShowed() {
        let items = fixture()
        let live = rows(liveMessages(items))
        let history = rows(HostSessionFeed.messages(for: historyPage(items)))

        XCTAssertEqual(history, live, "live:\n\(live.map(\.description).joined(separator: "\n"))\n"
                       + "history:\n\(history.map(\.description).joined(separator: "\n"))")
        // What the fixture is there for, so an empty or partial chat does not pass.
        XCTAssertEqual(live.count, 16, "\(live)")
        XCTAssertFalse(live.contains { $0.type == .user && $0.text.contains("KoeCode") }, "no notice is the user's")
        XCTAssertTrue(live.contains { $0.type == .info && $0.text == L10n.sessionStarted })
        XCTAssertTrue(live.contains { $0.type == .info && $0.text == L10n.chatStatusCancelled })
        XCTAssertTrue(live.contains { $0.type == .info && $0.text == L10n.chatStatusContextCleared })
        XCTAssertTrue(live.contains { $0.type == .tool(name: "Edit", success: false) })
        XCTAssertTrue(live.contains { $0.type == .assistant && $0.text == "Algo falló" })
        XCTAssertFalse(live.contains { $0.type.toolName == "Read" }, "a subagent's call is not a row")
        let agentRow = live.first { $0.type.toolName == "Agent" }
        XCTAssertEqual(agentRow?.subagent?.isRunning, false, "the subagent's card on its call")
    }

    /// A prompt the agent dropped on a cancel stays, marked cancelled, live and in the history;
    /// the cancel line shows once and a late answer after it.
    func testADiscardedPromptStaysCancelledLiveAndInTheHistory() {
        func prompt(_ id: String, rev: Int64, _ delivery: ChatUserDelivery, device: String? = nil) -> ChatItem {
            item(id, rev: rev, ts: 2, kind: .user,
                 user: ChatUser(text: id, voice: false, delivery: delivery, deviceName: device))
        }
        let items = [
            item("st-start", ts: 1, kind: .status, status: ChatStatus(code: .sessionStarted, text: "startup")),
            prompt("mine", rev: 1, .received),
            prompt("theirs", rev: 1, .received, device: "iPad"),
            prompt("mine", rev: 2, .discarded),
            prompt("theirs", rev: 2, .discarded, device: "iPad"),
            item("st-cancel", ts: 3, kind: .status, status: ChatStatus(code: .cancelled)),
            item("a-late", ts: 4, kind: .assistant, assistant: ChatAssistant(text: "Tarde")),
        ]
        // This app's prompt is already in the chat, still sending, under its item's id.
        let live = liveMessages(items, shown: [ChatMessage(id: "mine", text: "mine", type: .user, status: .sending)])
            .filter { $0.type != .thinking }
        XCTAssertEqual(live.filter { $0.type == .user }.map(\.id), ["mine", "theirs"])
        XCTAssertEqual(live.filter { $0.type == .user }.map(\.status), [.cancelled, .cancelled])
        XCTAssertEqual(live.filter { $0.type == .info && $0.text == L10n.chatStatusCancelled }.count, 1)
        XCTAssertEqual(live.suffix(2).map(\.text), [L10n.chatStatusCancelled, "Tarde"])

        let history = HostSessionFeed.messages(for: historyPage(items))
        XCTAssertEqual(history.filter { $0.type == .user }.map(\.status), [.cancelled, .cancelled])
        // The start line aside: this app's prompt was in the chat before the agent started.
        let started = { (row: Row) in row.text != L10n.sessionStarted }
        XCTAssertEqual(rows(history).filter(started), rows(live).filter(started))
        XCTAssertEqual(HostSessionFeed.status(of: .unknown("later")), .sent)
    }

    /// A `SendMessage` call is the message it sends, live and in the history.
    func testASendMessageIsAMessageToTheOtherSessionInTheHistory() {
        let items = fixture()
        let expected = Row(ChatMessage(text: "¿Has terminado?", type: .peer(name: "otra", outgoing: true)))
        XCTAssertEqual(rows(liveMessages(items)).filter { $0.type.isPeer && $0.text == expected.text }, [expected])
        let history = HostSessionFeed.messages(for: historyPage(items))
        XCTAssertEqual(rows(history).filter { $0.type.isPeer && $0.text == expected.text }, [expected])
        XCTAssertEqual(history.first { $0.type.isPeer && $0.text == expected.text }?.id, "tu-send",
                       "under the call's id, as live")
        XCTAssertFalse(history.contains { $0.type.toolName == CrossSessionMessage.sendMessageToolName })
    }

    /// Calls the engine approved on its own carry the mark live and in the history, the answered
    /// permission has no row outside the work thread, and a call without `approval`
    /// carries none.
    func testAutoApprovedCallsAreMarkedLiveAndInTheHistory() {
        func call(_ id: String, ts: Int64, _ approval: ToolApproval?) -> [ChatItem] {
            var tool = ChatTool(toolUseID: id, name: "Bash", input: ["command": .string("ls \(id)")], state: .running,
                                approval: approval)
            let start = item(id, ts: ts, kind: .tool, tool: tool)
            tool.state = .succeeded
            return [start, item(id, rev: 2, ts: ts, kind: .tool, tool: tool)]
        }
        let text = TextType(code: "not_a_known_code_for_tests", text: "Allow Bash: rm x")
        let answered = ChatItem(id: "perm-asked", sessionID: engineId, rev: 1, ts: 5, kind: .permission,
                                permission: ChatPermission(requestID: "r-asked", tool: "Bash", message: text, toolUseID: "asked",
                                                           outcome: .allowed))
        let items = [item("st-start", ts: 1, kind: .status, status: ChatStatus(code: .sessionStarted, text: "startup"))]
            + call("auto1", ts: 2, .auto) + call("auto2", ts: 3, .always) + call("auto3", ts: 4, .auto)
            + [answered] + call("asked", ts: 6, nil)

        let live = liveMessages(items)
        let history = HostSessionFeed.messages(for: historyPage(items))
        for messages in [live, history] {
            let tools = messages.filter { $0.type.toolName != nil }
            XCTAssertEqual(tools.filter(\.autoApproved).map(\.id), ["auto1", "auto2", "auto3"])
            XCTAssertEqual(tools.filter { !$0.autoApproved }.map(\.id), ["asked"])
            XCTAssertFalse(messages.contains { $0.type == .permission })
        }
        XCTAssertEqual(rows(history), rows(live))
    }

    /// An edit's `ChatTool.diff` is the `DiffView`'s data, the same live and in the history: an
    /// edit of two hunks and a new file, each with its lines, its counts and its path.
    func testAnEditsDiffIsTheSameLiveAndInTheHistory() throws {
        let edit = Diff(filePath: "Sources/App.swift", isNewFile: false, hunks: [
            DiffHunk(oldStart: 3, oldLines: 3, newStart: 3, newLines: 4,
                     lines: [" let a = 1", "-let b = 2", "+let b = 3", "+let c = 4", " let d = 5"]),
            DiffHunk(oldStart: 20, oldLines: 2, newStart: 21, newLines: 1,
                     lines: [" }", "-// old", "\\ No newline at end of file"]),
        ])
        let created = Diff(filePath: "Sources/New.swift", isNewFile: true, hunks: [
            DiffHunk(oldStart: 0, oldLines: 0, newStart: 1, newLines: 2, lines: ["+import Foundation", "+"]),
        ])
        func call(_ id: String, ts: Int64, _ diff: Diff) -> [ChatItem] {
            var tool = ChatTool(toolUseID: id, name: "Edit", input: ["file_path": .string("/tmp/p/\(diff.filePath)")],
                                state: .running)
            let start = item(id, ts: ts, kind: .tool, tool: tool)
            tool.state = .succeeded
            tool.diff = diff
            return [start, item(id, rev: 2, ts: ts, kind: .tool, tool: tool)]
        }
        let items = [item("st-start", ts: 1, kind: .status, status: ChatStatus(code: .sessionStarted, text: "startup"))]
            + call("tu-edit", ts: 2, edit) + call("tu-new", ts: 3, created)

        let live = liveMessages(items)
        let history = HostSessionFeed.messages(for: historyPage(items))
        let liveDiffs = live.filter { $0.type.toolName != nil }.map(\.diffData)
        let historyDiffs = history.filter { $0.type.toolName != nil }.map(\.diffData)
        XCTAssertEqual(historyDiffs, liveDiffs)
        XCTAssertEqual(rows(history), rows(live))

        let editData = try XCTUnwrap(liveDiffs.first ?? nil)
        XCTAssertEqual(editData.filePath, "Sources/App.swift")
        XCTAssertFalse(editData.isNewFile)
        XCTAssertEqual(editData.hunks.count, 2)
        XCTAssertEqual(editData.hunks[0].lines, [
            AgentDiffLine(type: .context, content: "let a = 1"), AgentDiffLine(type: .deletion, content: "let b = 2"),
            AgentDiffLine(type: .addition, content: "let b = 3"), AgentDiffLine(type: .addition, content: "let c = 4"),
            AgentDiffLine(type: .context, content: "let d = 5"),
        ])
        XCTAssertEqual(editData.hunks[1].lines.count, 2, "the no-newline marker is not a line")
        XCTAssertEqual([editData.hunks[1].oldStart, editData.hunks[1].oldLines,
                        editData.hunks[1].newStart, editData.hunks[1].newLines], [20, 2, 21, 1])
        XCTAssertEqual(editData.additions, 2)
        XCTAssertEqual(editData.deletions, 2)

        let newData = try XCTUnwrap(liveDiffs.last ?? nil)
        XCTAssertEqual(newData.filePath, "Sources/New.swift")
        XCTAssertTrue(newData.isNewFile)
        XCTAssertEqual(newData.additions, 2)
        XCTAssertEqual(newData.deletions, 0)
        XCTAssertEqual(newData.hunks.first?.lines.last, AgentDiffLine(type: .addition, content: ""))
    }

    // MARK: The work thread

    /// A turn with everything the work thread brings, in the order its `chat.upsert`s arrive:
    /// a thought that opens and closes, the plan updated in its place, reads and a search, an
    /// edit whose diff arrives while it runs, a command that asks its permission (answered by
    /// option) and finishes with its output, a failed command with a cut output and the files.
    private func threadFixture() -> [ChatItem] {
        func tool(_ id: String, _ name: String, _ kind: ChatToolKind, _ state: ChatToolState = .running,
                  path: String? = nil, diff: Diff? = nil, output: ToolOutput? = nil,
                  durationMs: Int64? = nil) -> ChatTool {
            ChatTool(toolUseID: id, name: name, input: [:], state: state, diff: diff, kind: kind,
                     locations: path.map { [ToolLocation(path: $0, line: 1)] }, output: output, durationMs: durationMs)
        }
        let diff = Diff(filePath: "src/api/busqueda.ts", isNewFile: false, hunks: [
            DiffHunk(oldStart: 12, oldLines: 2, newStart: 12, newLines: 2, lines: [" a", "-b", "+c"]),
        ], truncated: true)
        let plan = { (second: ChatPlanEntryStatus) in
            ChatPlan(entries: [ChatPlanEntry(content: "Localizar", status: .completed),
                               ChatPlanEntry(content: "Paginar", status: second, priority: .high)])
        }
        let options = [PermissionOption(optionID: "once", kind: .allowOnce, name: "Permitir una vez"),
                       PermissionOption(optionID: "no", kind: .rejectOnce, name: "Rechazar")]
        let ask = TextType(code: "not_a_known_code_for_tests", text: "npm install")
        let permission = { (outcome: ChatPermissionOutcome?) in
            ChatPermission(requestID: "r-x1", tool: "npm install", message: ask, toolUseID: "x1", outcome: outcome, options: options,
                           optionID: outcome == nil ? nil : "once")
        }
        return [
            item("st-start", ts: 1, kind: .status, status: ChatStatus(code: .sessionStarted, text: "startup")),
            item("u1", ts: 2, kind: .user, user: ChatUser(text: "Pagina", voice: false, delivery: .delivered,
                                                          deviceName: "iPad")),
            item("th1", ts: 3, kind: .thought, thought: ChatThought(text: "")),
            item("th1", rev: 2, ts: 3, kind: .thought, thought: ChatThought(text: "Miro la consulta", durationMs: 6000)),
            item("plan1", ts: 4, kind: .plan, plan: plan(.pending)),
            item("r1", ts: 5, kind: .tool, tool: tool("r1", "Read", .read, path: "src/api/busqueda.ts")),
            item("r1", rev: 2, ts: 5, kind: .tool,
                 tool: tool("r1", "Read", .read, .succeeded, path: "src/api/busqueda.ts", durationMs: 20)),
            item("s1", ts: 6, kind: .tool, tool: tool("s1", "Grep", .search)),
            item("s1", rev: 2, ts: 6, kind: .tool, tool: tool("s1", "Grep", .search, .succeeded)),
            item("a1", ts: 7, kind: .assistant, assistant: ChatAssistant(text: "Voy a paginar")),
            item("plan1", rev: 2, ts: 4, kind: .plan, plan: plan(.inProgress)),
            item("e1", ts: 8, kind: .tool, tool: tool("e1", "Edit", .edit)),
            item("e1", rev: 2, ts: 8, kind: .tool, tool: tool("e1", "Edit", .edit, path: "src/api/busqueda.ts", diff: diff)),
            item("e1", rev: 3, ts: 8, kind: .tool,
                 tool: tool("e1", "Edit", .edit, .succeeded, path: "src/api/busqueda.ts", diff: diff, durationMs: 40)),
            item("x1", ts: 9, kind: .tool, tool: tool("x1", "npm install", .execute)),
            item("perm-x1", ts: 10, kind: .permission, permission: permission(nil)),
            item("perm-x1", rev: 2, ts: 10, kind: .permission, permission: permission(.allowed)),
            item("x1", rev: 2, ts: 9, kind: .tool,
                 tool: tool("x1", "npm install", .execute, .succeeded,
                            output: ToolOutput(text: "added 1 package", truncated: false, exitCode: 0), durationMs: 8000)),
            item("x2", ts: 11, kind: .tool, tool: tool("x2", "npm test", .execute)),
            item("x2", rev: 2, ts: 11, kind: .tool,
                 tool: tool("x2", "npm test", .execute, .failed,
                            output: ToolOutput(text: "FAIL", truncated: true, exitCode: 2), durationMs: 1200)),
            item("a2", ts: 12, kind: .assistant, assistant: ChatAssistant(text: "Listo")),
            item("files1", ts: 13, kind: .files, files: ChatFiles(files: [
                FileChange(path: "src/api/busqueda.ts", status: "modified", additions: 1, deletions: 1),
            ])),
        ]
    }

    /// The thread's data (each call's kind, locations, output and duration, the diff's cut, the
    /// thought, the plan, the permission with its options and answer, the files) is the same
    /// live and in the history, and each item is one row in its first place.
    func testTheWorkThreadsDataIsTheSameLiveAndInTheHistory() throws {
        let items = threadFixture()
        let live = liveMessages(items)
        let history = HostSessionFeed.messages(for: historyPage(items))
        XCTAssertEqual(rows(history), rows(live), "live:\n\(rows(live).map(\.description).joined(separator: "\n"))\n"
                       + "history:\n\(rows(history).map(\.description).joined(separator: "\n"))")
        XCTAssertEqual(history.filter { $0.type != .thinking }.map(\.id).filter { !$0.hasPrefix("a") && $0 != "st-start" },
                       ["u1", "th1", "plan1", "r1", "s1", "e1", "x1", "perm-x1", "x2", "files1"])

        let byId = Dictionary(live.map { ($0.id, $0) }, uniquingKeysWith: { $1 })
        XCTAssertEqual(byId["th1"]?.threadItem, .thought(ThreadThought(text: "Miro la consulta", durationMs: 6000)))
        guard case .plan(let entries)? = byId["plan1"]?.threadItem else { return XCTFail("no plan row") }
        XCTAssertEqual(entries.map(\.status), [.completed, .inProgress], "the plan's last revision, in its place")
        XCTAssertEqual(entries.last?.priority, "high")
        XCTAssertEqual(byId["r1"]?.toolThread,
                       ToolThreadData(kind: .read, locations: [ThreadLocation(path: "src/api/busqueda.ts", line: 1)],
                                      durationMs: 20))
        XCTAssertEqual(byId["e1"]?.diffData?.truncated, true)
        XCTAssertEqual(byId["x1"]?.toolThread?.output, ThreadToolOutput(text: "added 1 package", exitCode: 0))
        XCTAssertEqual(byId["x2"]?.toolThread?.output, ThreadToolOutput(text: "FAIL", truncated: true, exitCode: 2))
        XCTAssertEqual(byId["x2"]?.type, .tool(name: "npm test", success: false))
        guard case .permission(let permission)? = byId["perm-x1"]?.threadItem else { return XCTFail("no permission row") }
        XCTAssertEqual(permission.outcome, .allowed)
        XCTAssertEqual(permission.optionId, "once")
        XCTAssertEqual(permission.options?.map(\.name), ["Permitir una vez", "Rechazar"])
        XCTAssertEqual(permission.message, "npm install")
        guard case .files(let files)? = byId["files1"]?.threadItem else { return XCTFail("no files row") }
        XCTAssertEqual(files, [ThreadFileChange(path: "src/api/busqueda.ts", status: "modified", additions: 1, deletions: 1)])
    }

    func testBlockedChildCallLeavesTheParentsBashRunning() {
        let parent = ChatTool(toolUseID: "parent", name: "Bash", state: .running)
        let child = ChatTool(toolUseID: "child", name: "Bash", agentID: "sa", state: .denied, denialReason: "blocked")
        let items = [
            fixture()[0],
            item("parent", ts: 2, kind: .tool, tool: parent),
            item("child", ts: 3, kind: .tool, tool: child)
        ]
        let live = liveMessages(items)
        let running = live.first { $0.id == "parent" }
        XCTAssertEqual(running?.isComplete, false)
        XCTAssertNil(running?.denialReason)
        let blocked = live.filter { $0.id == "child" }
        XCTAssertEqual(blocked.count, 1)
        XCTAssertEqual(blocked.first?.type, .tool(name: "Bash", success: false))
        XCTAssertEqual(blocked.first?.isComplete, true)
        XCTAssertEqual(blocked.first?.denialReason, "blocked")
        XCTAssertEqual(rows(live), rows(HostSessionFeed.messages(for: historyPage(items))))
    }

    /// A running edit whose diff arrives in a later revision shows it live before it ends, as
    /// the history does; nothing of it is spoken.
    func testARunningCallsLaterRevisionChangesItsRowLive() {
        let items = Array(threadFixture().prefix(13))  // up to the edit's diff, still running
        let live = liveMessages(items)
        let history = HostSessionFeed.messages(for: historyPage(items))
        XCTAssertEqual(rows(history), rows(live))
        let edit = live.first { $0.id == "e1" }
        XCTAssertEqual(edit?.isComplete, false)
        XCTAssertEqual(edit?.diffData?.filePath, "src/api/busqueda.ts")
        XCTAssertEqual(edit?.toolThread?.locations.map(\.path), ["src/api/busqueda.ts"])
    }

    /// A thought, also an empty one, is never an answer: the translator gives only its row's
    /// event, and the live chat speaks nothing of it.
    func testAThoughtIsNeverSpoken() {
        var translator = EngineSessionTranslator(appSessionId: appId)
        for thought in [ChatThought(text: ""), ChatThought(text: "Pienso en voz baja", durationMs: 6000)] {
            let events = translator.apply(chatItem: item("th", rev: thought.durationMs == nil ? 1 : 2, ts: 3,
                                                         kind: .thought, thought: thought)).map(\.type)
            XCTAssertEqual(events.count, 1, "\(events)")
            guard case .chatThreadItem(let row)? = events.first else { return XCTFail("\(events)") }
            XCTAssertEqual(row.payload, .thought(ThreadThought(text: thought.text, durationMs: thought.durationMs.map(Int.init))))
        }

        let state = AppState()
        state.upsertSession(SessionSnapshot(id: appId))
        state.activeSessionId = appId
        let dispatcher = ActionDispatcher(state: state)
        let chat = ChatEventHandler(appState: state)
        let tts = MockTTSService()
        dispatcher.chatEventHandler = chat
        dispatcher.ttsService = tts
        dispatcher.voiceFSMAdapter?.speechOverride = tts
        var spoken = EngineSessionTranslator(appSessionId: appId)
        let stretch = [item("th2", ts: 4, kind: .thought, thought: ChatThought(text: "")),
                       item("th2", rev: 2, ts: 4, kind: .thought, thought: ChatThought(text: "Algo largo", durationMs: 2000))]
        for thought in stretch {
            for event in spoken.apply(chatItem: thought) { dispatcher.processEvent(event) }
        }
        withExtendedLifetime((chat, tts)) {}
        XCTAssertNil(tts.speakCalled, "a thought is not read aloud")
        XCTAssertEqual(state.messages(for: appId).filter { $0.type == .threadItem }.count, 1, "one row, changed in place")
        XCTAssertFalse(state.messages(for: appId).contains { $0.type == .assistant })
    }

    /// The thread's blocks as the chat draws them, ids and times aside: a live answer gets an id
    /// of its own, and a live row the time it arrived.
    private func shape(_ blocks: [ChatThreadBlock]) -> [String] {
        func row(_ message: ChatMessage?) -> String { message.map { Row($0).description } ?? "-" }
        return blocks.map { block in
            switch block {
            case .user(let m): return "user \(row(m))"
            case .text(let m): return "text \(row(m))"
            case .row(let m): return "row \(row(m))"
            case .permission(let p): return "permission \(row(p.permission)) on \(row(p.call))"
            case .meta(let meta): return "meta \(meta.steps) steps\(meta.working ? ", working" : "")"
            case .steps(let steps):
                return "steps " + steps.map { step in
                    switch step {
                    case .group(let g): return "[group \(g.reads)/\(g.searches.count): \(g.calls.map(row))]"
                    case .tool(let t): return "[\(row(t.call))\(t.opensByDefault ? " open" : "") \(row(t.permission))]"
                    case .permission(let m): return "[permission \(row(m))]"
                    }
                }.joined(separator: " ")
            }
        }
    }

    /// The live chat and the reloaded history give the same blocks: finished, and in the middle
    /// of the turn (the edit running, its diff already in).
    func testTheThreadsBlocksAreTheSameLiveAndInTheHistory() {
        for (items, working) in [(threadFixture(), false), (Array(threadFixture().prefix(13)), true)] {
            let live = shape(ChatThread.blocks(of: liveMessages(items), working: working))
            let history = shape(ChatThread.blocks(of: HostSessionFeed.messages(for: historyPage(items)), working: working))
            XCTAssertEqual(history, live, "live:\n\(live.joined(separator: "\n"))\nhistory:\n\(history.joined(separator: "\n"))")
            XCTAssertGreaterThan(live.count, 4, "\(live)")
        }
        let finished = shape(ChatThread.blocks(of: liveMessages(threadFixture()), working: false))
        XCTAssertTrue(finished.last?.hasPrefix("meta") == true, "\(finished)")
        let stale = [item("th", ts: 1, kind: .thought, thought: ChatThought(text: "hidden"))]
        let history = HostSessionFeed.messages(for: historyPage(stale))
        let blocks = ChatThread.blocks(of: history, working: false)
        XCTAssertEqual(blocks.count, 1)
        guard case .meta(let meta) = blocks.first else { return XCTFail() }
        XCTAssertFalse(meta.thinking)
        XCTAssertTrue(finished.contains { $0.contains("[group 1/1") }, "\(finished)")
    }
}
