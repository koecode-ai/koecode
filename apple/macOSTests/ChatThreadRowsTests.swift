// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The models of the work thread's rows (`ChatThreadRows.swift`): what each row says and whether it
/// opens, from the rows the rule's blocks carry.
final class ChatThreadRowsTests: XCTestCase {
    // MARK: - Helpers

    private static let start = Date(timeIntervalSince1970: 1_797_240_780)

    private func call(_ id: String = "c1", name: String = "Tool", kind: ThreadToolKind?, complete: Bool = true,
                      success: Bool = true, locations: [ThreadLocation] = [], output: ThreadToolOutput? = nil,
                      durationMs: Int? = nil, subject: String? = nil, diff: AgentDiffData? = nil,
                      inputJSON: String? = nil) -> ChatMessage {
        let thread = kind == nil && locations.isEmpty && output == nil && durationMs == nil
            ? nil
            : ToolThreadData(kind: kind, locations: locations, output: output, durationMs: durationMs, subject: subject)
        return ChatMessage.toolCall(name: name, inputJSON: inputJSON, id: id, success: success, isComplete: complete,
                                    diffData: diff, thread: thread, timestamp: Self.start)
    }

    private func step(_ call: ChatMessage, opens: Bool = false, permission: ChatMessage? = nil) -> ChatThreadToolStep {
        ChatThreadToolStep(call: call, permission: permission, opensByDefault: opens)
    }

    private func thread(_ id: String, _ payload: ChatThreadPayload, at date: Date = start) -> ChatMessage {
        ChatMessage.thread(ChatThreadItem(id: id, timestamp: date, payload: payload))
    }

    func testCardsKeepTheirIdentityAndFooterAsCallsArrive() throws {
        let first = call("first", kind: .execute)
        let single = ThreadSection.compose(ChatThread.blocks(of: [first], working: true))
        XCTAssertEqual(single.count, 1)
        XCTAssertTrue(try XCTUnwrap(single.first?.footer).working)

        let text = ChatMessage(id: "reply", text: "Done", type: .assistant)
        let rows = [first, call("bad", kind: .execute, success: false), text,
                    call("read", kind: .read), call("search", kind: .search), call("edit", kind: .edit, diff: Self.twoHunks)]
        let live = ThreadSection.compose(ChatThread.blocks(of: rows, working: true))
        XCTAssertEqual(live.count, 3)
        XCTAssertEqual(live.first?.id, single.first?.id)
        XCTAssertNil(live.first?.footer)
        let long = rows + (0..<200).map { call("run-\($0)", kind: .execute) }
        let grown = ThreadSection.compose(ChatThread.blocks(of: long, working: true))
        XCTAssertEqual(grown.last?.id, live.last?.id)
        XCTAssertEqual(grown.compactMap(\.footer).count, 1)
        let done = ThreadSection.compose(ChatThread.blocks(of: long, working: false))
        XCTAssertTrue(done.compactMap(\.footer).isEmpty)
        guard case .meta(let meta) = done.last?.block else { return XCTFail() }
        XCTAssertFalse(meta.working)
    }

    func testWorkingLineAfterTextAndPendingPermission() {
        let rows = [call(kind: .execute), ChatMessage(id: "reply", text: "Done", type: .assistant)]
        let live = ThreadSection.compose(ChatThread.blocks(of: rows, working: true))
        XCTAssertTrue(live.compactMap(\.footer).isEmpty)
        guard case .meta(let meta) = live.last?.block else { return XCTFail() }
        XCTAssertTrue(meta.working)
        let pending = thread("p", .permission(ThreadPermission(requestId: "r-x", tool: "Bash", toolUseId: "x", message: "Run")))
        let waiting = ThreadSection.compose(ChatThread.blocks(of: rows + [pending], working: true))
        XCTAssertTrue(waiting.compactMap(\.footer).isEmpty)
        guard case .permission = waiting.last?.block else { return XCTFail() }
    }

    func testRowsKeepIndependentChoices() throws {
        let output = ThreadToolOutput(text: "FAIL busqueda.test.ts", truncated: false, exitCode: 1, signal: nil)
        let passed = ThreadToolOutput(text: "ok", truncated: false, exitCode: 0, signal: nil)
        let rows = [call("good", kind: .execute, output: passed), call("bad", kind: .execute, success: false, output: output)]
        let sections = ThreadSection.compose(ChatThread.blocks(of: rows, working: false))
        guard case .steps(let steps) = sections.first?.block else { return XCTFail() }
        let good = ThreadStepRow(steps[0]), bad = ThreadStepRow(steps[1])
        XCTAssertEqual(bad.id, steps[1].id)
        var card = ThreadRowDisclosure()
        XCTAssertTrue(card.isOpen(bad), "a failed command with its output starts open")
        XCTAssertFalse(card.isOpen(good))
        card.toggle(bad)
        XCTAssertFalse(card.isOpen(bad))

        XCTAssertFalse(card.isOpen(good))
        XCTAssertTrue(card.isOpen(good, unfolds: true))
        XCTAssertFalse(card.isOpen(bad, unfolds: true), "the user's choice goes before the chat's default")
    }

