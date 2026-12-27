// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Messages exchanged with other Claude Code sessions through the CLI's
// cross-session messaging: the chat model,
// the recognition of the `<cross-session-message>` blocks the CLI writes into
// the receiver's transcript, and the outgoing `SendMessage` tool input.

import Foundation

/// A message from or to another Claude Code session.
nonisolated public struct PeerMessageInfo: Equatable, Sendable {
    public let id: String
    /// The other session: the sender of an incoming message, the recipient of
    /// an outgoing one. nil when the CLI did not give a name.
    public let peerName: String?
    public let isOutgoing: Bool
    public let text: String
    /// A subagent of this session sent it, above all its final report (KoeWire `peer_kind:
    /// subagent`): the chat shows it folded, as the subagent's report.
    public let isSubagent: Bool
    /// Koe delivered it to this session (KoeWire `peer_kind: koe`), live or in the history rebuilt
    /// with the engine's marks: the chat shows it as Koe's, with its fox.
    public let isKoe: Bool

    public init(id: String = UUID().uuidString, peerName: String?, isOutgoing: Bool, text: String,
                isSubagent: Bool = false, isKoe: Bool = false) {
        self.id = id
        self.peerName = peerName
        self.isOutgoing = isOutgoing
        self.text = text
        self.isSubagent = isSubagent
        self.isKoe = isKoe
    }
}

nonisolated public enum CrossSessionMessage {

    /// One incoming message found in a transcript entry or a prompt.
    public struct Incoming: Equatable, Sendable {
        public let peerName: String?
        public let body: String
    }

    public static let sendMessageToolName = "SendMessage"

    // The tag is the stable part; the English header before it
    // ("Another Claude session sent a message:") may change.
    static let tagOpen = "<cross-session-message"

    /// True when `content` (a transcript entry or a prompt) is a delivered
    /// peer message: the tag opens its first or second line (the CLI puts a
    /// one-line header first). A user prompt that merely quotes the tag
    /// further down is not one.
    public static func isDeliveredMessage(_ content: String) -> Bool {
        content.drop(while: \.isWhitespace)
            .split(separator: "\n", omittingEmptySubsequences: false)
            .prefix(2)
            .contains { line in
                line.trimmingCharacters(in: .whitespaces).hasPrefix(tagOpen) || line.contains(": \(tagOpen)")
            }
    }

    /// True for anything the messaging channel writes into a conversation:
    /// peer messages and the `[Cross-session delivery notice]` the sender gets
    /// when its message is held, released, denied or expires. None of them is
    /// a user interruption, whatever words they contain.
    public static func isChannelText(_ text: String) -> Bool {
        isDeliveredMessage(text)
            || text.trimmingCharacters(in: .whitespacesAndNewlines).hasPrefix("[Cross-session")
    }

    // MARK: - Prompts the user did not write

    /// Opens every message KoeCode types into an agent.
    static let appMessageTag = "[KoeCode]"
    static let taskNotificationOpen = "<task-notification>"
    /// Opened a prompt that older apps typed for Koe, on the user's behalf,
    /// into another session. Nothing types it any more: only conversations
    /// from then hold it, and they show it as Koe's.
    static let delegatedTag = "[KoeCode · delegado]"

    /// A prompt that reaches the conversation as the user's without being
    /// theirs: a `[KoeCode]` message the app typed, or the
    /// `<task-notification>` the CLI injects when a background task ends
    /// (its transcript entry says `origin.kind: task-notification`, the
    /// UserPromptSubmit hook only has the text). Shown like a message from
    /// another session, from its source.
    public static func injectedPrompt(_ text: String) -> Incoming? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.hasPrefix(delegatedTag) {
            let body = trimmed.dropFirst(delegatedTag.count).trimmingCharacters(in: .whitespacesAndNewlines)
            return Incoming(peerName: L10n.peerMessageDelegatedByKoe, body: body)
        }
        if trimmed.hasPrefix(appMessageTag) {
            let body = trimmed.dropFirst(appMessageTag.count).trimmingCharacters(in: .whitespacesAndNewlines)
            return Incoming(peerName: L10n.appName, body: body)
        }
        if trimmed.hasPrefix(taskNotificationOpen) {
            let summaries = tagContents("summary", in: trimmed)
            return Incoming(
                peerName: L10n.peerMessageBackgroundTask,
                body: summaries.isEmpty ? trimmed : summaries.joined(separator: "\n")
            )
        }
        return nil
    }

    /// The text inside every `<tag>…</tag>` of `text`.
    private static func tagContents(_ tag: String, in text: String) -> [String] {
        var result: [String] = []
        var rest = text[...]
        while let open = rest.range(of: "<\(tag)>"),
              let close = rest[open.upperBound...].range(of: "</\(tag)>") {
            let content = rest[open.upperBound..<close.lowerBound].trimmingCharacters(in: .whitespacesAndNewlines)
            if !content.isEmpty { result.append(content) }
            rest = rest[close.upperBound...]
        }
        return result
    }

    /// The outgoing message of a `SendMessage` tool call, from its input
    /// (`to`, `message`, optional `summary` and `notify_when_idle`). A call
    /// that only subscribes with `notify_when_idle` shows as such.
    public static func outgoing(toolInput: [String: Any], id: String) -> PeerMessageInfo? {
        var recipient = (toolInput["to"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines)
        if let mention = recipient, mention.hasPrefix("@") {
            recipient = String(mention.dropFirst())
        }
        if recipient?.isEmpty == true {
            recipient = nil
        }
        let message = (toolInput["message"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let text: String
        if !message.isEmpty {
            text = message
        } else if toolInput["notify_when_idle"] as? Bool == true {
            text = L10n.peerMessageNotifyWhenIdle
        } else {
            return nil
        }
        return PeerMessageInfo(id: id, peerName: recipient, isOutgoing: true, text: text)
    }

    /// Same as `outgoing(toolInput:id:)` for the JSON string `ToolInfo` carries.
    public static func outgoing(toolInputJSON: String?, id: String) -> PeerMessageInfo? {
        guard let data = toolInputJSON?.data(using: .utf8),
              let input = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return nil }
        return outgoing(toolInput: input, id: id)
    }
}


