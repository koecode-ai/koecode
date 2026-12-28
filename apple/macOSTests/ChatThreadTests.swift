// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The work thread's rule, `ChatThread.blocks`, against the common table
/// `../assets/chat-thread/cases.json` (read where it is, never copied): each case's KoeWire items
/// become the chat's rows through the history's conversion (`HostSessionFeed.messages(for:)`),
/// and the rule gives the case's blocks. Also: an old history's items are plain rows, and the
/// thread stays the same across the Chat/Terminal switch.
@MainActor
final class ChatThreadTests: XCTestCase {
    /// How many cases the table has: removing one fails here, and adding one is a change every
    /// app's test takes in the same commit.
    private static let caseCount = 28

    private typealias JSON = [String: Any]

    private static let repository = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()

    func testNoticeDisclosure() throws {
        let file = Self.repository.appendingPathComponent("assets/chat-thread/notices.json")
        let notices = try JSONDecoder().decode([String: Bool].self, from: Data(contentsOf: file))
        for (text, expected) in notices {
            XCTAssertEqual(SharedChatBubbleView.canFoldPeerText(text), expected, text)
        }
    }

    func testLinkedStepAccessibilityAttributes() throws {
        let folder = Self.repository.appendingPathComponent("apple/Shared/Views/Chat")
        let views = try String(contentsOf: folder.appendingPathComponent("ChatThreadViews.swift"), encoding: .utf8)
        let link = try String(contentsOf: folder.appendingPathComponent("DiffView.swift"), encoding: .utf8)
        // Check the SwiftUI bindings too. The icon and file button must not add a second value.
        func body(_ source: String, after marker: String) throws -> String {
            let start = try XCTUnwrap(source.range(of: marker)?.upperBound)
            return String(source[start...]).components(separatedBy: "\n}")[0]
        }
        let step = try body(views, after: "private struct ThreadStepView: View")
        let file = try body(link, after: "struct ThreadFileName: View")
        XCTAssertFalse(file.contains(".accessibilityValue("))
        XCTAssertTrue(file.contains(".accessibilityHint(Text(L10n.threadOpenInFiles))"))
        XCTAssertEqual(step.split(separator: "\n").map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { $0.hasPrefix(".accessibilityValue(") }, [
                ".accessibilityValue(Text(state.accessibilityValue(expanded: isOpen)))",
                ".accessibilityValue(Text(state.accessibilityValue(expanded: nil)))",
            ])
        XCTAssertTrue(step.contains(".accessibilityHidden(failure == state.accessibilityLabel)"))
        for state in [ThreadStepState.running, .succeeded, .failed] {
            for expanded: Bool? in [nil, false, true] {
                let value = state.accessibilityValue(expanded: expanded)
                XCTAssertEqual(value.components(separatedBy: state.accessibilityLabel).count - 1, 1)
                if let expanded { XCTAssertTrue(value.contains(expanded ? L10n.expanded : L10n.collapsed)) }
            }
        }
    }

    func testProjectPaths() throws {
        let file = Self.repository.appendingPathComponent("assets/chat-thread/paths.json")
        let paths = try JSONDecoder().decode([String: String?].self, from: Data(contentsOf: file))
        let action = OpenInFilesAction(sessionId: UUID(), projectFolder: "/work")
        for (path, expected) in paths {
            XCTAssertEqual(action.request(path: path)?.fileURL.path, expected.map { "/work/" + $0 }, path)
        }
    }

