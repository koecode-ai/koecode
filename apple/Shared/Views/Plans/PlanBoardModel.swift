// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the Plan tab reads and what it may do, as plain values and closures. The Mac
// and the iPad feed them from the engine's plans (`EnginePlanSource`), so
// both mount the same views.

import KoeWire
import SwiftUI

/// Another plan of the project working in the same folders.
struct PlanFolderOverlap: Codable, Equatable, Sendable {
    let planId: UUID
    let number: Int
    let title: String
    let status: PlanStatus
    /// The other plan's overlapping folders, ready to show (abbreviated).
    let folders: [String]
}

/// What the Plan tab sent for each plan and still waits for, from the engine or from the
/// user. A start or an integration is of its plan: while the engine answers it nothing else
/// is sent for that plan, and the other plans are as free as they were. And so is the notice
/// of a plan the engine did not integrate for being unreviewed: it asks about that plan
/// alone, and only its acceptance lets that plan be integrated all the same.
struct PlanRunState: Equatable {
    /// The plans with a start or an integration on its way.
    private(set) var busy: Set<UUID> = []
    /// The plans the engine did not integrate for being unreviewed, which the user has
    /// neither accepted to integrate all the same nor left.
    private(set) var unreviewed: Set<UUID> = []

    func isBusy(_ planId: UUID) -> Bool { busy.contains(planId) }

    /// Takes note that something is being sent for the plan; false when something already is.
    mutating func begin(_ planId: UUID) -> Bool { busy.insert(planId).inserted }

    /// The engine answered what `begin` took note of.
    mutating func end(_ planId: UUID) { busy.remove(planId) }

    /// The engine did not integrate a plan for being unreviewed: that plan's notice goes up.
    mutating func refused(_ refusal: PlanUnreviewedRefusal) { unreviewed.insert(refusal.planId) }

    /// The notice shows for `plan`: the engine refused to integrate that very plan, which is
    /// still there to integrate. What it refused of another plan says nothing of this one.
    func asksToAccept(_ plan: Plan) -> Bool {
        unreviewed.contains(plan.id) && plan.status == .completed
    }

    /// The user accepted what the notice of `plan` told. True when that notice was up and
    /// nothing is on its way for the plan, which is when the acceptance may be sent; the
    /// notice goes down with it.
    mutating func accept(_ plan: Plan) -> Bool {
        guard asksToAccept(plan), !isBusy(plan.id) else { return false }
        unreviewed.remove(plan.id)
        return true
    }

    /// The user left the plan as it is.
    mutating func dismiss(_ planId: UUID) { unreviewed.remove(planId) }
}

/// The read side of the Plan tab.
struct PlanBoardData {
    /// Every plan of the project, newest first.
    var plans: [Plan]
    /// Other plans of the project in the same folders as this one: launched
    /// ones and completed, unintegrated ones.
    var overlaps: (_ planId: UUID) -> [PlanFolderOverlap]
    /// The engine's computer runs on battery (`EnginePowerSource`): nothing holds off the sleep
    /// of a closed lid then, and a running plan warns of it.
    var isOnBattery = false
    /// An action the Mac refused after the view moved on: the iPad sends
    /// actions without waiting for them. Always nil on the Mac.
    var remoteError: String?
    /// What was sent for each plan and the engine has not answered yet, and the plans whose
    /// notice of being unreviewed waits for the user.
    var run = PlanRunState()
    /// A step in full (`plan.step`): its brief, contract, handoff and verdict, which the
    /// plan's list of steps leaves out. nil where it cannot be asked for.
    var stepDetail: ((_ planId: UUID, _ stepId: String) async throws -> PlanStep)?
    /// The name of the agent with a catalogue id: the engine's catalogue has it, and the native
    /// agents have their own.
    var catalog = EngineAgentCatalogList()
    var agentName: (String) -> String { catalog.displayName(catalogID:) }

    /// The plan the tab shows: the one picked or, with none, the open one most in need of the user.
    func plan(_ selection: UUID?) -> Plan? {
        if let selection, let selected = plans.first(where: { $0.id == selection }) { return selected }
        return plans.openPlansByUrgency.first ?? plans.first
    }
}

