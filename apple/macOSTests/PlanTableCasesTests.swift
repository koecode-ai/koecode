// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The common table of the Plan tab's steps (`../assets/plan-table/cases.json`, read where it is,
/// never copied) against `PlanStepTree` and what its rows say.
final class PlanTableCasesTests: XCTestCase {
    /// How many cases of each group the table has: removing one fails here, and adding one is a
    /// change every app's test takes in the same commit.
    private static let counts = ["rows": 13, "folding": 13, "times": 30, "waits": 9, "agents": 15, "models": 10]

    func testTheTableHasEveryCaseItHad() throws {
        let table = try Table.read()
        XCTAssertEqual(table.version, 1)
        XCTAssertEqual(["rows": table.rows.count, "folding": table.folding.count, "times": table.times.count,
                        "waits": table.waits.count, "agents": table.agents.count, "models": table.models.count], Self.counts)
        for names in [table.rows.map(\.name), table.folding.map(\.name), table.times.map(\.name), table.waits.map(\.name),
                      table.agents.map(\.name), table.models.map(\.model)] {
            XCTAssertEqual(Set(names).count, names.count, "a case named twice: \(names)")
        }
    }

    func testRows() throws {
        let table = try Table.read()
        for row in table.rows {
            let listed = try XCTUnwrap(table.plans[row.plan], row.plan)
            let plan = try plan(status: row.status ?? listed.status, owner: row.owner, steps: listed.steps)
            let tree = plan.stepTree
            XCTAssertEqual(tree.nodes.map(Table.Row.init), row.rows, row.name)
            XCTAssertEqual(tree.nodes.count, listed.steps.count, "\(row.name): no step is lost")
            XCTAssertEqual([tree.size.steps, tree.size.blocks], [row.steps, row.blocks], row.name)
            XCTAssertEqual(tree.pulse.waiting, row.waiting, row.name)
            XCTAssertEqual(tree.pulse.working, row.working, row.name)
            XCTAssertEqual([plan].stepsWaitingForPerson, row.waiting, row.name)
        }
    }

    func testFolding() throws {
        let table = try Table.read()
        for row in table.folding {
            func listed(_ name: String) throws -> PlanStepTree {
                let wire = try XCTUnwrap(table.plans[name], name)
                return try plan(status: wire.status, owner: nil, steps: wire.steps).stepTree
            }
            var tree = try listed(row.plan)
            var folding = PlanStepFolding()
            for act in row.do {
                let node = tree.nodes.first { $0.step.number == act.number }
                switch act.op {
                case "reveal": folding.reveal(try XCTUnwrap(node, row.name).id, in: tree)
                case "toggle": folding.toggle(try XCTUnwrap(node, row.name))
                case "unfold_all": folding.unfoldAll(tree)
                case "fold_all": folding.foldAll(tree)
                case "change": tree = try listed(XCTUnwrap(act.plan, row.name))
                default: XCTFail("\(row.name): unknown op \(act.op)")
                }
            }
            XCTAssertEqual(folding.rows(of: tree).map(\.step.number), row.visible, row.name)
            XCTAssertEqual(folding.isAllUnfolded(tree), row.allUnfolded, row.name)
        }
    }

    func testTimes() throws {
        for row in try Table.read().times {
            let now = Date(timeIntervalSince1970: TimeInterval(row.now) / 1000)
            let elapsed: PlanElapsed?
            if let steps = row.steps {
                let tree = try plan(status: row.status, owner: row.owner, steps: steps).stepTree
                let node = try XCTUnwrap(tree.nodes.first { $0.step.number == row.number }, row.name)
                elapsed = node.elapsed(at: now)
                XCTAssertEqual(node.took.map(PlanDuration.text), row.took, row.name)
            } else {
                elapsed = try plan(status: row.status, owner: row.owner, steps: [], startedAt: row.startedAt,
                                   finishedAt: row.finishedAt).elapsed(at: now)
            }
            let says: String? = switch elapsed {
            case .took: "took"
            case .going: "going"
            case .waiting: "waiting"
            case nil: nil
            }
            XCTAssertEqual(says, row.says, row.name)
            XCTAssertEqual(elapsed.map { PlanDuration.text($0.duration) }, row.duration, row.name)
        }
    }

    func testWhomAStopWaitsFor() throws {
        for row in try Table.read().waits {
            let plan = try plan(status: row.status, owner: row.owner, steps: [])
            XCTAssertEqual(plan.stopsWaitFor?.rawValue, row.waits, row.name)
        }
    }

