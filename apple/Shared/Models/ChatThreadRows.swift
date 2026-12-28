// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

// The models of the work thread's rows: what each row of a block says and
// whether it opens, worded with the catalog's texts, so the views of the Mac, the iPad and the
// iPhone only draw them. Pure: no SwiftUI, no state, the clock passed in.

// MARK: - Step cards

/// Keep the block's identity when a live footer arrives, moves or becomes a finished turn line.
nonisolated struct ThreadSection: Identifiable, Equatable {
    let block: ChatThreadBlock
    private(set) var footer: ChatThreadTurnMeta?
    var id: String { block.id }

    /// `isBackgroundTurn`: the turn in course is the engine's own. Its working line is not the
    /// user's clock in a card: it stays its own block, which shows «Trabajando en segundo plano».
    static func compose(_ blocks: [ChatThreadBlock], isBackgroundTurn: Bool = false) -> [Self] {
        var sections: [Self] = []
        for block in blocks {
            if case .meta(let meta) = block, meta.working, !isBackgroundTurn,
               case .steps? = sections.last?.block {
                sections[sections.count - 1].footer = meta
            } else {
                sections.append(Self(block: block))
            }
        }
        return sections
    }
}

extension ChatThreadStep {
    var runningSince: Date? {
        switch self {
        case .tool(let step): return step.call.isComplete ? nil : step.call.timestamp
        case .group(let group): return group.calls.lazy.filter { !$0.isComplete }.map(\.timestamp).min()
        case .permission: return nil
        }
    }
}

/// Each row keeps its own choice as calls arrive.
struct ThreadRowDisclosure {
    private var rows: [String: Bool] = [:]

    /// The user's own open or close; until then, what the block says (`opensByDefault`), which can
    /// change while the call runs (a command that ends with its output opens). `unfolds`: the
    /// chat shows every message unfolded.
    func isOpen(_ row: ThreadStepRow, unfolds: Bool = false, clipped: Bool = false) -> Bool {
        (row.opens || clipped) && (rows[row.id] ?? (row.result?.opensByDefault == true || unfolds))
    }

    mutating func toggle(_ row: ThreadStepRow, unfolds: Bool = false, clipped: Bool = false) {
        rows[row.id] = !isOpen(row, unfolds: unfolds, clipped: clipped)
    }
}

// MARK: - The icon and verb of a step

/// How a step looks by its call's kind: its SF Symbol and its verb. The one table of the thread's
/// icons and verbs.
public struct ThreadStepLook: Equatable {
    public let icon: String
    /// Nil for a kind the thread has no verb for (`think`, `switch_mode`, `other`, none): the step
    /// shows the call's own text.
    public let verb: String?
    public let name: String

    /// `toolName`: the call's name, for the icon when the kind says nothing. `isNewFile`: an
    /// edit that creates its file. `running`: the call is in course («Editando», «Ejecutando»).
    public static func of(kind: ThreadToolKind?, toolName: String, isNewFile: Bool = false,
                          running: Bool = false) -> ThreadStepLook {
        let name = ToolHelper.displayName(toolName)
        switch kind {
        case .read?:
            return ThreadStepLook(icon: "doc.text", verb: L10n.threadStepRead, name: name)
        case .search?:
            return ThreadStepLook(icon: "magnifyingglass", verb: L10n.threadStepSearched, name: name)
        case .edit? where running:
            return ThreadStepLook(icon: isNewFile ? "doc.badge.plus" : "pencil", verb: L10n.threadStepEditing, name: name)
        case .edit? where isNewFile:
            return ThreadStepLook(icon: "doc.badge.plus", verb: L10n.threadStepCreated, name: name)
        case .edit?:
            return ThreadStepLook(icon: "pencil", verb: L10n.threadStepEdited, name: name)
        case .execute?:
            return ThreadStepLook(icon: "terminal", verb: running ? L10n.threadStepRunning : L10n.threadStepRan, name: name)
        case .delete?:
            return ThreadStepLook(icon: "trash", verb: L10n.threadStepDeleted, name: name)
        case .move?:
            return ThreadStepLook(icon: "arrow.right.doc.on.clipboard", verb: L10n.threadStepMoved, name: name)
        case .fetch?:
            return ThreadStepLook(icon: "globe", verb: L10n.threadStepFetched, name: name)
        case .think?, .switchMode?, .other?, nil:
            return ThreadStepLook(icon: ToolHelper.iconForTool(toolName), verb: nil, name: name)
        }
    }
}