    func testABackgroundTurnKeepsItsLineOutOfTheCard() throws {
        let rows = [call("first", kind: .execute), call("second", kind: .read)]
        let blocks = ChatThread.blocks(of: rows, working: true)
        let background = ThreadSection.compose(blocks, isBackgroundTurn: true)
        XCTAssertEqual(background.count, 2)
        XCTAssertTrue(background.compactMap(\.footer).isEmpty)
        guard case .steps = background.first?.block, case .meta(let meta) = background.last?.block else { return XCTFail() }
        XCTAssertTrue(meta.working)
        XCTAssertEqual(ThreadSection.compose(blocks).compactMap(\.footer).count, 1, "the user's turn keeps it in the card")
    }

    private static let twoHunks = AgentDiffData(filePath: "src/api/busqueda.ts", hunks: [
        AgentDiffHunk(oldStart: 12, oldLines: 2, newStart: 12, newLines: 3, lines: [
            AgentDiffLine(type: .context, content: "export async function buscarRecetas("),
            AgentDiffLine(type: .deletion, content: "  texto: string"),
            AgentDiffLine(type: .addition, content: "  texto: string,"),
            AgentDiffLine(type: .addition, content: "  cursor?: string,"),
        ]),
        AgentDiffHunk(oldStart: 40, oldLines: 1, newStart: 41, newLines: 1, lines: [
            AgentDiffLine(type: .deletion, content: "  return { recetas }"),
            AgentDiffLine(type: .addition, content: "  return { recetas, siguiente }"),
        ]),
    ])

    // MARK: - The icon and verb

    func testTheIconAndVerbOfEveryKind() {
        struct Row {
            let kind: ChatToolKind?
            let icon: String
            let verb: String?
        }
        let byName = ToolHelper.iconForTool("Bash")
        let table: [Row] = [
            Row(kind: .read, icon: "doc.text", verb: L10n.threadStepRead),
            Row(kind: .edit, icon: "pencil", verb: L10n.threadStepEdited),
            Row(kind: .delete, icon: "trash", verb: L10n.threadStepDeleted),
            Row(kind: .move, icon: "arrow.right.doc.on.clipboard", verb: L10n.threadStepMoved),
            Row(kind: .search, icon: "magnifyingglass", verb: L10n.threadStepSearched),
            Row(kind: .execute, icon: "terminal", verb: L10n.threadStepRan),
            Row(kind: .think, icon: byName, verb: nil),
            Row(kind: .fetch, icon: "globe", verb: L10n.threadStepFetched),
            Row(kind: .switchMode, icon: byName, verb: nil),
            Row(kind: .other, icon: byName, verb: nil),
            Row(kind: .unknown("teleport"), icon: byName, verb: nil),
            Row(kind: nil, icon: byName, verb: nil),
        ]
        // Every kind KoeWire lists is in the table.
        XCTAssertEqual(Set(table.compactMap(\.kind)).intersection(ChatToolKind.knownCases).count,
                       ChatToolKind.knownCases.count)
        XCTAssertEqual(Set(table.compactMap { $0.kind.map(EngineSessionTranslator.threadKind) }),
                       Set(ThreadToolKind.allCases))
        for row in table {
            let look = ThreadStepLook.of(kind: row.kind.map(EngineSessionTranslator.threadKind), toolName: "Bash")
            XCTAssertEqual(look.icon, row.icon)
            XCTAssertEqual(look.verb, row.verb, "\(String(describing: row.kind))")
        }
        XCTAssertEqual(ThreadStepLook.of(kind: .edit, toolName: "Write", isNewFile: true),
                       ThreadStepLook(icon: "doc.badge.plus", verb: L10n.threadStepCreated, name: "Write"))
        XCTAssertEqual(ThreadStepLook.of(kind: .edit, toolName: "Edit", running: true).verb, L10n.threadStepEditing)
        XCTAssertEqual(ThreadStepLook.of(kind: .execute, toolName: "Bash", running: true).verb, L10n.threadStepRunning)
        XCTAssertEqual(ThreadStepLook.of(kind: nil, toolName: "mcp__koecode__list_tasks").icon, "powerplug")
    }

    func testAgentNamesAndGroupedSearchTerms() {
        for running in [true, false] {
            XCTAssertEqual(ThreadStepLook.of(kind: .execute, toolName: "commandExecution", running: running).name, "commandExecution")
            XCTAssertEqual(ThreadStepLook.of(kind: .edit, toolName: "fileChange", isNewFile: true, running: running).name, "fileChange")
        }
        let group = ThreadGroupRow(ChatThreadGroup(calls: [
            call("1", name: "Read", kind: .read), call("2", name: "Grep", kind: .search, subject: "X"),
            call("3", name: "Read", kind: .read), call("4", name: "Glob", kind: .search, subject: "*.ts")
        ]))
        let located = ThreadGroupRow(ChatThreadGroup(calls: [
            call("a", name: "Viewing /project/a.ts", kind: .read, locations: [ThreadLocation(path: "/project/a.ts")]),
            call("b", name: "Search", kind: .search, locations: [ThreadLocation(path: "/project/b.ts")])
        ]))
        XCTAssertEqual(located.acpTitle, "a.ts · b.ts")
        XCTAssertEqual(group.parts.map { $0.id }, ["Read", "Grep", "Glob"])
        XCTAssertEqual(group.parts.map { $0.object }, [L10n.threadGroupFiles(count: 2), "X", "*.ts"])
    }

