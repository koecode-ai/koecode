// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
#if os(iOS)
@testable import iOS
#else
@testable import KoeCode
#endif

/// A session's chat as an agent fills it, for the tests of the chat on every Apple platform.
@MainActor
struct ChatConversation {
    let state: AppState
    let session: UUID

    /// A turn as an agent's goes: a prompt with an image, a thought, the plan over the bar, calls that
    /// start and end, text that grows with code and a table, a command that fails and opens its output,
    /// a whole block at once and the turn's summary. It never waits for the chat.
    func stream(_ turn: Int, prompt: Bool = true, ends: Bool = true) async throws {
        if prompt {
            var row = ChatMessage(id: "u\(turn)", text: "The search hangs with many results, paginate it (\(turn))", type: .user)
            row.imageIDs = ["image\(turn)"]
            state.updateSession(session) { $0.messages.append(row); $0.isProcessing = true; $0.isThinking = true }
            try await pause(100)
        }
        upsert(item("thought\(turn)", .thought(ThreadThought(text: "I want to see the query first."))))
        upsert(item("plan\(turn)", .plan([ThreadPlanEntry(content: "Read", status: .completed),
                                          ThreadPlanEntry(content: "Paginate", status: .inProgress)])))
        for call in 0..<3 {
            upsert(tool("read\(turn)-\(call)", .read, done: false))
            try await pause(30)
            upsert(tool("read\(turn)-\(call)", .read, done: true))
            try await pause(30)
        }
        try await write("text\(turn)")
        for (id, kind) in [("edit\(turn)", ThreadToolKind.edit), ("test\(turn)", .execute)] {
            upsert(tool(id, kind, done: false))
            try await pause(100)
            upsert(tool(id, kind, done: true))
            try await pause(60)
        }
        upsert(ChatMessage(id: "block\(turn)", text: Self.markdown, type: .assistant))
        try await pause(150)
        guard ends else { return }
        upsert(item("files\(turn)", .files([ThreadFileChange(path: "src/search.ts", status: "modified", additions: 18, deletions: 4)])))
        state.updateSession(session) { $0.isProcessing = false; $0.isThinking = false }
        try await pause(400)
    }

    /// An answer's text, a few letters at a time.
    func write(_ id: String) async throws {
        var shown = Self.markdown.startIndex
        while shown < Self.markdown.endIndex {
            shown = Self.markdown.index(shown, offsetBy: 23, limitedBy: Self.markdown.endIndex) ?? Self.markdown.endIndex
            upsert(ChatMessage(id: id, text: String(Self.markdown[..<shown]), type: .assistant))
            try await pause(25)
        }
    }

    static let markdown = """
    ## The plan

    The query asks for all **400 recipes** at once. I'll paginate the _endpoint_:

    1. Make `searchRecipes` take a `cursor`.
    2. Ask for the next page at the end of the list, with a line long enough to wrap on a phone.

    ```ts
    export async function searchRecipes(text: string, cursor?: string) {
      const rows = await db.recipes.findMany({ where: { name: { contains: text } }, take: 21, cursor })
      return { recipes: rows.slice(0, 20), next: rows[20]?.id }
    }
    ```

    | File | Change | Lines |
    |---|---|---:|
    | search.ts | pagination with a cursor | +18 −4 |
    | search.test.ts | a new test | +44 |

    > The first page loads in 1.4 seconds.

    - [x] Endpoint
    - [ ] List
    """

    func item(_ id: String, _ payload: ChatThreadPayload) -> ChatMessage {
        .thread(ChatThreadItem(id: id, timestamp: Date(), payload: payload))
    }

    func tool(_ id: String, _ kind: ThreadToolKind, done: Bool) -> ChatMessage {
        let lines = (0..<12).map { AgentDiffLine(type: $0 < 2 ? .deletion : .addition, content: "const line\($0) = 1") }
        let diff = AgentDiffData(filePath: "src/search.ts",
                                 hunks: [AgentDiffHunk(oldStart: 1, oldLines: 2, newStart: 1, newLines: 10, lines: lines)])
        let output = ThreadToolOutput(text: (0..<14).map { "case \($0) failed" }.joined(separator: "\n"), exitCode: 1)
        var call = ChatMessage(id: id, text: "src/search.ts", type: .tool(name: kind == .execute ? "Bash" : "Edit", success: kind != .execute),
                               isComplete: done, diffData: done && kind == .edit ? diff : nil)
        call.toolThread = ToolThreadData(kind: kind, locations: kind == .execute ? [] : [ThreadLocation(path: "src/search.ts")],
                                         output: done && kind == .execute ? output : nil, durationMs: done ? 900 : nil,
                                         subject: kind == .execute ? "npm test" : nil)
        return call
    }

    func upsert(_ row: ChatMessage) {
        state.updateSession(session) {
            if let index = $0.messages.firstIndex(where: { $0.id == row.id }) { $0.messages[index] = row } else { $0.messages.append(row) }
        }
    }

    static func rows(_ count: Int) -> [ChatMessage] {
        (0..<count).map { ChatMessage(id: "m\($0)", text: "Message \($0)", type: $0.isMultiple(of: 2) ? .user : .assistant) }
    }

    /// Rows with an answer's whole Markdown in every second one: a page of them is many screens.
    static func longRows(_ count: Int) -> [ChatMessage] {
        rows(count).map { $0.type == .user ? $0 : ChatMessage(id: $0.id, text: markdown, type: .assistant) }
    }

    /// The pace of what arrives, not a wait for the chat.
    func pause(_ milliseconds: Int) async throws { try await Task.sleep(for: .milliseconds(milliseconds)) }
}
