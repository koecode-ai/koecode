// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI
import XCTest
@testable import KoeCode

/// What the Plan tab's table draws of a plan's steps: its layout by its width, the words and the
/// colours of each row, the one activity indicator, and nothing read from the engine for it. What
/// each step is, its counts and its times are the common table's (`PlanTableCasesTests`).
@MainActor
final class PlanStepTableTests: XCTestCase {
    private typealias Fixture = PlanStepFixture
    private typealias Number = PlanStepFixture.Number
    private typealias Piece = PlanStepRowText.Piece

    private func tree(_ moment: Fixture.Moment, owner: PlanOwnerKind? = nil,
                      change: (inout [PlanStep]) -> Void = { _ in }) throws -> PlanStepTree {
        var wire = Fixture.plan(moment)
        wire.run?.owner = owner
        change(&wire.steps!)
        return try XCTUnwrap(EnginePlanWire.plan(wire)).stepTree
    }

    private func pieces(_ number: Number, in tree: PlanStepTree) throws -> [Piece] {
        try XCTUnwrap(tree.node(Fixture.id(number))?.rowText).pieces
    }

    func testModelColumnMeasuresTheWidestVisibleLabel() throws {
        let names = ["GPT-6.3 Astra", "Opus 5.5", "Predeterminado", "GPT-6.3 Astra Extended"]
        let steps = names.enumerated().map { index, model in
            var step = PlanStep(id: UUID().uuidString, number: Int64(index + 1), title: "Step", kind: .work,
                                mode: .serial, dependsOn: [], checkpoint: false, planner: false, workspace: false, auto: false)
            step.launch = PlanStepLaunch(agent: "codex", model: model)
            return step
        }
        let expected = names.map { NSHostingView(rootView: Text($0).font(.callout).fixedSize()).fittingSize.width }.max()!
        let measured = expectation(description: "The table reports the model width")
        measured.assertForOverFulfill = false
        let table = PlanStepTable(tree: PlanStepTree(steps), catalog: .init()) { _ in }
            .onPreferenceChange(PlanStepWidths.self) { widths in
                guard widths.model > 0 else { return }
                XCTAssertEqual(widths.model, expected, accuracy: 1)
                measured.fulfill()
            }
        let host = NSHostingView(rootView: table.frame(width: 1100))
        host.frame = NSRect(x: 0, y: 0, width: 1100, height: 300)
        host.layoutSubtreeIfNeeded()
        withExtendedLifetime(host) { wait(for: [measured], timeout: 2) }
    }

    func testReadyStatusCanMeasureBeforeTheFirstColumnWidthArrives() {
        let initial = PlanStepWidths().fitting(700, layout: .medium)
        XCTAssertNil(initial.statusFrame)
        let label = Text(L10n.planStepState(.ready, reason: .load)).font(.callout).fixedSize()
        let width = NSHostingView(rootView: label).fittingSize.width + 24
        let measured = PlanStepWidths(status: width).fitting(700, layout: .medium)
        XCTAssertEqual(measured.statusFrame, width)
    }

    func testLongStatusKeepsItsWidthWhenTheModelMustTruncate() {
        let label = Text("No pasa · 2 bloqueantes · 1 nota").font(.callout).fixedSize()
        let status = NSHostingView(rootView: label).fittingSize.width + 24
        let measured = PlanStepWidths(model: 1200, status: status)
        let constrained = measured.fitting(864, layout: .wide)
        XCTAssertEqual(constrained.status, status)
        XCTAssertGreaterThan(constrained.model, 0)
        XCTAssertLessThan(constrained.model, measured.model)
        XCTAssertEqual(measured.fitting(560, layout: .medium).status, status)
    }

    func testTheLayoutIsChosenByTheWidthOfTheTable() {
        for (width, layout) in [(320, .narrow), (559, .narrow), (559.5, .narrow), (560, .medium), (863, .medium), (864, .wide),
                                (1400, .wide)] as [(CGFloat, PlanStepTableLayout)] {
            XCTAssertEqual(PlanStepTableLayout(width: width), layout, "\(width)")
        }
    }