    func testWebSearchQueryFromClaudeAndCodex() {
        for name in ["WebSearch", "webSearch"] {
            let tool = ChatTool(toolUseID: "web", name: name, input: ["query": .string("swift concurrency")],
                                state: .succeeded, kind: .fetch)
            XCTAssertEqual(ThreadStepLook.of(kind: .fetch, toolName: name).name, name)
            XCTAssertEqual(EngineSessionTranslator.toolThread(of: tool)?.subject, "swift concurrency")
        }
    }

    func testTheSubjectComesFromTheInput() {
        XCTAssertEqual(EngineSessionTranslator.subject(of: ["command": .string("npm test -- busqueda")], kind: .execute),
                       "npm test -- busqueda")
        XCTAssertEqual(EngineSessionTranslator.subject(
            of: ["command": .array([.string("bash"), .string("-lc"), .string("ls")])], kind: .execute), "bash -lc ls")
        XCTAssertEqual(EngineSessionTranslator.subject(of: ["pattern": .string("buscarRecetas")], kind: .search),
                       "buscarRecetas")
        XCTAssertEqual(EngineSessionTranslator.subject(of: ["url": .string("https://example.com")], kind: .fetch),
                       "https://example.com")
        XCTAssertNil(EngineSessionTranslator.subject(of: ["file_path": .string("a.swift")], kind: .edit))
        XCTAssertNil(EngineSessionTranslator.subject(of: [:], kind: .execute))

        let bash = ChatTool(toolUseID: "tu", name: "Bash", input: ["command": .string("swift build --product koe")],
                            state: .succeeded, kind: .execute)
        XCTAssertEqual(EngineSessionTranslator.toolThread(of: bash)?.subject, "swift build --product koe")
        let old = ChatTool(toolUseID: "tu", name: "Bash", input: ["command": .string("ls")], state: .succeeded)
        XCTAssertNil(EngineSessionTranslator.toolThread(of: old), "an item without the thread's fields is today's row")
    }

    // MARK: - Reads and searches

    func testReadsAndASearchAreOneStep() {
        let group = ChatThreadGroup(calls: [
            call("r1", name: "src/api/busqueda.ts", kind: .read, locations: [ThreadLocation(path: "src/api/busqueda.ts", line: 1)]),
            call("s1", name: "buscarRecetas en src", kind: .search),
            call("r2", name: "Read", kind: .read, locations: [ThreadLocation(path: "src/hooks/useBusqueda.ts")]),
        ])
        let row = ThreadGroupRow(group)
        XCTAssertEqual(row.title, L10n.threadGroupRead(count: 2))
        XCTAssertEqual(row.detail, L10n.threadGroupAndSearchedQuery(query: "buscarRecetas en src"))
        XCTAssertEqual(row.icon, "doc.text")
        XCTAssertEqual(row.state, .succeeded)
        XCTAssertTrue(row.opens)
        XCTAssertEqual(row.entries, [
            ThreadGroupRow.Entry(id: "r1", isSearch: false, location: ThreadLocation(path: "src/api/busqueda.ts", line: 1), text: "src/api/busqueda.ts", detail: L10n.threadLine(line: 1)),
            ThreadGroupRow.Entry(id: "s1", isSearch: true, location: nil, text: "buscarRecetas en src", detail: nil),
            ThreadGroupRow.Entry(id: "r2", isSearch: false, location: ThreadLocation(path: "src/hooks/useBusqueda.ts"), text: "src/hooks/useBusqueda.ts", detail: nil),
        ])
    }

    func testSearchesAloneAndSeveralSearches() {
        let grep = call("s1", name: "Grep", kind: .search, subject: "buscarRecetas")
        XCTAssertEqual(ThreadGroupRow(ChatThreadGroup(calls: [grep])).title,
                       L10n.threadGroupSearchedQuery(query: "buscarRecetas"))
        XCTAssertNil(ThreadGroupRow(ChatThreadGroup(calls: [grep])).detail)
        let two = ChatThreadGroup(calls: [grep, call("s2", name: "Glob", kind: .search, subject: "*.ts")])
        XCTAssertEqual(ThreadGroupRow(two).title, L10n.threadGroupSearchedTimes(count: 2))
        XCTAssertEqual(ThreadGroupRow(two).icon, "magnifyingglass")
        let reads = ChatThreadGroup(calls: [call("r1", kind: .read), grep, call("s2", name: "Glob", kind: .search),
                                            call("r2", kind: .read, complete: false)])
        XCTAssertEqual(ThreadGroupRow(reads).detail, L10n.threadGroupAndSearchedTimes(count: 2))
        XCTAssertEqual(ThreadGroupRow(reads).state, .running)
        let onlyReads = ChatThreadGroup(calls: [call("r1", kind: .read)])
        XCTAssertNil(ThreadGroupRow(onlyReads).detail)
    }

