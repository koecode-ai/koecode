// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// One of Koe's escalations: a question
// Koe needs the user to settle, or something only the user can do. The
// engine owns them (`decision.*`); the app shows them in «Lo que te espera»
// and sends the user's answer. Shared by the Mac, iPhone and iPad.

import Foundation

public struct UserDecision: Codable, Identifiable, Equatable, Sendable {
    public enum Kind: String, Codable, Sendable {
        /// Choose among options (or answer in free text).
        case decision
        /// Something only the user can do: sign, approve, send.
        case action
    }

    public enum Urgency: String, Codable, Sendable {
        case normal
        /// Something is stopped until the user answers.
        case blocking
    }

    public enum Status: String, Codable, Sendable {
        case open
        case answered
        /// Closed by the event it waited for.
        case resolved
        /// Koe no longer needs it.
        case withdrawn
    }

    public struct Option: Codable, Equatable, Sendable {
        public var label: String
        public var detail: String?

        public init(label: String, detail: String? = nil) {
            self.label = label
            self.detail = detail
        }
    }

    public struct Answer: Codable, Equatable, Sendable {
        public var optionIndex: Int?
        public var text: String?
        public var at: Date
        /// Where the user answered: "Mac", the device's name, or "Koe" (by voice to Koe).
        public var device: String

        public init(optionIndex: Int? = nil, text: String? = nil, at: Date, device: String) {
            self.optionIndex = optionIndex
            self.text = text
            self.at = at
            self.device = device
        }
    }

    /// Who closed an item: the user on a device, Koe, a session, or the event it waited for.
    public struct Closer: Codable, Equatable, Sendable {
        public enum Kind: String, Codable, Sendable {
            case user, koe, session, event, other
        }
        public var kind: Kind
        /// The user's device or the session's name.
        public var name: String?

        public init(kind: Kind, name: String? = nil) {
            self.kind = kind
            self.name = name
        }
    }

    public let id: UUID
    public var kind: Kind
    public var title: String
    public var context: String
    public var options: [Option]
    /// Index into `options`: Koe's pick.
    public var recommendation: Int?
    public var recommendationReason: String?
    public var projectId: UUID?
    /// The session it comes from, if any.
    public var sessionId: UUID?
    public var urgency: Urgency
    public var status: Status
    public var answer: Answer?
    /// Why it closed without an answer: Koe's reason to withdraw it, or the event.
    public var closedReason: String?
    public let createdAt: Date
    public var closedAt: Date?
    /// The answer was typed into Koe.
    public var deliveredAt: Date?
    /// Plans, in order, that Koe may start one after another once the user
    /// approves them (option 0); see `start_next_in_series`.
    public var series: [UUID]?
    /// The plan whose event it comes from; nil for Koe's own items.
    public var planId: UUID?
    public var closedBy: Closer?
    /// How the user settles it, as the engine decides; nil when it does not
    /// say, which leaves it to the rule in `reply`.
    public var answerKind: Reply?

    public init(
        id: UUID = UUID(),
        kind: Kind,
        title: String,
        context: String,
        options: [Option] = [],
        recommendation: Int? = nil,
        recommendationReason: String? = nil,
        projectId: UUID? = nil,
        sessionId: UUID? = nil,
        urgency: Urgency = .normal,
        series: [UUID]? = nil,
        createdAt: Date
    ) {
        self.id = id
        self.kind = kind
        self.title = title
        self.context = context
        self.options = options
        self.recommendation = recommendation
        self.recommendationReason = recommendationReason
        self.projectId = projectId
        self.sessionId = sessionId
        self.urgency = urgency
        self.series = series
        self.status = .open
        self.createdAt = createdAt
    }

    public var isOpen: Bool { status == .open }

    /// How the user settles the item in its detail.
    public enum Reply: String, Codable, Sendable {
        /// The options, if any, and an answer in words.
        case choose
        /// «Done» for something only the user can do.
        case done
    }

    public var reply: Reply {
        if let answerKind { return answerKind }
        // Without the engine's word: an action is done, a decision is chosen.
        return kind == .action ? .done : .choose
    }

    /// The answer in words: the option's label, the user's text, or both.
    public var answerSummary: String? {
        guard let answer else { return nil }
        let option = answer.optionIndex.flatMap { options.indices.contains($0) ? options[$0].label : nil }
        let text = answer.text?.trimmingCharacters(in: .whitespacesAndNewlines).nilIfEmpty
        switch (option, text) {
        case let (option?, text?): return "\(option) — \(text)"
        case let (option?, nil): return option
        case let (nil, text?): return text
        case (nil, nil): return nil
        }
    }
}

private extension String {
    var nilIfEmpty: String? { isEmpty ? nil : self }
}