    /// One indicator per thing at work: the rows of the steps an agent works on, and no other. A
    /// split construction, the blocks and the parallel step say how far they are.
    func testOnlyTheStepsAnAgentWorksOnHaveAnActivityIndicator() throws {
        /// The receipt split by its own agent into two pieces at work.
        let split: (inout [PlanStep]) -> Void = { steps in
            for number in [Int64(21), 22] {
                var piece = PlanStep(id: "00000000-0000-1000-8000-0000000000\(number)", number: number, title: "Pieza \(number)",
                                     kind: .work, mode: .serial, dependsOn: [], checkpoint: false, planner: false,
                                     workspace: false, auto: false)
                piece.parentID = Fixture.id(.receipt)
                piece.addedBy = Fixture.id(.receipt)
                piece.status = .running
                piece.startedAt = Fixture.launchedAt
                steps.append(piece)
            }
        }
        let running = try tree(.running, change: split)
        XCTAssertEqual(running.nodes.filter(\.isAtWork).map(\.step.number), [21, 22, 7])
        XCTAssertEqual(running.node(Fixture.id(.receipt))?.rowClass, .split)
        XCTAssertEqual(try pieces(.receipt, in: running), [Piece(text: L10n.planPiecesProgress(done: 0, total: 2))])
        XCTAssertEqual(running.pulse.working, 3)

        let paused = try tree(.paused, change: split)
        XCTAssertTrue(paused.nodes.allSatisfy { !$0.isAtWork }, "nothing turns in a paused plan")
        XCTAssertEqual(paused.node("00000000-0000-1000-8000-000000000021")?.rowText?.pieces, [Piece(text: L10n.planStatus(.paused))])
        XCTAssertTrue(try XCTUnwrap(paused.node(Fixture.id(.receipt))?.rowText).text.lowercased()
            .contains(L10n.planStatus(.paused).lowercased()))
    }

    func testARowSaysWhomItWaitsForAndOnlyThePersonsIsOrange() throws {
        let mine = [Piece(text: L10n.planStepWaitsPerson, tone: .waiting)]
        let block = L10n.threadPlanProgress(done: 3, total: 6)
        let asked = try tree(.question, owner: .user)
        XCTAssertEqual(try pieces(.receipt, in: asked), mine)
        XCTAssertEqual(try pieces(.block, in: asked),
                       [Piece(text: block), Piece(text: L10n.planMidLine(L10n.planStepWaitsPerson), tone: .waiting)])
        XCTAssertNil(try XCTUnwrap(asked.node(Fixture.id(.build))).rowText, "a parallel step is a label")

        let koes = try tree(.question, owner: .koe)
        XCTAssertEqual(try pieces(.receipt, in: koes), [Piece(text: L10n.planStepWaitsKoe)])
        XCTAssertEqual(try pieces(.block, in: koes), [Piece(text: block)], "nor in the block's row")
        for node in koes.nodes {
            XCTAssertFalse(node.rowText?.pieces.contains { $0.tone == .waiting } ?? false, node.step.title)
        }

        XCTAssertEqual(try pieces(.contract, in: tree(.contract)), [Piece(text: L10n.planStepWaitsApproval, tone: .waiting)])
        XCTAssertEqual(try pieces(.receipt, in: tree(.changedContract)), [Piece(text: L10n.planStepWaitsApproval, tone: .waiting)])
        for moment in Fixture.Moment.stops where ![.contract, .changedContract, .rounds].contains(moment) {
            XCTAssertEqual(try pieces(XCTUnwrap(Fixture.stopped(at: moment)), in: tree(moment)), mine, "\(moment)")
        }
    }

