// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The rules of the chat's text input, shared by the Mac and iOS, and the
// unsent text of each session.

import Foundation
import KoeWire
import Observation
import UniformTypeIdentifiers

/// File managers may offer the file, its display name and its icon in the same item.
/// A document icon is never a photo. Other mixed text/image copies belong to the text view.
enum ChatImagePaste: Equatable {
    case files([URL])
    case imageData
    case native

    init(files: [URL], declaresFiles: Bool, hasText: Bool, hasImage: Bool) {
        let images = files.filter {
            $0.isFileURL && UTType(filenameExtension: $0.pathExtension)?.conforms(to: .image) == true
        }
        if !images.isEmpty { self = .files(images) }
        else if declaresFiles || hasText || !hasImage { self = .native }
        else { self = .imageData }
    }
}

@MainActor @Observable
final class ChatImageDraft {
    var images: [ChatAttachment] = []
    private var payload: [PromptImage] { images.map(\.image) }
    var problem: String?
    var busy = false
    private weak var texts: ChatDrafts<UUID>?
    private var restored: PromptOutbox.Entry?
    private var restoredRevision = 0

    func confirm(_ messageId: String) {
        guard let entry = restored, entry.messageId == messageId else { return }
        restored = nil
        guard let texts, texts.revision(for: entry.sessionId) == restoredRevision,
              payload == entry.images else { return }
        texts.setDraft("", for: entry.sessionId)
        images = []
        problem = nil
    }

    /// Return true when this draft owns the dictation, including a failed submission.
    func handleDictation(_ text: String, session: ObservedSession, isVoice: Bool, drafts: ChatDrafts<UUID>,
                         annotation: AnnotationService, dispatcher: ActionDispatcher) -> Bool {
        let merge = annotation.hasDrawing(for: session)
        guard merge || busy || !images.isEmpty else { return false }
        let preparing = busy
        Task {
            if preparing {
                preserve(text, in: session.id, drafts: drafts, reason: L10n.chatImageBusy)
            } else if merge, !(await annotation.send()) {
                preserve(text, in: session.id, drafts: drafts, reason: annotation.failure ?? L10n.annotationNotPrepared)
            } else if await submit(text, session: session, isVoice: isVoice, drafts: drafts, dictated: true) {
                return
            }
            HostSessionFeed.promptNotSent(EngineSessionCommands.messageId(for: nil), in: session.id,
                                          dispatcher: dispatcher, state: nil)
        }
        return true
    }

    private func preserve(_ text: String, in id: UUID, drafts: ChatDrafts<UUID>, reason: String) {
        drafts.append(text, for: id)
        problem = reason
    }

    @discardableResult
    func submit(_ text: String, session: ObservedSession, isVoice: Bool, drafts: ChatDrafts<UUID>,
                dictated: Bool? = nil, originalText: String? = nil) async -> Bool {
        let id = session.id
        let dictation = dictated ?? isVoice
        func failed(_ reason: String) -> Bool {
            if dictation { preserve(text, in: id, drafts: drafts, reason: reason) }
            else { problem = reason }
            return false
        }
        guard !busy else { return failed(L10n.chatImageBusy) }
        guard let feed = session.imageFeed, session.imageInput else { return failed(L10n.chatImageUnavailable) }
        busy = true
        defer { finishPreparation() }
        let original = originalText ?? drafts.draft(for: id)
        let retry = restored.flatMap {
            drafts.revision(for: id) == restoredRevision && $0.text == text && $0.images == payload ? $0.messageId : nil
        }
        let message = retry ?? EngineSessionCommands.messageId(for: nil)
        let params = SessionSendParams(sessionID: EngineID.wire(id), messageID: message, text: text,
                                       voice: isVoice ? VoiceOptions(language: feed.voiceLanguage()) : nil)
        let limit = feed.imageFrameLimit
        let prepared = await Task.detached { [images = payload] in
            PromptImageEncoding.prepare(images, params: params, limit: limit)
        }.value
        guard let prepared else { return failed(L10n.chatImageTooLarge) }
        guard session.imageFeed === feed, session.imageInput, limit == feed.imageFrameLimit,
              feed.sendPrompt(text, to: id, isVoice: isVoice, images: prepared, messageId: message) != nil
        else { return failed(L10n.chatImageUnavailable) }
        restored = nil
        texts = drafts
        images = []
        problem = nil
        if !dictation {
            let current = drafts.draft(for: id)
            if current.hasPrefix(original) { drafts.setDraft(String(current.dropFirst(original.count)), for: id) }
        }
        return true
    }

    func restore(_ entry: PromptOutbox.Entry) -> Bool {
        guard let texts, texts.draft(for: entry.sessionId).isEmpty, images.isEmpty, !busy else { return false }
        restored = entry
        images = entry.images.map(ChatAttachment.init)
        texts.setDraft(entry.text, for: entry.sessionId)
        restoredRevision = texts.revision(for: entry.sessionId)
        return true
    }

    func remove(_ id: ChatAttachment.ID) {
        guard !busy, images.contains(where: { $0.id == id }) else { return }
        restored = nil
        images.removeAll { $0.id == id }
        problem = nil
    }