/// The state at the end of a step's line: a spinner, ✓ or a red ✕.
public enum ThreadStepState: Equatable {
    case running, succeeded, failed

    var accessibilityLabel: String {
        switch self {
        case .running: L10n.toolRunning
        case .succeeded: L10n.toolSucceeded
        case .failed: L10n.toolFailed
        }
    }

    func failureText(output: ThreadToolOutput?) -> String? {
        guard self == .failed else { return nil }
        if let signal = output?.signal, !signal.allSatisfy(\.isWhitespace) { return L10n.threadExitSignal(signal: signal) }
        if let code = output?.exitCode, code != 0 { return L10n.threadExitCode(code: code) }
        return L10n.toolFailed
    }

    init(of call: ChatMessage) {
        if !call.isComplete {
            self = .running
        } else if case .tool(_, let success) = call.type, !success {
            self = .failed
        } else {
            self = .succeeded
        }
    }
}

// MARK: - Pieces common to the rows

/// The thread's durations and paths, written the same way in every row.
public enum ThreadFormat {
    static func stepDuration(start: Date, now: Date) -> String? {
        let seconds = Int(now.timeIntervalSince(start))
        return seconds >= 10 ? duration(milliseconds: seconds * 1000) : nil
    }

    /// A duration as the thread writes it: «<1 s», «6 s», «1 min 4 s», «1 h 2 min». `rounded`
    /// gives whole minutes from one minute on («4 min»), for a finished turn's line.
    public static func duration(milliseconds: Int, rounded: Bool = false) -> String {
        guard milliseconds >= 1000 else { return "<1 s" }
        var seconds = (milliseconds + 500) / 1000
        if rounded, seconds >= 60 { seconds = (seconds + 30) / 60 * 60 }
        let hours = seconds / 3600, minutes = seconds % 3600 / 60, rest = seconds % 60
        if hours > 0 { return minutes > 0 ? "\(hours) h \(minutes) min" : "\(hours) h" }
        if minutes > 0 { return rest > 0 ? "\(minutes) min \(rest) s" : "\(minutes) min" }
        return "\(rest) s"
    }

    /// A path's last component, the file's name.
    public static func fileName(_ path: String) -> String {
        let name = path.split(whereSeparator: { $0 == "/" || $0 == "\\" }).last.map(String.init)
        return name ?? path
    }

    /// KoeWire gives a path inside the session's folder relative to it and one outside it
    /// absolute: only a relative one opens in the session's Files.
    public static func projectPath(_ path: String) -> String? {
        let value = path.replacingOccurrences(of: "\\", with: "/")
        guard !value.hasPrefix("/"), !value.hasSuffix("/"), !value.hasSuffix("/."),
              !value.contains(":"), !value.contains("\0") else { return nil }
        let parts = value.split(separator: "/").filter { $0 != "." }
        guard let first = parts.first, !first.hasPrefix("~"), !parts.contains("..") else { return nil }
        let result = parts.joined(separator: "/")
        return result.allSatisfy(\.isWhitespace) ? nil : result
    }

    /// The disclosure's accessibility label of a row that opens.
    public static func disclosureLabel(isOpen: Bool) -> String {
        isOpen ? L10n.hideDetails : L10n.showDetails
    }

    /// What the call works on, as the agent named it: its subject from the input, else its name
    /// (an ACP agent's title), else the row's text.
    static func subject(of call: ChatMessage) -> String {
        if let subject = call.toolThread?.subject, !subject.isEmpty { return subject }
        if call.toolThread?.kind != nil, let name = call.type.toolName, !name.isEmpty { return name }
        return call.text
    }

    /// The file a call works on: its diff's, else its first location's.
    static func path(of call: ChatMessage) -> String? {
        if let path = call.diffData?.filePath, !path.isEmpty { return path }
        return call.toolThread?.locations.first?.path
    }
}

/// The answer an answered permission shows in gray at the end of its step: the option chosen by
/// its kind (the agent's name for an unknown kind), else the button its outcome stands for.
/// Nil when the request closed without an answer the engine knows.
public enum ThreadPermissionAnswer {
    public static func text(of permission: ThreadPermission) -> String? {
        if let optionId = permission.optionId,
           let choice = permission.options?.first(where: { $0.optionId == optionId }) {
            return PermissionCard.title(of: choice, answered: true)
        }
        switch permission.outcome {
        case .allowed?: return L10n.allow
        case .allowedAlways?: return L10n.always
        case .denied?: return L10n.deny
        case .closed?, .other?, nil: return nil
        }
    }