    // MARK: - Edits

    func testAnEditWithItsDiff() {
        let edit = call("e1", name: "Edit", kind: .edit, diff: Self.twoHunks)
        let row = ThreadEditRow(step(edit))
        XCTAssertEqual(row.look, ThreadStepLook(icon: "pencil", verb: L10n.threadStepEdited, name: "Edit"))
        XCTAssertEqual(row.name, "busqueda.ts")
        XCTAssertEqual(row.path, "src/api/busqueda.ts")
        XCTAssertEqual(row.additions, 3)
        XCTAssertEqual(row.deletions, 2)
        XCTAssertEqual(row.state, .succeeded)
        XCTAssertTrue(row.opens)
        XCTAssertFalse(row.opensByDefault)
        XCTAssertEqual(row.location?.path, row.path)
        XCTAssertNil(row.truncatedNotice)
        XCTAssertEqual(row.diff, Self.twoHunks)
        XCTAssertEqual(ThreadStepRow(.tool(step(edit))), .edit(ThreadEditRow(step(edit))))
    }

    func testAnEditWithoutADiffHasNoCountsAndDoesNotOpen() {
        let edit = call("e1", name: "src/api/busqueda.ts", kind: .edit,
                        locations: [ThreadLocation(path: "src/api/busqueda.ts", line: 12)])
        let row = ThreadEditRow(step(edit, opens: true))
        XCTAssertEqual(row.name, "busqueda.ts")
        XCTAssertNil(row.additions)
        XCTAssertNil(row.deletions)
        XCTAssertFalse(row.opens)
        XCTAssertFalse(row.opensByDefault)
    }

    func testANewFileIsCreated() {
        let diff = AgentDiffData(filePath: "src/api/busqueda.test.ts", isNewFile: true, hunks: [
            AgentDiffHunk(oldStart: 0, oldLines: 0, newStart: 1, newLines: 2, lines: [
                AgentDiffLine(type: .addition, content: "import { buscarRecetas } from './busqueda'"),
                AgentDiffLine(type: .addition, content: ""),
            ]),
        ])
        let row = ThreadEditRow(step(call("e3", name: "Write", kind: .edit, diff: diff)))
        XCTAssertEqual(row.look, ThreadStepLook(icon: "doc.badge.plus", verb: L10n.threadStepCreated, name: "Write"))
        XCTAssertEqual(row.name, "busqueda.test.ts")
        XCTAssertEqual(row.additions, 2)
        XCTAssertEqual(row.deletions, 0)
    }

    func testAnEditInCourseDoesNotOpen() {
        let row = ThreadEditRow(step(call("e1", name: "Edit", kind: .edit, complete: false, diff: Self.twoHunks),
                                     opens: true))
        XCTAssertEqual(row.look.verb, L10n.threadStepEditing)
        XCTAssertEqual(row.state, .running)
        XCTAssertFalse(row.opens)
        XCTAssertFalse(row.opensByDefault)
    }

    func testACutDiffSaysSo() {
        let cut = AgentDiffData(filePath: "big.json", hunks: Self.twoHunks.hunks, truncated: true)
        let row = ThreadEditRow(step(call("e1", name: "Edit", kind: .edit, diff: cut)))
        XCTAssertEqual(row.truncatedNotice, L10n.threadDiffTruncated)
        XCTAssertTrue(row.opens)
    }

    func testAnAbsolutePathOutsideTheProjectHasNoOpenInFiles() {
        for path in ["/etc/hosts", "D:/proyectos/notes.txt", "D:\\proyectos\\notes.txt", "~/notes.txt"] {
            let diff = AgentDiffData(filePath: path, hunks: Self.twoHunks.hunks)
            let row = ThreadEditRow(step(call("e1", name: "Edit", kind: .edit, diff: diff)))
            XCTAssertNil(ThreadFormat.projectPath(path))
            XCTAssertTrue(row.opens, path)
        }
        XCTAssertEqual(ThreadFormat.fileName("D:\\proyectos\\notes.txt"), "notes.txt")
        XCTAssertNotNil(ThreadFormat.projectPath("src/a.ts"))
        XCTAssertNil(ThreadFormat.projectPath(""))
    }

    func testFailureOutputForEditsAndOtherTools() {
        for kind: ThreadToolKind in [.edit, .read, .other] {
            let failed = step(call("fail", name: "Tool", kind: kind, success: false,
                                   output: ThreadToolOutput(text: "error", exitCode: 7)), opens: true)
            let result = kind == .edit ? ThreadEditRow(failed).result : ThreadToolRow(failed).result
            XCTAssertEqual(result?.text, "error")
            XCTAssertEqual(result?.failureText, L10n.threadExitCode(code: 7))
            XCTAssertEqual(result?.opensByDefault, true)
        }
    }

    // MARK: - Commands