    private static func table() throws -> [JSON] {
        let file = repository.appendingPathComponent("assets/chat-thread/cases.json")
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: file)) as? JSON)
        XCTAssertEqual(json["version"] as? Int, 1)
        return try XCTUnwrap(json["cases"] as? [JSON])
    }

    /// A table's item as KoeWire's `ChatItem`, with the `session_id` and `rev` the table leaves out.
    private static func chatItem(_ json: JSON) throws -> ChatItem {
        var json = json
        json["session_id"] = json["session_id"] ?? "6f9619ff-8b86-d011-b42d-00c04fc964ff"
        json["rev"] = json["rev"] ?? 1
        return try ChatItem(value: KoeJSON.read(JSONSerialization.data(withJSONObject: json)))
    }

    private static func messages(_ items: [JSON]) throws -> [ChatMessage] {
        HostSessionFeed.messages(for: try items.map(chatItem))
    }

    private static func milliseconds(_ date: Date) -> Int64 {
        Int64((date.timeIntervalSince1970 * 1000).rounded())
    }

    /// The blocks as the table writes them.
    private static func json(_ blocks: [ChatThreadBlock]) -> [JSON] {
        blocks.map { block -> JSON in
            switch block {
            case .user(let row): return ["block": "user", "item": row.id]
            case .text(let row): return ["block": "text", "item": row.id]
            case .row(let row): return ["block": "row", "item": row.id]
            case .permission(let pending):
                var json: JSON = ["block": "permission", "item": pending.permission.id]
                if let call = pending.call { json["tool"] = call.id }
                return json
            case .meta(let meta):
                return ["block": "meta", "start": milliseconds(meta.start), "end": milliseconds(meta.end),
                        "steps": meta.steps, "working": meta.working, "thinking": meta.thinking]
            case .steps(let steps):
                return ["block": "steps", "steps": steps.map { step -> JSON in
                    switch step {
                    case .group(let group):
                        return ["step": "group", "items": group.calls.map(\.id), "reads": group.reads,
                                "searches": group.searches.count]
                    case .tool(let tool):
                        var json: JSON = ["step": "tool", "item": tool.call.id, "open": tool.opensByDefault]
                        if let permission = tool.permission { json["permission"] = permission.id }
                        return json
                    case .permission(let row):
                        return ["step": "permission", "item": row.id]
                    }
                }]
            }
        }
    }

    private static func text(_ json: Any) throws -> String {
        String(decoding: try JSONSerialization.data(withJSONObject: json, options: [.sortedKeys, .prettyPrinted]),
               as: UTF8.self)
    }

    // MARK: The table

    func testTheTableHasEveryCaseItHad() throws {
        let cases = try Self.table()
        XCTAssertEqual(cases.count, Self.caseCount)
        let names = cases.compactMap { $0["name"] as? String }
        XCTAssertEqual(Set(names).count, cases.count, "a case without a name, or named twice")
    }

    func testEveryCaseOfTheTableGivesItsBlocks() throws {
        for row in try Self.table() {
            let name = row["name"] as? String ?? "?"
            let messages = try Self.messages(try XCTUnwrap(row["items"] as? [JSON], name))
            let blocks = ChatThread.blocks(of: messages, working: try XCTUnwrap(row["working"] as? Bool, name))
            XCTAssertEqual(try Self.text(Self.json(blocks)), try Self.text(try XCTUnwrap(row["blocks"], name)), name)
        }
    }

    /// The blocks' ids are unique, so a view can key them (and its open steps) by id.
    func testTheBlocksAndStepsOfEveryCaseHaveUniqueIds() throws {
        for row in try Self.table() {
            let blocks = ChatThread.blocks(of: try Self.messages(row["items"] as? [JSON] ?? []),
                                           working: row["working"] as? Bool ?? false)
            let ids = blocks.map(\.id) + blocks.flatMap { block -> [String] in
                if case .steps(let steps) = block { return steps.map(\.id) }
                return []
            }
            XCTAssertEqual(Set(ids).count, ids.count, "\(row["name"] ?? "?"): \(ids)")
        }
    }

    // MARK: Before the thread

    /// The schema's `chat.upsert` fixtures with no kind, output, plan nor
    /// thought, as an old history has them, are plain rows: no thread data on any call, and each call a step of its own,
    /// closed. Their permission card is a row of the thread only, which the plain rows leave out.
    func testAnOldHistorysItemsArePlainRows() throws {
        let names = ["user", "user_delivered", "assistant", "tool_running", "tool_diff", "tool_auto_approved",
                     "tool_failed", "tool_denied", "permission", "peer", "subagent", "status_session_started",
                     "status_cancelled", "status_command_unsupported", "status_voice_ended", "error"]
        var items: [ChatItem] = []
        for name in names {
            let url = EngineSessionPatchTests.fixturesDir.appendingPathComponent("chat.upsert@\(name).json")
            let frame = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? JSON, name)
            let item = try Self.chatItem(try XCTUnwrap(frame["item"] as? JSON, name))
            XCTAssertNil(item.tool?.kind, name)
            XCTAssertNil(item.tool?.output, name)
            XCTAssertNotEqual(item.kind, .plan, name)
            XCTAssertNotEqual(item.kind, .thought, name)
            items.append(item)
        }
        let messages = HostSessionFeed.messages(for: items)

        // The rows outside the thread.
        let today = messages.filter { $0.type != .threadItem }
        XCTAssertTrue(today.allSatisfy { $0.toolThread == nil && $0.diffData?.truncated != true })
        let cards = today.filter { $0.subagent != nil }
        XCTAssertEqual(cards.map(\.id), ["agent-1"])
        let tools = today.filter { $0.type.toolName != nil && $0.subagent == nil }
        XCTAssertEqual(tools.map(\.type), [
            .tool(name: "Bash", success: true), .tool(name: "Bash", success: false), .tool(name: "Bash", success: false),
        ])
        XCTAssertEqual(tools.map(\.id), ["call_auto_ls", "toolu_01BASH", "toolu_01DEPLOY"])
        XCTAssertTrue(today.contains { $0.type == .user && $0.text == "Ejecuta los tests" })
        XCTAssertTrue(today.contains { $0.type == .assistant && $0.text == "Hecho." })
        XCTAssertFalse(today.contains { $0.type.toolName == "Edit" }, "a subagent's call is no row")
        let thread = messages.filter { $0.type == .threadItem }
        XCTAssertEqual(thread.map(\.id), ["perm-toolu_01ABC"])
        guard case .permission(let permission)? = thread.first?.threadItem else { return XCTFail("no card") }
        XCTAssertNil(permission.options, "an old history's lists no options")
        XCTAssertEqual(permission.outcome, .allowed)

        let blocks = ChatThread.blocks(of: messages, working: false)
        let steps = blocks.flatMap { block -> [ChatThreadStep] in
            if case .steps(let steps) = block { return steps }
            return []
        }
        XCTAssertFalse(steps.contains { if case .group = $0 { return true }; return false }, "nothing is grouped")
        let calls = steps.compactMap { step -> ChatThreadToolStep? in
            if case .tool(let tool) = step { return tool }
            return nil
        }
        XCTAssertEqual(calls.map(\.call.id), ["call_auto_ls", "toolu_01BASH"])
        XCTAssertFalse(calls.contains(where: \.opensByDefault), "nothing opens without the thread's data")
        XCTAssertTrue(blocks.contains(.row(try XCTUnwrap(today.first { $0.id == "toolu_01DEPLOY" }))),
                      "a call blocked by the automatic mode stays today's row")
        XCTAssertTrue(steps.contains(.permission(try XCTUnwrap(thread.first))), "the answered card, without its call")
    }

    // MARK: Chat and terminal

    /// The blocks the chat draws of `session`: what the iPhone and iPad's chat gives
    /// `SharedChatView` (its messages, its permission for the thread and «thinking»), through the
    /// view's one composition.
    static func drawn(_ session: ObservedSession) -> [ChatThreadBlock] {
        ChatThread.blocks(of: session.messages, pending: session.threadPendingPermission?.permission,
                          working: session.isThinking)
    }

    func testTheThreadIsTheSameAfterTheTerminalAndBack() throws {
        let perm = try XCTUnwrap(try Self.table().first { ($0["name"] as? String)?.contains("waiting for its permission") == true })
        var snapshot = SessionSnapshot(id: UUID())
        snapshot.terminalDevice = "phone"
        snapshot.agentTerminalOpenOn = nil
        snapshot.messages = try Self.messages(try XCTUnwrap(perm["items"] as? [JSON]))
        snapshot.isThinking = true
        snapshot.isWaitingPermission = true
        snapshot.pendingPermissionTool = "npm install --save-dev msw"
        snapshot.pendingPermissionRequestId = "r-x1"
        snapshot.pendingPermissionToolUseId = "x1"
        snapshot.pendingPermissionMessage = "Run: npm install --save-dev msw"
        snapshot.pendingPermissionOptions = [
            PermissionChoice(optionId: "allow_once", kind: .allowOnce, name: "Permitir una vez"),
            PermissionChoice(optionId: "allow_always", kind: .allowAlways, name: "Permitir siempre «npm install»"),
            PermissionChoice(optionId: "reject_once", kind: .rejectOnce, name: "Rechazar"),
        ]
        let session = ObservedSession(id: snapshot.id)
        session.sync(from: snapshot)
        XCTAssertTrue(session.hasAgentTerminal)
        XCTAssertTrue(session.showsChat)

        let messages = session.messages
        let blocks = Self.drawn(session)
        let card = session.permissionCard
        XCTAssertEqual(card.buttons.map(\.title), ["Permitir una vez", "Permitir siempre «npm install»", "Rechazar"])
        guard case .permission(let pending)? = blocks.last else { return XCTFail("no pending card: \(blocks)") }
        XCTAssertEqual(pending.call?.id, "x1")

        session.chooseAgentTerminal(true)
        XCTAssertFalse(session.showsChat, "the terminal")
        session.sync(from: snapshot)
        XCTAssertFalse(session.showsChat, "a sync while the engine has not answered keeps it")
        session.chooseAgentTerminal(false)
        XCTAssertTrue(session.showsChat, "the chat again")

        XCTAssertEqual(session.messages, messages)
        XCTAssertEqual(Self.drawn(session), blocks)
        XCTAssertEqual(session.permissionCard, card)
        XCTAssertEqual(session.pendingPermissionOptions, snapshot.pendingPermissionOptions)
    }
}