    static func text(ofRow row: ChatMessage?) -> String? {
        row.flatMap { ChatThread.permission(of: $0) }.flatMap { text(of: $0) }
    }
}

// MARK: - A step's row

/// The model of one step of the thread, by what it is.
public enum ThreadStepRow: Equatable {
    case group(ThreadGroupRow)
    case edit(ThreadEditRow)
    case command(ThreadCommandRow)
    case tool(ThreadToolRow)
    /// An answered permission whose call the chat does not have.
    case permission(ThreadToolRow)

    public init(_ step: ChatThreadStep) {
        switch step {
        case .group(let group):
            self = .group(ThreadGroupRow(group))
        case .tool(let tool):
            switch tool.call.toolThread?.kind {
            case .edit?: self = .edit(ThreadEditRow(tool))
            case .execute?: self = .command(ThreadCommandRow(tool))
            default: self = .tool(ThreadToolRow(tool))
            }
        case .permission(let row):
            self = .permission(ThreadToolRow(answered: row))
        }
    }

    /// The step's id (`ChatThreadStep.id`).
    public var id: String {
        switch self {
        case .group(let group): return group.id
        case .edit(let edit): return edit.id
        case .command(let command): return command.id
        case .tool(let tool), .permission(let tool): return tool.id
        }
    }

    var result: ThreadResult? {
        switch self {
        case .edit(let edit): return edit.result
        case .command(let command): return command.result
        case .tool(let tool): return tool.result
        case .group, .permission: return nil
        }
    }

    /// Whether the row has something to open to.
    public var opens: Bool {
        switch self {
        case .group(let group): return group.opens
        case .edit(let edit): return edit.opens
        case .command(let command): return command.opens
        case .tool, .permission: return result?.text != nil
        }
    }
}

/// Reads and searches in a row: «Leyó 3 archivos y buscó «X»», which opens with the list of the
/// paths (and lines) and of the searches.
public struct ThreadGroupRow: Equatable {
    public struct Entry: Equatable, Identifiable {
        public let id: String
        public let isSearch: Bool
        public let location: ThreadLocation?
        /// The path read, or what was searched.
        public let text: String
        /// «línea 12» for a read, the result («6 archivos») for a search, when known.
        public let detail: String?
    }

    public let id: String
    public let icon: String
    struct Part: Equatable {
        let id: String
        let object: String
    }
    let parts: [Part]
    let acpTitle: String
    /// «Leyó 3 archivos», or «Buscó «X»» without reads.
    public let title: String
    /// «y buscó «X»» after the reads; nil without searches or without reads.
    public let detail: String?
    public let state: ThreadStepState
    public let entries: [Entry]
    /// A group always has its list to show.
    public var opens: Bool { !entries.isEmpty }

    public init(_ group: ChatThreadGroup) {
        id = group.id
        let reads = group.reads
        let searches = group.searches
        let query: String? = searches.count == 1 ? ThreadFormat.subject(of: searches[0]) : nil
        acpTitle = group.calls.map { call in
            ThreadFormat.path(of: call).map { ThreadFormat.fileName($0) } ?? ThreadFormat.subject(of: call)
        }.joined(separator: " · ")
        let byName = Dictionary(grouping: group.calls) { $0.type.toolName ?? "" }
        var seen = Set<String>()
        parts = group.calls.compactMap { call in
            let name = call.type.toolName ?? ""
            guard seen.insert(name).inserted, let calls = byName[name] else { return nil }
            let object: String
            if call.toolThread?.kind == .read {
                object = L10n.threadGroupFiles(count: calls.count)
            } else {
                object = calls.count == 1 ? ThreadFormat.subject(of: call) : L10n.threadGroupSearches(count: calls.count)
            }
            return Part(id: name, object: object)
        }
        if reads > 0 {
            icon = "doc.text"
            title = L10n.threadGroupRead(count: reads)
            if let query {
                detail = L10n.threadGroupAndSearchedQuery(query: query)
            } else {
                detail = searches.isEmpty ? nil : L10n.threadGroupAndSearchedTimes(count: searches.count)
            }
        } else {
            icon = "magnifyingglass"
            title = query.map { L10n.threadGroupSearchedQuery(query: $0) }
                ?? L10n.threadGroupSearchedTimes(count: searches.count)
            detail = nil
        }
        state = group.calls.contains { !$0.isComplete } ? .running : .succeeded
        entries = group.calls.map { call in
            if call.toolThread?.kind == .search {
                return Entry(id: call.id, isSearch: true, location: nil, text: ThreadFormat.subject(of: call),
                             detail: call.toolDetailData?.resultInfo)
            }
            let location = call.toolThread?.locations.first
            return Entry(id: call.id, isSearch: false, location: location, text: location?.path ?? ThreadFormat.subject(of: call),
                         detail: location?.line.map { L10n.threadLine(line: $0) })
        }
    }
}

