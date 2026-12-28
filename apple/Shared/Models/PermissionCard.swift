// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// One of the answers a permission request offers (KoeWire's `PermissionOption`): the agent's own (ACP), with its name, or the engine's for every
/// other agent, without one. `EngineSessionTranslator.permissionChoices(_:)` makes them.
nonisolated public struct PermissionChoice: Equatable, Codable, Sendable {
    /// What the option does; a kind this app does not know is kept, as KoeWire asks.
    public enum Kind: Equatable, Codable, Sendable, RawRepresentable {
        case allowOnce
        case allowAlways
        case rejectOnce
        case rejectAlways
        case unknown(String)

        public init(rawValue: String) {
            switch rawValue {
            case "allow_once": self = .allowOnce
            case "allow_always": self = .allowAlways
            case "reject_once": self = .rejectOnce
            case "reject_always": self = .rejectAlways
            default: self = .unknown(rawValue)
            }
        }

        public var rawValue: String {
            switch self {
            case .allowOnce: return "allow_once"
            case .allowAlways: return "allow_always"
            case .rejectOnce: return "reject_once"
            case .rejectAlways: return "reject_always"
            case .unknown(let raw): return raw
            }
        }

        public init(from decoder: Decoder) throws {
            self.init(rawValue: try decoder.singleValueContainer().decode(String.self))
        }

        public func encode(to encoder: Encoder) throws {
            var container = encoder.singleValueContainer()
            try container.encode(rawValue)
        }

        var isReject: Bool { self == .rejectOnce || self == .rejectAlways }
    }

    /// What `permission.answer` echoes in `option_id`.
    public let optionId: String
    public let kind: Kind
    /// The agent's name for it; nil for the engine's own options, which the app names by kind.
    public let name: String?

    public init(optionId: String, kind: Kind, name: String? = nil) {
        self.optionId = optionId
        self.kind = kind
        self.name = name
    }
}

/// The answer one button of a permission card sends: the decision (`granted`, `always`: `allow`,
/// `allow_always` or `deny`) and the option chosen. The voice answers with the decision alone.
nonisolated public struct PermissionAnswer: Equatable, Sendable {
    public let granted: Bool
    public let always: Bool
    public let optionId: String?

    public init(granted: Bool, always: Bool, optionId: String? = nil) {
        self.granted = granted
        self.always = always
        self.optionId = optionId
    }

    /// The decision of an option's kind (KoeWire «Answering by option»): `allow` for
    /// `allow_once`, `allow_always` for `allow_always`, `deny` for a `reject_*` one. A kind this
    /// app does not know gets `deny`, the narrowest.
    init(choosing choice: PermissionChoice) {
        switch choice.kind {
        case .allowOnce: self.init(granted: true, always: false, optionId: choice.optionId)
        case .allowAlways: self.init(granted: true, always: true, optionId: choice.optionId)
        case .rejectOnce, .rejectAlways, .unknown: self.init(granted: false, always: false, optionId: choice.optionId)
        }
    }
}

/// The permission card as the chat shows it, without its view: its buttons in order, which one is
/// filled, which one is the rejection, what each one answers, and which one the voice highlights.
/// The one model of the card for the Mac, the iPad and the iPhone.
nonisolated struct PermissionCard: Equatable, Sendable {
    nonisolated struct Button: Equatable, Sendable, Identifiable {
        /// The option's id.
        let id: String
        let kind: PermissionChoice.Kind
        /// The agent's name for the option, else this app's name for its kind.
        let title: String
        /// The first button, drawn filled with the accent.
        let isPrimary: Bool
        /// A rejection, drawn in red.
        let isReject: Bool
        /// What pressing it sends.
        let answer: PermissionAnswer
    }

    let buttons: [Button]
    /// The button the voice has chosen (`voiceSelectedPermissionResponse`), shown highlighted
    /// before its answer goes out; nil while the voice has chosen none.
    let voiceHighlightedId: Button.ID?

    /// `options`: the request's (`SessionSnapshot.pendingPermissionOptions`).
    init(options: [PermissionChoice], voiceSelection: PermissionResponseSelection = .none) {
        // An option of a kind this app does not know and with no name has nothing to call it.
        let choices = options.filter { $0.name?.isEmpty == false || $0.kind.isKnownToApp }
        let buttons = choices.enumerated().map { index, choice in
            Button(id: choice.optionId, kind: choice.kind,
                   title: PermissionCard.title(of: choice),
                   isPrimary: index == 0, isReject: choice.kind.isReject,
                   answer: PermissionAnswer(choosing: choice))
        }
        self.buttons = buttons
        voiceHighlightedId = PermissionCard.voiceChoice(voiceSelection, among: buttons.map(\.kind))
            .map { buttons[$0].id }
    }

    /// The agent's name for an option, else the app's name for its kind.
    static func title(of choice: PermissionChoice, answered: Bool = false) -> String {
        if (!answered || !choice.kind.isKnownToApp), let name = choice.name, !name.isEmpty { return name }
        switch choice.kind {
        case .allowOnce: return L10n.allow
        case .allowAlways: return L10n.always
        case .rejectOnce, .rejectAlways: return L10n.deny
        case .unknown(let raw): return raw
        }
    }

    /// The one translation of what the voice chose to the option it highlights, as the engine
    /// picks it for a decision alone: allow → `allow_once`, always → `allow_always`, deny →
    /// `reject_once` or, without one, `reject_always`; nothing chosen → none. The first option of
    /// that kind, by its index in `kinds`; nil when there is none.
    static func voiceChoice(_ selection: PermissionResponseSelection, among kinds: [PermissionChoice.Kind]) -> Int? {
        let wanted: [PermissionChoice.Kind]
        switch selection {
        case .none: return nil
        case .allow: wanted = [.allowOnce]
        case .always: wanted = [.allowAlways]
        case .deny: wanted = [.rejectOnce, .rejectAlways]
        }
        for kind in wanted {
            if let index = kinds.firstIndex(of: kind) { return index }
        }
        return nil
    }
}

nonisolated private extension PermissionChoice.Kind {
    var isKnownToApp: Bool {
        if case .unknown = self { return false }
        return true
    }
}