    func testAgentsAndModels() throws {
        let table = try Table.read()
        let options = table.models.filter { $0.model != $0.name }.map { PlanModelOption(value: $0.model, displayName: $0.name) }
        let catalog = EngineAgentCatalogList(agents: [
            CatalogAgent(id: "claude_code", name: "Claude Code", provider: .claudeCode, origin: .included,
                         installed: true, login: .ok, permissionModes: [], defaultPermissionMode: .default,
                         autoKind: .classifier, models: options + [PlanModelOption(value: "opus", displayName: "Latest")])
        ])
        var pending = try XCTUnwrap(table.agents.flatMap(\.steps).first { $0.launch?.model == "opus" })
        pending.usage = nil
        pending.metrics = nil
        pending.status = .pending
        pending.startedAt = nil
        pending.finishedAt = nil
        let upcoming = try plan(status: "running", owner: nil, steps: [pending]).stepTree
        XCTAssertEqual(PlanStepAgent(try XCTUnwrap(upcoming.nodes.first), catalog: catalog)?.shownModel, "Latest")
        let usage = SessionTokenUsage(model: "opus")
        XCTAssertEqual(usage.forDisplay(in: catalog, agent: "claude_code").model, "Latest")
        XCTAssertEqual(usage.model, "opus")
        XCTAssertEqual(catalog.modelName("opus", agent: "claude_code"), "Latest")
        XCTAssertEqual(catalog.modelName("opus", agent: "other"), "opus")
        for row in table.agents {
            let tree = try plan(status: "running", owner: nil, steps: row.steps).stepTree
            let agent = PlanStepAgent(try XCTUnwrap(tree.nodes.first { $0.step.number == row.number }, row.name), catalog: catalog)
            XCTAssertEqual(agent?.id, row.agent, row.name)
            XCTAssertEqual(agent?.launched, row.launched, row.name)
            XCTAssertEqual(agent?.model, row.model, row.name)
            XCTAssertEqual(agent?.isPlanned ?? false, row.planned_agent ?? false, row.name)
            XCTAssertEqual(agent?.modelIsPlanned ?? false, row.planned_model ?? false, row.name)
            XCTAssertEqual(agent?.shownModel, row.model ?? (row.planned_model == true ? L10n.modelDefault : nil), row.name)
        }
        for row in table.models {
            XCTAssertEqual(EngineAgentCatalogList().modelName(row.model, agent: "claude_code"), row.model)
        }
    }

    /// The app's plan of what a case gives, through the app's own reading of KoeWire's.
    private func plan(status: String, owner: String?, steps: [PlanStep], startedAt: Int64? = nil,
                      finishedAt: Int64? = nil) throws -> KoeCode.Plan {
        var wire = KoeWire.Plan(id: "00000000-0000-1000-8000-00000000a001", projectID: "00000000-0000-1000-8000-00000000b001",
                                  number: 1, title: "", goal: "", status: KoeWire.PlanStatus(rawValue: status),
                                  createdAt: 0)
        wire.steps = steps
        wire.startedAt = startedAt
        wire.finishedAt = finishedAt
        wire.run = KoeWire.PlanRunInfo(branch: "plan/a", worktrees: [])
        wire.run?.owner = owner.map(PlanOwnerKind.init(rawValue:))
        return try XCTUnwrap(EnginePlanWire.plan(wire), status)
    }
}

// MARK: - Reading the table

private struct Table: Decodable {
    struct Listed: Decodable {
        let status: String
        let steps: [PlanStep]
    }

    struct Row: Decodable, Equatable {
        let number: Int64
        let `class`: String
        let type: String
        let depth: Int
        let state: String
        var done: Int?
        var total: Int?
        var waits: String?

        init(_ node: PlanStepTree.Node) {
            number = node.step.number
            self.class = node.rowClass.rawValue
            depth = node.depth
            type = switch node.type {
            case .work: "work"
            case .contract: "contract"
            case .review: "review"
            case .planner: "planner"
            case .build: "build"
            case .fix: "fix"
            case .block: "block"
            case .parallel: "parallel"
            case .other(let name): name
            }
            state = switch node.state {
            case .done: "done"
            case .skipped: "skipped"
            case .ready: "ready"
            case .pending: "pending"
            case .working: "working"
            case .underway: "underway"
            case .paused: "paused"
            case .stopped: "stopped"
            case .other(let name): name
            }
            done = node.progress?.done
            total = node.progress?.total
            waits = node.waitsFor?.rawValue
        }
    }

    struct RowsCase: Decodable {
        let name, plan: String
        let status, owner: String?
        let steps, blocks, waiting, working: Int
        let rows: [Row]
    }

    struct FoldingCase: Decodable {
        struct Act: Decodable {
            let op: String
            let number: Int64?
            let plan: String?
        }

        let name, plan: String
        let `do`: [Act]
        let visible: [Int64]
        let allUnfolded: Bool
        enum CodingKeys: String, CodingKey { case name, plan, `do`, visible, allUnfolded = "all_unfolded" }
    }

    struct TimeCase: Decodable {
        let name, status: String
        let owner: String?
        let steps: [PlanStep]?
        let number, startedAt, finishedAt: Int64?
        let now: Int64
        let says, duration, took: String?
        enum CodingKeys: String, CodingKey {
            case name, status, owner, steps, number, startedAt = "started_at", finishedAt = "finished_at", now, says, duration, took
        }
    }

    struct WaitsCase: Decodable {
        let name, status: String
        let owner, waits: String?
    }

    struct AgentCase: Decodable {
        let name: String
        let steps: [PlanStep]
        let number: Int64
        let agent, model: String?
        let launched: Int?
        let planned_agent, planned_model: Bool?
    }

    struct ModelCase: Decodable { let model, name: String }

    let version: Int
    let plans: [String: Listed]
    let rows: [RowsCase]
    let folding: [FoldingCase]
    let times: [TimeCase]
    let waits: [WaitsCase]
    let agents: [AgentCase]
    let models: [ModelCase]

    static func read() throws -> Table {
        let file = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .appendingPathComponent("assets/plan-table/cases.json")
        return try JSONDecoder().decode(Table.self, from: Data(contentsOf: file))
    }
}