    private func command(exitCode: Int? = nil, signal: String? = nil, truncated: Bool = false,
                         output: Bool = true, success: Bool = true, opens: Bool? = nil) -> ThreadCommandRow {
        let text = (1...(truncated ? 40 : 3)).map { "line \($0)" }.joined(separator: "\n")
        let call = call("x2", name: "Bash", kind: .execute, success: success,
                        output: output ? ThreadToolOutput(text: text, truncated: truncated, exitCode: exitCode, signal: signal) : nil,
                        durationMs: 8_200, subject: "npm test -- busqueda")
        // As the rule says: only a command that failed, with its output, starts open.
        return ThreadCommandRow(step(call, opens: opens ?? (output && !success)))
    }

    func testFailureWithoutUsableCodeAndEmptyOutput() {
        XCTAssertEqual(ThreadStepState.running.accessibilityLabel, L10n.toolRunning)
        XCTAssertEqual(ThreadStepState.failed.accessibilityLabel, L10n.toolFailed)
        XCTAssertEqual(ThreadStepState.succeeded.accessibilityLabel, L10n.toolSucceeded)
        XCTAssertEqual(command(output: false, success: false).result.failureText, L10n.toolFailed)
        XCTAssertEqual(command(exitCode: 0, success: false).result.failureText, L10n.toolFailed)
        let empty = ThreadToolOutput(text: " \n\t", truncated: false, exitCode: 3, signal: nil)
        let row = ThreadCommandRow(step(call(kind: .execute, success: false, output: empty), opens: true))
        XCTAssertEqual(row.result.failureText, L10n.threadExitCode(code: 3))
        XCTAssertFalse(row.opens)
        XCTAssertFalse(row.opensByDefault)
    }

    func testACommandThatExitsWithZero() {
        let row = command(exitCode: 0)
        XCTAssertEqual(row.look, ThreadStepLook(icon: "terminal", verb: L10n.threadStepRan, name: "Bash"))
        XCTAssertEqual(row.command, "npm test -- busqueda")
        XCTAssertEqual(row.prompt, "$ npm test -- busqueda")
        XCTAssertEqual(row.state, .succeeded)
        XCTAssertNil(row.result.failureText)
        XCTAssertNil(row.result.lastLines)
        XCTAssertEqual(row.result.text, "line 1\nline 2\nline 3")
        XCTAssertTrue(row.opens)
        XCTAssertFalse(row.opensByDefault, "a command that succeeded starts closed")
    }

    func testACommandThatExitsWithTwo() {
        let row = command(exitCode: 2, success: false)
        XCTAssertEqual(row.result.failureText, L10n.threadExitCode(code: 2))
        XCTAssertEqual(row.state, .failed)
        XCTAssertTrue(row.opensByDefault, "a command that fails starts open")
    }

    func testACommandEndedByASignal() {
        let row = command(exitCode: nil, signal: "SIGTERM", success: false)
        XCTAssertEqual(row.result.failureText, L10n.threadExitSignal(signal: "SIGTERM"))
    }

    func testACommandWithoutAnExitCodeSaysNothing() {
        // Claude Code gives no exit code.
        let row = command(exitCode: nil)
        XCTAssertNil(row.result.failureText)
        XCTAssertTrue(row.opens)
    }

    func testACutOutputSaysItsLastLines() {
        let row = command(exitCode: 0, truncated: true)
        XCTAssertEqual(row.result.lastLines, L10n.threadOutputLastLines(count: 40))
    }

    func testACommandWithoutOutputDoesNotOpen() {
        let row = command(output: false)
        XCTAssertFalse(row.opens)
        XCTAssertFalse(row.opensByDefault)
        XCTAssertNil(row.result.failureText)
        XCTAssertNil(row.result.text)
    }

    func testStepClockUsesOnlyRunningCalls() throws {
        let running = ChatThreadStep.tool(step(call("x", name: "Bash", kind: .execute, complete: false)))
        let start = try XCTUnwrap(running.runningSince)
        XCTAssertNil(ThreadFormat.stepDuration(start: start, now: start.addingTimeInterval(9.999)))
        XCTAssertEqual(ThreadFormat.stepDuration(start: start, now: start.addingTimeInterval(10)), "10 s")
        XCTAssertEqual(ThreadFormat.stepDuration(start: start, now: start.addingTimeInterval(11)), "11 s")
        XCTAssertNil(ChatThreadStep.tool(step(call("y", name: "Bash", kind: .execute))).runningSince)
    }

    func testACommandRunningAndAnACPOne() {
        let running = ThreadCommandRow(step(call("x1", name: "npm install --save-dev msw", kind: .execute, complete: false,
                                                 durationMs: 100)))
        XCTAssertEqual(running.look.verb, L10n.threadStepRunning)
        XCTAssertEqual(running.state, .running)
        // An ACP agent's title is its command.
        XCTAssertEqual(running.command, "npm install --save-dev msw")
    }

    // MARK: - Other steps and answered permissions

