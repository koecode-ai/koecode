// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// One line of the decision history, «Lo que hizo Koe»: what Koe sent on its own and why,
// what the user answered and where, who closed an escalation, and a project's
// context changed by its main session. The engine builds the items (the steps of
// one send become one item) and devices only show them, so they are plain
// data, worded on the device.

import Foundation

public struct AutonomyLogItem: Codable, Identifiable, Equatable, Sendable {
    public enum Kind: String, Codable, Sendable {
        case wake, decision, delegation, action, pause
        /// A project's main session changed its project's context (`contextBefore`,
        /// `contextAfter`).
        case projectContext = "project_context"
    }

    /// What became of a message Koe sent or a plan action (the last step reached).
    public enum Outcome: String, Codable, Sendable {
        case queued, sent, verified, expired, refused, imitation, done
        /// Dropped before delivery: Koe was paused with it queued.
        case discarded
    }

    public let id: String
    public var at: Date
    public var kind: Kind
    /// An old entry of a plan action ran under the rule that starts the next plan of a
    /// series: only that tells starting a plan from integrating one.
    public var startsNextInSeries: Bool
    public var outcome: Outcome?
    public var sessionId: UUID?
    public var sessionName: String?
    public var projectId: UUID?
    public var projectName: String?
    /// The message Koe sent, the plan («3 · Título») or the decision's title.
    public var text: String?
    /// Koe's reason, in Koe's words.
    public var reason: String?
    /// The user's answer to a decision.
    public var answer: String?
    /// The inbox item a decision entry is about; nil for the other kinds and for entries
    /// written before the engine kept it.
    public var decisionId: UUID?
    /// A project's context before and after its main session changed it, whole.
    public var contextBefore: String?
    public var contextAfter: String?
    /// Where the user answered («Mac», the device's name), from the inbox's closed item.
    public var answerDevice: String?
    /// Who closed an inbox item, from the inbox's closed item.
    public var closedBy: UserDecision.Closer?
    public var decisionStatus: UserDecision.Status?
    /// Sessions a wake was about.
    public var wakeSessions: [String]?
    public var wakeEventCount: Int?
    public var paused: Bool?
    /// Something the user should look at first: a plan Koe moved on its own, a
    /// message Koe sent, a message imitating one.
    public var needsLook: Bool

    public init(id: String, at: Date, kind: Kind) {
        self.id = id
        self.at = at
        self.kind = kind
        self.startsNextInSeries = false
        self.needsLook = false
    }
}
