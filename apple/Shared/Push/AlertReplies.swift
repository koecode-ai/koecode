// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import UserNotifications

/// What a notification of an engine's alert lets the user do without opening the app, all of it
/// taken from the alert's `reply`: a permission offers Allow,
/// Deny and Open; a question or an escalation with options offers each option and Open; an
/// escalation to do offers Done and Open; anything else only opens. The app decides none of it.
///
/// Lives in Shared/Push because the notification service extension registers the same categories
/// before it shows a push.
nonisolated enum AlertReplies {
    /// The actions' identifiers. An option's is `option` plus its index in the alert's options.
    enum Action {
        static let open = "koe.alert.open"
        static let allow = "koe.alert.allow"
        static let deny = "koe.alert.deny"
        static let done = "koe.alert.done"
        static let optionPrefix = "koe.alert.option."
    }

    static let dismissAction = UNNotificationDismissActionIdentifier
    static let tapAction = UNNotificationDefaultActionIdentifier

    /// The categories with fixed actions; the ones with options are made per set of labels.
    enum Category {
        static let openOnly = "koe.alert.open-only"
        static let permission = "koe.alert.permission"
        static let done = "koe.alert.done"
        static let optionsPrefix = "koe.alert.options."
    }

    /// The most options a notification offers, as the engine sends them.
    static let maxOptions = 4

    /// The category of an alert with `reply`: its identifier and its actions, in order.
    static func category(for reply: AlertReply?) -> AlertCategory {
        let open = AlertCategory.ActionSpec(identifier: Action.open, title: L10n.notificationOpen, opensApp: true)
        guard let reply else { return AlertCategory(identifier: Category.openOnly, actions: [open]) }
        switch reply.kind {
        case .permission:
            return AlertCategory(identifier: Category.permission, actions: [
                .init(identifier: Action.allow, title: L10n.allow, needsUnlock: true),
                // Denying gives nothing away: it needs no unlock.
                .init(identifier: Action.deny, title: L10n.deny, destructive: true),
                open,
            ])
        case .question, .decision:
            let options = Array((reply.options ?? []).prefix(maxOptions))
            guard !options.isEmpty else { return AlertCategory(identifier: Category.openOnly, actions: [open]) }
            let labels = options.map(label(of:))
            let actions = labels.enumerated().map { index, label in
                AlertCategory.ActionSpec(identifier: Action.optionPrefix + String(index), title: label, needsUnlock: true)
            }
            return AlertCategory(identifier: Category.optionsPrefix + stableHash(labels), actions: actions + [open])
        case .action:
            return AlertCategory(identifier: Category.done, actions: [
                .init(identifier: Action.done, title: L10n.done, needsUnlock: true),
                open,
            ])
        case .unknown:
            return AlertCategory(identifier: Category.openOnly, actions: [open])
        }
    }

    /// An option's text: the engine's own options by their id, in the device's language; the
    /// agent's or Koe's as they wrote them.
    static func label(of option: AlertReplyOption) -> String {
        switch option.id {
        case "approve_series": return L10n.alertOptionApproveSeries
        case "not_yet": return L10n.alertOptionNotYet
        default: return option.label
        }
    }

    /// What the notification carries to answer it: added to the alert's `userInfo`.
    static func userInfo(of reply: AlertReply?) -> [String: String] {
        guard let reply, reply.kind.isKnown else { return [:] }
        var info = [PushNotifications.Key.replyKind: reply.kind.rawValue]
        if let request = reply.requestID { info[PushNotifications.Key.requestID] = request }
        return info
    }

    /// The answer an action of a notification sends to its engine; nil for an action that does
    /// not answer (Open, a tap, a dismissal) or a notification that cannot be answered.
    static func answer(action: String, userInfo info: [String: String]) -> AlertAnswer? {
        typealias Key = PushNotifications.Key
        guard let engineID = info[Key.engineID], !engineID.isEmpty,
              let kind = info[Key.replyKind].map(AlertReplyKind.init(rawValue:)) else { return nil }
        let option = action.hasPrefix(Action.optionPrefix)
            ? Int(action.dropFirst(Action.optionPrefix.count)).flatMap { (0..<maxOptions).contains($0) ? $0 : nil }
            : nil
        switch (kind, action) {
        case (.permission, Action.allow), (.permission, Action.deny):
            guard let session = info[Key.sessionID], let request = info[Key.requestID] else { return nil }
            return AlertAnswer(engineID: engineID, call: .permission(sessionID: session, requestID: request,
                                                                     allow: action == Action.allow))
        case (.question, _):
            guard let session = info[Key.sessionID], let request = info[Key.requestID], let option else { return nil }
            return AlertAnswer(engineID: engineID, call: .question(sessionID: session, requestID: request,
                                                                   optionIndex: option))
        case (.decision, _):
            guard let decision = info[Key.decisionID], let option else { return nil }
            return AlertAnswer(engineID: engineID, call: .decision(decisionID: decision, optionIndex: option))
        case (.action, Action.done):
            guard let decision = info[Key.decisionID] else { return nil }
            return AlertAnswer(engineID: engineID, call: .decision(decisionID: decision, optionIndex: nil))
        default:
            return nil
        }
    }

    /// What a tap on the notification, or its Open, takes the user to: the escalation, the plan,
    /// the session's chat (Koe's chat for a message of Koe's), in that order of what it names.
    static func target(of info: [String: String]) -> AlertTarget? {
        typealias Key = PushNotifications.Key
        guard let engineID = info[Key.engineID] ?? info[Key.targetEngineID], !engineID.isEmpty else { return nil }
        if let decision = info[Key.decisionID], !decision.isEmpty {
            return .decision(engineID: engineID, decisionID: decision)
        }
        if let plan = info[Key.planID], !plan.isEmpty {
            return .plan(engineID: engineID, planID: plan, projectID: info[Key.projectID])
        }
        if let session = info[Key.sessionID], !session.isEmpty {
            return .session(engineID: engineID, sessionID: session)
        }
        return .engine(engineID: engineID)
    }

    /// The text values of a notification's `userInfo`.
    static func strings(_ userInfo: [AnyHashable: Any]) -> [String: String] {
        var out: [String: String] = [:]
        for (key, value) in userInfo {
            if let key = key as? String, let value = value as? String { out[key] = value }
        }
        return out
    }

    /// The notification the app shows when an answer from a notification did not reach its
    /// engine: it opens what the alert named. It carries no alert id, so the presenter never
    /// takes it for an alert of the engine.
    static func failureNotification(title: String, userInfo info: [String: String]) -> AlertNotification {
        typealias Key = PushNotifications.Key
        var opens: [String: String] = [:]
        for key in [Key.sessionID, Key.planID, Key.decisionID, Key.projectID] { opens[key] = info[key] }
        opens[Key.targetEngineID] = info[Key.engineID] ?? info[Key.targetEngineID]
        let alert = info[Key.alertID] ?? UUID().uuidString
        return AlertNotification(identifier: "answer-failed/\(opens[Key.targetEngineID] ?? "")/\(alert)",
                                 title: title, subtitle: "", body: L10n.notificationAnswerFailed,
                                 threadIdentifier: "answer-failed", userInfo: opens,
                                 category: category(for: nil))
    }

    /// FNV-1a over the labels: the same options give the same category in the app and in the
    /// extension, and across launches (`hashValue` is seeded per process).
    static func stableHash(_ labels: [String]) -> String {
        var hash: UInt64 = 0xcbf2_9ce4_8422_2325
        for byte in labels.joined(separator: "\u{1F}").utf8 {
            hash ^= UInt64(byte)
            hash = hash &* 0x0000_0100_0000_01b3
        }
        return String(hash, radix: 16)
    }

    /// Registers `category` with the system before a notification of it shows, keeping the
    /// others. The categories with options are kept to the most recent few, so they do not pile up.
    static func register(_ category: AlertCategory, in center: UNUserNotificationCenter = .current()) async {
        var current = await center.notificationCategories()
        if current.contains(where: { $0.identifier == category.identifier }) { return }
        let optionCategories = current.filter { $0.identifier.hasPrefix(Category.optionsPrefix) }
        if optionCategories.count >= maxOptionCategories {
            for old in optionCategories.prefix(optionCategories.count - maxOptionCategories + 1) { current.remove(old) }
        }
        current.insert(category.system)
        center.setNotificationCategories(current)
    }

    static let maxOptionCategories = 32
}