    func addFiles(_ urls: [URL]) {
        load(PastedImages(files: urls))
    }

    @discardableResult
    func receive(_ providers: [NSItemProvider]) -> Bool {
        let images = PastedImages(providers)
        load(images)
        return !images.reads.isEmpty
    }

    func load(_ images: PastedImages) {
        load(images.reads.count) { await images.reads[$0]() }
    }

    private var pendingCount = 0
    @ObservationIgnored private var imports: [@MainActor () async -> Void] = []

    private func finishPreparation() {
        guard !imports.isEmpty else { busy = false; return }
        busy = true
        let next = imports.removeFirst()
        Task {
            await next()
            finishPreparation()
        }
    }

    func load(_ count: Int, data: @escaping @MainActor (Int) async throws -> Data?) {
        guard count > 0 else { return }
        guard images.count + pendingCount + count <= 16 else { problem = L10n.chatImageLimit; return }
        pendingCount += count
        if !busy { problem = nil }
        imports.append { [weak self] in
            guard let self else { return }
            for index in 0..<count {
                defer { self.pendingCount -= 1 }
                guard let bytes = try? await data(index),
                      let image = await Task.detached(operation: {
                          PromptImageEncoding.decode(bytes).flatMap { PromptImageEncoding.encode($0) }
                      }).value else { self.problem = L10n.chatImageRefused; continue }
                self.images.append(ChatAttachment(image: image))
            }
        }
        if !busy { finishPreparation() }
    }
}

/// The unsent text of each session's chat input, kept in memory while the app
/// runs: switching to another session leaves the draft with its own, and
/// coming back gives it back. `Key` is whatever tells sessions apart on the
/// platform (the session's id on the Mac; the engine and the session where
/// several engines are open).
@MainActor @Observable
final class ChatDrafts<Key: Hashable> {
    private var texts: [Key: String] = [:]
    private var revisions: [Key: Int] = [:]

    func revision(for key: Key) -> Int { revisions[key] ?? 0 }

    func draft(for key: Key) -> String {
        texts[key] ?? ""
    }

    /// A definitive session list can retire drafts for deleted sessions.
    func keepOnly(_ sessions: Set<Key>) {
        revisions = revisions.filter { sessions.contains($0.key) }
        texts = texts.filter { sessions.contains($0.key) }
    }

    /// Leaves `text` after what is there.
    func append(_ text: String, for key: Key) {
        let previous = draft(for: key)
        setDraft(previous.isEmpty ? text : previous + "\n" + text, for: key)
    }

    func setDraft(_ text: String, for key: Key) {
        guard text != draft(for: key) else { return }
        revisions[key, default: 0] += 1
        if text.isEmpty {
            texts.removeValue(forKey: key)
        } else {
            texts[key] = text
        }
    }
}

/// When the chat's input sends and what it sends.
enum ChatComposerRules {
    /// The most lines the input grows to; past them it scrolls.
    static let maxVisibleLines = 6

    /// Whether Return sends: alone, and never while an input method is still
    /// composing a character (that Return confirms the composition). With
    /// Shift or Option it breaks the line instead; with Control or Command it
    /// does not send either, so a stray chord never sends half a message.
    static func sendsOnReturn(shift: Bool, option: Bool, control: Bool, command: Bool,
                              isComposing: Bool) -> Bool {
        !isComposing && !shift && !option && !control && !command
    }

    /// The text to send, without the spaces and line breaks around it (its
    /// inner line breaks stay), or nil when it is blank.
    static func sendableText(_ text: String) -> String? {
        text.trimmedNonBlank
    }

    /// Where send shows once the field holds sendable text.
    enum SendPlacement: Equatable {
        /// No send: no sendable text, or no field (the agent's terminal).
        case none
        /// In the voice button's place, as in WhatsApp: the bar shows send or voice, never both.
        case voicePlace
        /// Inside the field's end, as in Messages on the Mac, with voice beside the field.
        case insideField
    }

    /// Where send shows: on a touch screen (the iPhone and the iPad, one rule for both) in the
    /// voice button's place, so with text the bar shows send and without it voice; with a
    /// pointer (the Mac) inside the field's end.
    static func sendPlacement(hasSendableText: Bool, touchScreen: Bool) -> SendPlacement {
        guard hasSendableText else { return .none }
        return touchScreen ? .voicePlace : .insideField
    }

    /// Claude Code's commands that open its usage panel (`/usage` and its aliases, as the CLI
    /// lists them): a panel of the agent's terminal, which a chat cannot show and the user
    /// cannot close from it. The iPhone and the iPad open their own usage view instead, from
    /// what the engine already knows.
    static let usageCommands: Set<String> = ["/usage", "/cost", "/stats"]

    /// Whether the text, as it would be sent, asks for the usage: one of `usageCommands`
    /// alone, in any case.
    static func opensUsageView(_ text: String) -> Bool {
        guard let sendable = sendableText(text) else { return false }
        return usageCommands.contains(sendable.lowercased())
    }
}