    func testOtherStepsDoNotOpenAndKeepTodaysText() {
        let delete = ThreadToolRow(step(call("d1", name: "Delete", kind: .delete,
                                             locations: [ThreadLocation(path: "src/old.ts")])))
        XCTAssertEqual(delete.look.verb, L10n.threadStepDeleted)
        XCTAssertEqual(delete.object, "old.ts")
        let fetch = ThreadToolRow(step(call("f1", name: "WebFetch", kind: .fetch, durationMs: 1_500,
                                            subject: "https://example.com/docs")))
        XCTAssertEqual(fetch.object, "https://example.com/docs")
        let old = call("o1", name: "Bash", kind: nil, inputJSON: #"{"command":"ls -la"}"#)
        let oldRow = ThreadToolRow(step(old))
        XCTAssertEqual(oldRow.look, ThreadStepLook(icon: "terminal", verb: nil, name: "Bash"))
        XCTAssertEqual(oldRow.object, "ls -la")
        XCTAssertEqual(ThreadStepRow(.tool(step(old))), .tool(oldRow))
        let failedRead = ThreadToolRow(step(call("r9", name: "Read", kind: .read, success: false,
                                                 locations: [ThreadLocation(path: "src/missing.ts")])))
        XCTAssertEqual(failedRead.state, .failed)
        XCTAssertEqual(failedRead.object, "missing.ts")
    }

    func testAnAnsweredPermissionShowsTheOptionChosen() {
        let options = [
            PermissionChoice(optionId: "once", kind: .allowOnce, name: "Permitir una vez"),
            PermissionChoice(optionId: "always", kind: .allowAlways, name: "Permitir siempre «npm install»"),
            PermissionChoice(optionId: "no", kind: .rejectOnce),
            PermissionChoice(optionId: "custom", kind: .unknown("custom"), name: "Review"),
        ]
        func answered(_ outcome: ThreadPermission.Outcome?, _ optionId: String?) -> ThreadPermission {
            ThreadPermission(requestId: "r-x1", tool: "Bash", toolUseId: "x1", message: "npm install --save-dev msw", options: options,
                             outcome: outcome, optionId: optionId)
        }
        XCTAssertEqual(ThreadPermissionAnswer.text(of: answered(.allowedAlways, "always")), L10n.always)
        XCTAssertEqual(ThreadPermissionAnswer.text(of: answered(.denied, "no")), L10n.deny)
        XCTAssertEqual(ThreadPermissionAnswer.text(of: answered(.allowed, nil)), L10n.allow)
        XCTAssertEqual(ThreadPermissionAnswer.text(of: answered(.allowedAlways, nil)), L10n.always)
        XCTAssertEqual(ThreadPermissionAnswer.text(of: answered(.allowed, "custom")), "Review")
        XCTAssertNil(ThreadPermissionAnswer.text(of: answered(.closed, nil)))

        let permission = thread("p1", .permission(answered(.allowed, "once")))
        let command = ThreadCommandRow(step(call("x1", name: "npm install --save-dev msw", kind: .execute), permission: permission))
        XCTAssertEqual(command.answer, L10n.allow)
        let alone = ThreadToolRow(answered: thread("p2", .permission(answered(.denied, "no"))))
        XCTAssertEqual(alone.object, "npm install --save-dev msw")
        XCTAssertEqual(alone.state, .failed)
        XCTAssertEqual(alone.answer, L10n.deny)
        XCTAssertEqual(alone.look.icon, "terminal")
    }

    func testThinkingKeepsTheCardAndClockUntilTheDurationArrives() throws {
        let first = call("a", kind: .execute)
        let second = call("b", kind: .execute)
        for duration in [nil, 0, 2000] as [Int?] {
            let item = thread("th", .thought(ThreadThought(text: "hidden", durationMs: duration)))
            let sections = ThreadSection.compose(ChatThread.blocks(of: [first, item, second], working: true))
            XCTAssertEqual(sections.map(\.id), ["steps-a"])
            let meta = try XCTUnwrap(sections.first?.footer)
            let label = ThreadTurnLine(meta, now: Self.start.addingTimeInterval(64)).text
            XCTAssertEqual(label, duration == nil ? L10n.threadThinking(duration: "1 min 4 s") : L10n.threadWorking(duration: "1 min 4 s"))
        }
    }

    // MARK: - Plan bar

    private let entries1 = [
        ThreadPlanEntry(content: "Localizar la consulta de búsqueda", status: .completed),
        ThreadPlanEntry(content: "Paginar el endpoint con cursor", status: .inProgress, priority: "high"),
        ThreadPlanEntry(content: "Añadir una prueba", status: .pending, priority: "low"),
    ]
    private let entries2 = [
        ThreadPlanEntry(content: "Localizar la consulta de búsqueda", status: .completed),
        ThreadPlanEntry(content: "Paginar el endpoint con cursor", status: .completed, priority: "high"),
        ThreadPlanEntry(content: "Añadir una prueba", status: .inProgress, priority: "low"),
    ]

    private func user(_ id: String) -> ChatMessage {
        ChatMessage(id: id, text: "Pagínala", type: .user, timestamp: Self.start)
    }

    func testThePlanBarChangesInPlaceWithEachRevision() throws {
        var messages = [user("u1"), thread("plan-1", .plan(entries1))]
        let first = try XCTUnwrap(ThreadPlanBar.of(messages, working: true))
        XCTAssertEqual(first.id, "plan-1")
        XCTAssertEqual(first.title, L10n.threadPlanTitle)
        XCTAssertEqual(first.progress, L10n.threadPlanProgress(done: 1, total: 3))
        XCTAssertEqual(first.fraction, 1.0 / 3.0, accuracy: 0.0001)
        XCTAssertEqual(first.current, "Paginar el endpoint con cursor")
        XCTAssertEqual(first.entries.map(\.state), [.done, .inProgress, .pending])
        XCTAssertEqual(first.entries.map(\.stateLabel), [L10n.toolSucceeded, L10n.toolRunning, L10n.pending])
        XCTAssertEqual(first.entries.map(\.priority), [nil, L10n.threadPlanHighPriority, nil])

        // The next revision replaces the row in place, under the same id.
        messages[1] = thread("plan-1", .plan(entries2))
        let second = try XCTUnwrap(ThreadPlanBar.of(messages, working: true))
        XCTAssertEqual(second.id, "plan-1")
        XCTAssertEqual(second.done, 2)
        XCTAssertEqual(second.current, "Añadir una prueba")
    }

    func testAnotherTurnHasNoPlanOfTheFormer() throws {
        let messages = [user("u1"), thread("plan-1", .plan(entries1)), ChatMessage(text: "Listo", isUser: false, timestamp: Self.start),
                        user("u2")]
        XCTAssertNil(ThreadPlanBar.of(messages, working: true))
        let withItsOwn = messages + [thread("plan-2", .plan(entries2))]
        XCTAssertEqual(try XCTUnwrap(ThreadPlanBar.of(withItsOwn, working: true)).id, "plan-2")
    }

    func testAFinishedTurnHasNoPlanBar() {
        XCTAssertNil(ThreadPlanBar.of([user("u1"), thread("plan-1", .plan(entries2))], working: false))
        XCTAssertNil(ThreadPlanBar.of([], working: true))
    }

    func testAStatusThisAppDoesNotKnowIsPendingWithItsOwnName() throws {
        let entries = [ThreadPlanEntry(content: "Revisar", status: .other("blocked"), priority: "urgent")]
        let bar = try XCTUnwrap(ThreadPlanBar.of([user("u1"), thread("plan-1", .plan(entries))], working: true))
        XCTAssertEqual(bar.entries.map(\.state), [.pending])
        XCTAssertEqual(bar.entries.map(\.stateLabel), ["blocked"])
        XCTAssertEqual(bar.entries.map(\.priority), [nil], "only «high» is named")
        XCTAssertNil(bar.current)
        XCTAssertEqual(bar.progress, L10n.threadPlanProgress(done: 0, total: 1))

        let empty = try XCTUnwrap(ThreadPlanBar.of([user("u1"), thread("plan-1", .plan([]))], working: true))
        XCTAssertEqual(empty.total, 0)
        XCTAssertEqual(empty.fraction, 0)
    }

    /// Where the bar is mounted: the session gives it while its turn works, also while a
    /// permission waits, and not once the turn ends.
    @MainActor
    func testTheSessionGivesThePlanBarWhileItsTurnWorks() throws {
        var snapshot = SessionSnapshot(id: UUID())
        snapshot.messages = [user("u1"), thread("plan-1", .plan(entries1))]
        snapshot.isThinking = true
        let session = ObservedSession(id: snapshot.id)
        session.sync(from: snapshot)
        XCTAssertEqual(session.planBar, ThreadPlanBar.of(snapshot.messages, working: true))
        XCTAssertEqual(try XCTUnwrap(session.planBar).id, "plan-1")

        snapshot.isWaitingPermission = true
        snapshot.pendingPermissionTool = "npm test"
        session.sync(from: snapshot)
        XCTAssertEqual(try XCTUnwrap(session.planBar).done, 1, "a permission does not end the turn")

        snapshot.messages[1] = thread("plan-1", .plan(entries2))
        session.sync(from: snapshot)
        XCTAssertEqual(try XCTUnwrap(session.planBar).done, 2, "the next revision, in place")

        snapshot.isWaitingPermission = false
        snapshot.pendingPermissionTool = nil
        snapshot.isThinking = false
        session.sync(from: snapshot)
        XCTAssertNil(session.planBar, "the turn ended")
    }

    // MARK: - The turn's line

    func testTheLineOfAFinishedTurn() {
        let end = Self.start.addingTimeInterval(4 * 60 + 2)
        let meta = ChatThreadTurnMeta(id: "meta-u1", start: Self.start, end: end, steps: 9, working: false, thinking: false)
        var formatter = Date.FormatStyle(date: .omitted, time: .shortened)
        formatter.timeZone = TimeZone(identifier: "Europe/Madrid")!
        formatter.locale = Locale(identifier: "es_ES")
        let line = ThreadTurnLine(meta, now: end.addingTimeInterval(3600), time: { $0.formatted(formatter) })
        XCTAssertFalse(line.isWorking)
        XCTAssertEqual(line.text, L10n.threadTurnMeta(range: "\(Self.start.formatted(formatter))–\(end.formatted(formatter))",
                                                      duration: "4 min", count: 9))
        // Within one minute, one time.
        let short = ChatThreadTurnMeta(id: "m", start: Self.start, end: Self.start.addingTimeInterval(5), steps: 1, working: false, thinking: false)
        XCTAssertEqual(ThreadTurnLine(short, now: Self.start, time: { _ in "9:33" }).text,
                       L10n.threadTurnMeta(range: "9:33", duration: "5 s", count: 1))
    }

    func testTheLineOfTheTurnInCourseCountsWithTheClock() {
        let meta = ChatThreadTurnMeta(id: "meta-u1", start: Self.start, end: Self.start, steps: 3, working: true, thinking: false)
        let line = ThreadTurnLine(meta, now: Self.start.addingTimeInterval(64))
        XCTAssertTrue(line.isWorking)
        XCTAssertEqual(line.text, L10n.threadWorking(duration: "1 min 4 s"))
        XCTAssertEqual(ThreadTurnLine(meta, now: Self.start.addingTimeInterval(65)).text,
                       L10n.threadWorking(duration: "1 min 5 s"))
        XCTAssertEqual(ThreadTurnLine(meta, now: Self.start).text, L10n.threadWorking(duration: "1 s"))
    }

    /// The same entries as the desktop's «the formats» and Android's
    /// durationsAndRangesAreWrittenAsApplesAre: the three apps write a duration alike.
    func testDurations() {
        let cases: [(Int, Bool, String)] = [
            (400, false, "<1 s"),
            (6_000, false, "6 s"),
            (64_000, false, "1 min 4 s"),
            (120_000, false, "2 min"),
            (3_600_000, false, "1 h"),
            (3_720_000, false, "1 h 2 min"),
            (260_000, true, "4 min"),
            (45_000, true, "45 s"),
            (90_000, true, "2 min"),
        ]
        for (milliseconds, rounded, shown) in cases {
            XCTAssertEqual(ThreadFormat.duration(milliseconds: milliseconds, rounded: rounded), shown, "\(milliseconds) ms")
        }
    }

    // MARK: - The user's delivery mark

    func testOnlyWhatHasSomethingToSayGetsAMark() {
        XCTAssertNil(ThreadDeliveryMark(.sending))
        XCTAssertNil(ThreadDeliveryMark(.sent))
        XCTAssertNil(ThreadDeliveryMark(.delivered))
        XCTAssertEqual(ThreadDeliveryMark(.queued)?.text, L10n.messageQueued)
        XCTAssertEqual(ThreadDeliveryMark(.failed)?.text, L10n.messageNotSent)
        XCTAssertEqual(ThreadDeliveryMark(.failed)?.retryTitle, L10n.retry)
        XCTAssertEqual(ThreadDeliveryMark(.cancelled)?.text, L10n.chatImageNotDelivered)
        XCTAssertNil(ThreadDeliveryMark(.queued)?.retryTitle)
        XCTAssertNil(ThreadDeliveryMark(.cancelled)?.retryTitle)
    }

    // MARK: - The permission card's texts

    func testThePermissionCardsTitleByKind() {
        let permission = thread("p1", .permission(ThreadPermission(requestId: "r-x1", tool: "Bash", toolUseId: "x1",
                                                                   message: "npm install --save-dev msw")))
        let run = ThreadPermissionPrompt(ChatThreadPendingPermission(
            permission: permission, call: call("x1", name: "Bash", kind: .execute, complete: false,
                                               subject: "npm install --save-dev msw")))
        XCTAssertEqual(run.title, L10n.threadPermissionRunCommand)
        XCTAssertEqual(run.command, "npm install --save-dev msw")
        XCTAssertNil(run.diff)

        let edit = ThreadPermissionPrompt(ChatThreadPendingPermission(
            permission: permission, call: call("e1", name: "Edit", kind: .edit, complete: false, diff: Self.twoHunks)))
        XCTAssertEqual(edit.title, L10n.threadPermissionEditFile)
        XCTAssertEqual(edit.diff, Self.twoHunks)

        let newFile = AgentDiffData(filePath: "a.ts", isNewFile: true, hunks: Self.twoHunks.hunks)
        let create = ThreadPermissionPrompt(ChatThreadPendingPermission(
            permission: permission, call: call("e2", name: "Write", kind: .edit, complete: false, diff: newFile)))
        XCTAssertEqual(create.title, L10n.threadPermissionCreateFile)

        let other = ThreadPermissionPrompt(ChatThreadPendingPermission(permission: permission, call: nil))
        XCTAssertEqual(other.title, L10n.permissionRequired)
        XCTAssertEqual(other.tool, "Bash")
        XCTAssertEqual(other.message, "npm install --save-dev msw")
        XCTAssertNil(other.command)
    }

    func testTheDisclosureLabel() {
        XCTAssertEqual(ThreadFormat.disclosureLabel(isOpen: false), L10n.showDetails)
        XCTAssertEqual(ThreadFormat.disclosureLabel(isOpen: true), L10n.hideDetails)
    }
}