/// A notification category as the app describes it, before the system's type.
nonisolated struct AlertCategory: Equatable, Sendable {
    struct ActionSpec: Equatable, Sendable {
        var identifier: String
        var title: String
        /// On iOS the device must be unlocked first.
        var needsUnlock = false
        var destructive = false
        /// Brings the app to the front (Open).
        var opensApp = false
    }

    var identifier: String
    var actions: [ActionSpec]

    var system: UNNotificationCategory {
        let actions = actions.map { spec -> UNNotificationAction in
            var options: UNNotificationActionOptions = []
            if spec.needsUnlock { options.insert(.authenticationRequired) }
            if spec.destructive { options.insert(.destructive) }
            if spec.opensApp { options.insert(.foreground) }
            return UNNotificationAction(identifier: spec.identifier, title: spec.title, options: options)
        }
        return UNNotificationCategory(identifier: identifier, actions: actions, intentIdentifiers: [], options: [])
    }
}

/// An answer given from a notification, for the engine of its alert.
nonisolated struct AlertAnswer: Equatable, Sendable {
    enum Call: Equatable, Sendable {
        /// `permission.answer`.
        case permission(sessionID: String, requestID: String, allow: Bool)
        /// `question.answer` for the question's only part.
        case question(sessionID: String, requestID: String, optionIndex: Int)
        /// `decision.answer`: an option, or none for an escalation marked done.
        case decision(decisionID: String, optionIndex: Int?)
    }

    var engineID: String
    var call: Call
}

/// What a notification opens.
nonisolated enum AlertTarget: Equatable, Sendable {
    case session(engineID: String, sessionID: String)
    case plan(engineID: String, planID: String, projectID: String?)
    case decision(engineID: String, decisionID: String)
    /// Nothing more precise: the app.
    case engine(engineID: String)
}