    func testAReviewSaysItsVerdictAndWhatItFound() throws {
        XCTAssertEqual(try pieces(.review, in: tree(.reviewed)),
                       [Piece(text: L10n.planReviewPassed, tone: .good), Piece(text: L10n.planFindingsNotes(count: 2)),
                        Piece(text: L10n.planFindingsPreexisting(count: 1))])
        XCTAssertEqual(try pieces(.review, in: tree(.rounds)),
                       [Piece(text: L10n.planReviewNotPassed, tone: .bad), Piece(text: L10n.planFindingsBlocking(count: 2)),
                        Piece(text: L10n.planFindingsNotes(count: 1)),
                        Piece(text: L10n.planMidLine(L10n.planStepWaitsPerson), tone: .waiting)])
        XCTAssertEqual(try pieces(.review, in: tree(.outdated)), [Piece(text: L10n.planReviewOutdated)], "neither passed nor not")
        // Being judged again, its findings are those of the verdict before: it is at work.
        let again = try tree(.rounds) { steps in
            steps[7].stop = nil
            steps[7].status = .running
        }
        XCTAssertEqual(try pieces(.review, in: again), [Piece(text: L10n.planStepState(.working))])
    }

    /// On a phone's width what the icon already says is not written: a done step has no third line.
    func testOnlyWhatTheIconDoesNotSayIsWrittenOnAPhone() throws {
        let tree = try tree(.question)
        XCTAssertEqual(tree.node(Fixture.id(.checkout))?.rowText?.repeatsIcon, true)
        XCTAssertEqual(tree.node(Fixture.id(.docs))?.rowText?.repeatsIcon, true)
        XCTAssertEqual(tree.node(Fixture.id(.receipt))?.rowText?.repeatsIcon, false)
        XCTAssertEqual(tree.node(Fixture.id(.block))?.rowText?.repeatsIcon, false)
        XCTAssertEqual(try self.tree(.paused).node(Fixture.id(.receipt))?.rowText?.repeatsIcon, false)
    }

    /// The whole tab drawn, with every block unfolded and judged reviews among its rows, reads no
    /// step in full: what a row says is in the plan's list.
    func testDrawingTheTableReadsNoStep() async throws {
        var read = 0
        let plan = try XCTUnwrap(EnginePlanWire.plan(Fixture.plan(.reviewed)))
        let data = PlanBoardData(plans: [plan], overlaps: { _ in [] }, stepDetail: { _, _ in
            read += 1
            throw CancellationError()
        })
        var opened: [String] = []
        let table = PlanStepTable(tree: plan.stepTree, selected: Fixture.id(.receipt), catalog: data.catalog) { opened.append($0) }
        for (view, name) in [(AnyView(PlanTabView(data: data, actions: .captures, selection: .constant(nil), openStep: .constant(nil))), "tab"),
                             (AnyView(table), "table")] {
            let host = NSHostingView(rootView: view.frame(width: 1100))
            host.frame = NSRect(x: 0, y: 0, width: 1100, height: 800)
            host.layoutSubtreeIfNeeded()
            try await Task.sleep(for: .milliseconds(50))
            XCTAssertGreaterThan(host.fittingSize.height, 100, name)
        }
        XCTAssertEqual(read, 0)
        XCTAssertTrue(opened.isEmpty)
    }

    func testAnAgentIsNamedByTheEnginesCatalogue() {
        let data = PlanBoardData(plans: [], overlaps: { _ in [] })
        XCTAssertEqual(data.agentName("claude_code"), "Claude Code")
        XCTAssertEqual(data.agentName("my-agent"), "my-agent", "an agent only the catalogue can name")
    }

    /// The long plan of the captures is as long as it says, and none of its steps is lost.
    func testALongPlanLosesNoStep() throws {
        for moment in PlanLongFixture.Moment.allCases {
            let wire = PlanLongFixture.plan(moment)
            let tree = try XCTUnwrap(EnginePlanWire.plan(wire)).stepTree
            var folding = PlanStepFolding()
            folding.unfoldAll(tree)
            XCTAssertGreaterThan(wire.steps?.count ?? 0, 40)
            XCTAssertEqual(Set(folding.rows(of: tree).map(\.step.number)), Set((wire.steps ?? []).map(\.number)))
        }
    }
}