/// An edit: «Editó nombre +N −M», «Creó» for a new file, «Editando» while in course (which does not
/// open). It opens in the `DiffView`, with the path and «Abrir en Archivos» when the file is inside
/// the project.
public struct ThreadEditRow: Equatable {
    public let id: String
    public let look: ThreadStepLook
    /// The file's name.
    public let name: String
    /// Its path as the engine gave it, for the diff's header.
    public let path: String?
    /// The line the call's `locations` give for that path, where «Abrir en Archivos» opens it.
    public let line: Int?
    public let state: ThreadStepState
    /// Nil without a diff: the row shows no counts.
    public let additions: Int?
    public let deletions: Int?
    public let diff: AgentDiffData?
    /// The notice over a cut diff (`Diff.truncated`).
    public let truncatedNotice: String?
    var location: ThreadLocation? { path.map { ThreadLocation(path: $0, line: line) } }
    let result: ThreadResult
    public let opens: Bool
    public let opensByDefault: Bool
    /// The answered permission's choice, in gray at the end.
    public let answer: String?

    public init(_ step: ChatThreadToolStep) {
        let call = step.call
        let running = !call.isComplete
        let diff = call.diffData
        id = call.id
        look = ThreadStepLook.of(kind: .edit, toolName: call.type.toolName ?? "", isNewFile: diff?.isNewFile == true,
                                 running: running)
        let path = ThreadFormat.path(of: call)
        self.path = path
        let locations = call.toolThread?.locations ?? []
        line = path.flatMap { ThreadFormat.projectPath($0) }.flatMap { target in
            locations.first { ($0.line ?? 0) > 0 && ThreadFormat.projectPath($0.path) == target }?.line
        }
        name = path.map { ThreadFormat.fileName($0) } ?? ThreadFormat.subject(of: call)
        state = ThreadStepState(of: call)
        self.diff = diff
        additions = diff?.additions
        deletions = diff?.deletions
        truncatedNotice = diff?.truncated == true ? L10n.threadDiffTruncated : nil
        result = ThreadResult(step)
        opens = (!running && diff != nil) || result.text != nil
        opensByDefault = result.opensByDefault
        answer = ThreadPermissionAnswer.text(ofRow: step.permission)
    }
}

/// Output and exit status are independent of the tool kind and of each other.
public struct ThreadResult: Equatable {
    let failureText: String?
    let text: String?
    let lastLines: String?
    let opensByDefault: Bool

    init(_ step: ChatThreadToolStep) {
        let output = step.call.toolThread?.output
        failureText = ThreadStepState(of: step.call).failureText(output: output)
        text = ChatThread.visibleOutput(output)
        let lines = text?.split(separator: "\n", omittingEmptySubsequences: false).count ?? 0
        lastLines = output?.truncated == true && lines > 0 ? L10n.threadOutputLastLines(count: lines) : nil
        opensByDefault = text != nil && step.opensByDefault
    }
}

public struct ThreadCommandRow: Equatable {
    public let id: String
    public let look: ThreadStepLook
    /// The command, whole.
    public let command: String
    public let state: ThreadStepState
    /// The output's header: «$ orden».
    public let prompt: String
    let result: ThreadResult
    public var opens: Bool { result.text != nil }
    public var opensByDefault: Bool { result.opensByDefault }
    public let answer: String?

