// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// Project data, the plans: the plans of a project are the engine's for the Plan tab, and the
// app's old `Plans/` is never written (the app no longer runs plans itself).
// KoeWire has its own plan types: the app's go by the aliases below.

private typealias AppPlan = KoeCode.Plan
private typealias AppPlanStatus = KoeCode.PlanStatus

@MainActor
extension EngineScenarios {
    // MARK: The Plan tab

    /// The engine's agent creates a plan of two steps through `koecode mcp`; the tab's list
    /// has it in under 2 s with its number, title and status, and its detail is `plan.get`'s.
    /// Then the tab's action that launches no agent (archive) changes the plan in the engine,
    /// and the app's `Plans/` is never written.
    func testPlansTheAgentsPlanAndTheTabsActions() async throws {
        let rig = try await projectDataRig(script: ProjectDataAgentScript(turns: ["Plan:": [
            ["name": "create_plan", "arguments": [
                "title": "{{prompt}}", "goal": "Abrir la tienda",
                "steps": [["title": "Primera"], ["title": "Segunda"]],
            ] as [String: Any]],
        ]]))
        let p = try await rig.engineProject(named: "P")
        let plansDir = rig.appDir.appendingPathComponent("Plans", isDirectory: true)
        let before = FolderChecksum.tree(plansDir)

        let source = rig.projectData.plans(for: p.id)
        try await projectDataWaitUntil(10, "the first plan.list") { source.status == .ready }
        XCTAssertEqual(source.plans, [])

        // The agent's plan.
        let session = try await rig.startAgentSession(of: p)
        let prompt = "Plan: Tienda nueva"
        try await rig.send(prompt, to: session)
        var shownAt: Date?
        try await projectDataWaitUntil(30, "the agent's plan in the tab") {
            if shownAt == nil, source.plans.contains(where: { $0.title == prompt }) { shownAt = Date() }
            return source.plans.first?.steps?.count == 2
        }
        for call in rig.mcpToolCalls(forPrompt: prompt) { XCTAssertNil(call["failure"], "\(call)") }
        let listed = try await rig.client.call(RPCMethods.PlanList.self, .init(projectID: EngineID.wire(p.id)))
        let summary = try XCTUnwrap(listed.plans.first)
        XCTAssertLessThan(try XCTUnwrap(shownAt).timeIntervalSince(EngineTaskWire.date(summary.createdAt)), 2, "shown within 2 s")
        let planId = try XCTUnwrap(EngineID.app(summary.id))
        let shown = try XCTUnwrap(source.plan(planId))
        XCTAssertEqual(shown.number, Int(summary.number))
        XCTAssertEqual(shown.title, prompt)
        XCTAssertEqual(shown.status, .drafting)
        try await assertPlan(planId, of: source, matchesEngineIn: rig)
        let data = source.boardData()
        XCTAssertEqual(data.plans.map(\.id), [planId], "the tab reads the engine's plans")
        XCTAssertEqual(shown.steps?.map(\.title), ["Primera", "Segunda"])

        // Archive, from the tab, which launches no agent.
        let actions = source.boardActions()
        try actions.archive(planId)
        try await enginePlan(planId, in: rig, source: source, match: "archived") { $0.status == .archived }
        XCTAssertNil(source.actionError)
        XCTAssertEqual(rig.projectData.openPlanSummaries(forProject: p.id), [])

        // A refusal comes back to the tab in the user's words.
        try actions.pause(planId)
        try await projectDataWaitUntil(5, "the engine's refusal shown") { source.actionError != nil }

        XCTAssertEqual(FolderChecksum.tree(plansDir), before, "the app writes nothing in Plans/")
    }

    // MARK: Helpers

    /// The source's plan is `plan.get`'s.
    private func assertPlan(_ planId: UUID, of source: EnginePlanSource, matchesEngineIn rig: ProjectDataRig,
                            file: StaticString = #filePath, line: UInt = #line) async throws {
        let got = try await rig.client.call(RPCMethods.PlanGet.self, .init(planID: EngineID.wire(planId)))
        XCTAssertEqual(source.plan(planId), EnginePlanWire.plan(got.plan), file: file, line: line)
    }

    /// Waits until `plan.get` matches and the source shows the same plan.
    private func enginePlan(_ planId: UUID, in rig: ProjectDataRig, source: EnginePlanSource, match what: String,
                            _ condition: @escaping (AppPlan) -> Bool) async throws {
        try await projectDataWaitUntil(5, what) {
            let got = try await rig.client.call(RPCMethods.PlanGet.self, .init(planID: EngineID.wire(planId)))
            guard let plan = EnginePlanWire.plan(got.plan), condition(plan) else { return false }
            return source.plan(planId) == plan
        }
    }
}