/// What the Plan tab may do. The user is the one who answers for everything done here.
struct PlanBoardActions {
    var archive: (_ planId: UUID) throws -> Void
    var delete: (_ planId: UUID) throws -> Void
    var start: (_ planId: UUID) async throws -> Void
    var integrate: (_ planId: UUID) async throws -> Void
    var pause: (_ planId: UUID) throws -> Void
    var resume: (_ planId: UUID) throws -> Void
    var abort: (_ planId: UUID) throws -> Void
    /// Answers a stopped step; a nil or empty answer lets it go on as it is (a contract or a
    /// checkpoint is accepted, what failed is tried again). It returns once the engine took
    /// the answer and throws its refusal, so what was written is kept until then. nil where
    /// it cannot be sent.
    var answerStep: ((_ planId: UUID, _ stepId: String, _ answer: String?) async throws -> Void)?
    /// Gives up a step, with every step it holds; waited for like an answer.
    var skipStep: ((_ planId: UUID, _ stepId: String) async throws -> Void)?
    /// Integrates a plan the engine did not integrate for being unreviewed, once the user
    /// accepted what its notice told (`PlanRunState.asksToAccept`): `integrate` alone never
    /// does, and this one sends nothing for a plan whose notice is not up.
    var integrateUnreviewed: ((_ planId: UUID) async throws -> Void)?
    /// The user left an unreviewed plan as it is: its notice goes down.
    var dismissUnreviewed: (_ planId: UUID) -> Void = { _ in }
    /// The user saw `PlanBoardData.remoteError`.
    var dismissRemoteError: () -> Void = {}
}

// MARK: - Derived values for the board

extension Sequence where Element == Plan {
    /// Open plans, the one most in need of the user first: needing attention,
    /// running, paused, drafting; newest first within each.
    var openPlansByUrgency: [Plan] {
        filter(\.status.isOpen).sorted {
            ($0.status.openRank, -$0.number) < ($1.status.openRank, -$1.number)
        }
    }
}

extension Plan {
    /// What a supervisor looks for first, in steps (`PlanStepTree.pulse`): how many are
    /// settled, how many wait for the person and how many an agent works on.
    struct Pulse: Equatable {
        /// Steps stopped that wait for the person: not those of a plan of Koe's.
        var waiting = 0
        var working = 0
        /// Steps done or skipped.
        var done = 0
        var total = 0
    }

    var pulse: Pulse { stepTree.pulse }

    /// The plan as the status bar shows it: how far it is, in finished steps.
    var barSummary: ProjectPlanSummary {
        let pulse = pulse
        return ProjectPlanSummary(number: number, title: title, status: status, done: pulse.done, total: pulse.total)
    }
}

extension Plan {
    /// The colour of its status, where it is told: that of `PlanStatus`, and none for a plan
    /// that needs Koe.
    var statusTint: Color { needsKoe ? .secondary : status.tint }
}

extension PlanStatus {
    /// Orange is what waits for the person, and nothing else: no status is red.
    var tint: Color {
        switch self {
        case .drafting: .secondary
        case .running: .blue
        case .paused: .secondary
        case .needsAttention: .orange
        case .completed: .green
        case .merged: .purple
        case .aborted, .archived: .secondary
        }
    }
}

enum PlanText {
    /// The first sentence of the first paragraph: plan goals run to whole paragraphs with
    /// rules and lists, too long for a header.
    static func summary(of text: String) -> String {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let firstLine = trimmed.split(whereSeparator: \.isNewline).first.map(String.init) else { return "" }
        var sentence: String?
        firstLine.enumerateSubstrings(in: firstLine.startIndex..., options: .bySentences) { substring, _, _, stop in
            sentence = substring?.trimmingCharacters(in: .whitespaces)
            stop = true
        }
        // A sentence splitter can cut after an abbreviation; that short a
        // piece says nothing, so the whole line stays.
        guard let sentence, sentence.count >= 24 else { return firstLine }
        return sentence
    }
}

/// Boards and cards sit on the control background, which UIKit calls differently.
enum PlanBoardStyle {
    static var cardBackground: Color {
        #if os(macOS)
        Color(nsColor: .controlBackgroundColor)
        #else
        Color(uiColor: .secondarySystemGroupedBackground)
        #endif
    }
}

extension EnvironmentValues {
    /// The Plan tab is a screen of its own, with a navigation bar (the iPhone's plan screen):
    /// the guide's «?» and the plan's «⋯» go in the bar, which already names the screen.
    @Entry var planActionsInBar = false

    /// The plan views lay out for a phone's width: stacked headers and step rows without
    /// columns. A compact width on iOS (the iPhone, or an iPad in a narrow split); never on
    /// the Mac.
    var planBoardIsCompact: Bool {
        #if os(iOS)
        horizontalSizeClass == .compact
        #else
        false
        #endif
    }
}

extension View {
    /// Follows the plans of a project while this view is on screen, for the number on its Plan
    /// tab, as the tab itself does (`EngineProjectData.holdPlans`). nil follows none.
    func followsPlans(of projectId: UUID?, in data: @escaping @MainActor (UUID) -> EngineProjectData) -> some View {
        task(id: projectId) {
            guard let projectId else { return }
            let data = data(projectId)
            data.holdPlans(projectId)
            // Cancelled when the project changes and when the view goes.
            while !Task.isCancelled { try? await Task.sleep(for: .seconds(3600)) }
            data.releasePlans(projectId)
        }
    }
}