    public init(_ step: ChatThreadToolStep) {
        let call = step.call
        let running = !call.isComplete
        id = call.id
        look = ThreadStepLook.of(kind: .execute, toolName: call.type.toolName ?? "", running: running)
        command = ThreadFormat.subject(of: call)
        state = ThreadStepState(of: call)
        prompt = "$ \(command)"
        result = ThreadResult(step)
        answer = ThreadPermissionAnswer.text(ofRow: step.permission)
    }
}

/// Any other step: a read or search on its own (one that failed), a delete, a move, a fetch, a call
/// without a kind (icon by name and its own text), or an answered permission without its call. It
/// does not open.
public struct ThreadToolRow: Equatable {
    let location: ThreadLocation?
    let result: ThreadResult?
    public let id: String
    public let look: ThreadStepLook
    /// The file, the address or what was searched; the call's own text without a verb.
    public let object: String
    public let state: ThreadStepState
    public let answer: String?

    public init(_ step: ChatThreadToolStep) {
        result = ThreadResult(step)
        let call = step.call
        let kind = call.toolThread?.kind
        id = call.id
        look = ThreadStepLook.of(kind: kind, toolName: call.type.toolName ?? "", running: !call.isComplete)
        location = kind.flatMap { [.read, .delete, .move].contains($0) ? call.toolThread?.locations.first : nil }
        switch kind {
        case .read?, .delete?, .move?:
            object = ThreadFormat.path(of: call).map { ThreadFormat.fileName($0) } ?? ThreadFormat.subject(of: call)
        case .search?, .fetch?:
            object = ThreadFormat.subject(of: call)
        default:
            let prefix = look.name + ": "
            object = call.text.hasPrefix(prefix) ? String(call.text.dropFirst(prefix.count)) : call.text
        }
        state = ThreadStepState(of: call)
        answer = ThreadPermissionAnswer.text(ofRow: step.permission)
    }

    /// An answered permission whose call the chat does not have: the tool's icon by its name, what
    /// the agent asked, and the answer.
    public init(answered row: ChatMessage) {
        location = nil
        result = nil
        let permission = ChatThread.permission(of: row)
        let tool = permission?.tool ?? ""
        id = row.id
        look = ThreadStepLook.of(kind: nil, toolName: tool)
        object = permission.map { $0.message.isEmpty ? ToolHelper.displayName($0.tool) : $0.message } ?? ""
        state = permission?.outcome == .denied ? .failed : .succeeded
        answer = permission.flatMap { ThreadPermissionAnswer.text(of: $0) }
    }
}

// MARK: - The other blocks

/// The plan bar above the composer: the progress, «N de M» and the step in course; it unfolds with
/// every step. It shows the last turn's plan while the turn works, changed in place by each
/// revision, and goes when the turn ends.
public struct ThreadPlanBar: Equatable {
    public struct Entry: Equatable {
        public enum State: Equatable { case done, inProgress, pending }

        public let content: String
        public let state: State
        /// For accessibility: «Hecho», «En curso», «Pendiente».
        public let stateLabel: String
        /// «Prioridad alta», in orange; nil otherwise.
        public let priority: String?
    }

    /// The plan item's id.
    public let id: String
    public let title: String
    public let entries: [Entry]
    public let done: Int
    public let total: Int
    /// From 0 to 1.
    public var fraction: Double { total == 0 ? 0 : Double(done) / Double(total) }
    /// «2 de 5».
    public let progress: String
    /// The entry in course, if any.
    public let current: String?

    /// The bar of a chat's rows; nil when the last turn has no plan or has ended (`working`, as
    /// `ChatThread.blocks`).
    public static func of(_ messages: [ChatMessage], working: Bool) -> ThreadPlanBar? {
        guard working else { return nil }
        let start = messages.lastIndex(where: { ChatThread.startsTurn($0) }) ?? messages.startIndex
        for row in messages[start...].reversed() {
            if case .plan(let entries)? = row.threadItem { return ThreadPlanBar(id: row.id, entries: entries) }
        }
        return nil
    }

    init(id: String, entries: [ThreadPlanEntry]) {
        self.id = id
        title = L10n.threadPlanTitle
        self.entries = entries.map { entry in
            let state: Entry.State
            let label: String
            switch entry.status {
            case .completed: (state, label) = (.done, L10n.toolSucceeded)
            case .inProgress: (state, label) = (.inProgress, L10n.toolRunning)
            case .pending: (state, label) = (.pending, L10n.pending)
            case .other(let raw): (state, label) = (.pending, raw)
            }
            return Entry(content: entry.content, state: state, stateLabel: label,
                         priority: entry.priority == "high" ? L10n.threadPlanHighPriority : nil)
        }
        done = self.entries.filter { $0.state == .done }.count
        total = self.entries.count
        progress = L10n.threadPlanProgress(done: done, total: total)
        current = self.entries.first { $0.state == .inProgress }?.content
    }
}

/// The turn's line at its end: «9:33–9:37 · 4 min · 9 pasos» once finished, in tertiary;
/// «Trabajando · 1 min 4 s» with a spinner while it works, counted from its start each second.
public struct ThreadTurnLine: Equatable {
    public let id: String
    public let isWorking: Bool
    public let text: String

    /// `now`: the clock, for the turn in course. `time`: how a time of day is written (the
    /// system's short time by default).
    public init(_ meta: ChatThreadTurnMeta, now: Date, time: ((Date) -> String)? = nil) {
        let time = time ?? { Self.shortTime($0) }
        id = meta.id
        isWorking = meta.working
        if meta.working {
            let elapsed = max(0, Int(now.timeIntervalSince(meta.start) * 1000))
            let duration = ThreadFormat.duration(milliseconds: max(elapsed, 1000))
            text = meta.thinking ? L10n.threadThinking(duration: duration) : L10n.threadWorking(duration: duration)
        } else {
            let from = time(meta.start), to = time(meta.end)
            let range = from == to ? from : "\(from)–\(to)"
            let elapsed = max(0, Int(meta.end.timeIntervalSince(meta.start) * 1000))
            text = L10n.threadTurnMeta(range: range, duration: ThreadFormat.duration(milliseconds: elapsed, rounded: true),
                                       count: meta.steps)
        }
    }

    public static func shortTime(_ date: Date) -> String {
        date.formatted(date: .omitted, time: .shortened)
    }
}

/// What a user's message says under its bubble: only when there is something to say. Sending,
/// sent and delivered say nothing; queued, not sent (with Reintentar) and cancelled say so.
public enum ThreadDeliveryMark: Equatable {
    case queued, notSent, cancelled

    public init?(_ status: MessageStatus) {
        switch status {
        case .sending, .sent, .delivered: return nil
        case .queued: self = .queued
        case .failed: self = .notSent
        case .cancelled: self = .cancelled
        }
    }

    public var text: String {
        switch self {
        case .queued: return L10n.messageQueued
        case .notSent: return L10n.messageNotSent
        case .cancelled: return L10n.chatImageNotDelivered
        }
    }

    /// «Reintentar», on a message that was not sent.
    public var retryTitle: String? { self == .notSent ? L10n.retry : nil }
    public var isFailure: Bool { self == .notSent }
}

/// The texts of the permission card in the thread: its title by the call's kind («¿Ejecutar esta
/// orden?» with the command, «¿Editar este archivo?» or «¿Crear este archivo?» with the diff, else
/// «Permiso requerido» with the tool and the agent's message). The buttons are `PermissionCard`'s.
public struct ThreadPermissionPrompt: Equatable {
    public let id: String
    public let title: String
    /// The command, for an `execute` call.
    public let command: String?
    /// The diff, for an edit with one.
    public let diff: AgentDiffData?
    /// The tool's name and what the agent asks, for any other.
    public let tool: String?
    public let message: String?
    /// The chat item to ask for whole while `command` is clipped.
    public let clippedItem: String?

    public init(_ pending: ChatThreadPendingPermission) {
        let permission = ChatThread.permission(of: pending.permission)
        let call = pending.call
        id = pending.permission.id
        clippedItem = call?.toolThread?.kind == .execute ? call?.clippedItem : nil
        switch call?.toolThread?.kind {
        case .execute?:
            title = L10n.threadPermissionRunCommand
            command = call.map { ThreadFormat.subject(of: $0) }
            diff = nil
            tool = nil
            message = nil
        case .edit? where call?.diffData != nil:
            title = call?.diffData?.isNewFile == true ? L10n.threadPermissionCreateFile : L10n.threadPermissionEditFile
            command = nil
            diff = call?.diffData
            tool = nil
            message = nil
        default:
            title = L10n.permissionRequired
            command = nil
            diff = nil
            tool = permission.map { ToolHelper.displayName($0.tool) }
            message = permission?.message
        }
    }
}
