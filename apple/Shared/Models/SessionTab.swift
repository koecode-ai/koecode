// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Tabs available inside a session, shared across platforms.

import SwiftUI
import CoreTransferable
import UniformTypeIdentifiers

/// The tabs of a session.
public enum SessionTab: String, CaseIterable, Codable {
    case agent      // The agent, the main view
    case files      // The project's files
    case tasks
    case shell      // A terminal of its own
    case git        // The Git changes
    case web        // The web preview (MCP)
    // The project's own views.
    case plan
    case sessions
    case context
    /// The project's MCP servers: the Mac edits them; the iPad sees them
    /// and switches them (`MCPTabMode`).
    case mcp
    /// The global knowledge base, only on the Koe session: a project's own lives in its
    /// Context tab.
    case knowledge

    /// Tabs no app shows, kept in the code to bring them back easily. The project's session list
    /// repeats the sidebar's, where every project's sessions are with their state, main mark, menu
    /// and «new session».
    public static let parked: Set<SessionTab> = [.sessions]

    /// Views of the project rather than of the session: shown on every
    /// session of a project, never on a session without one.
    public var isProjectTab: Bool {
        switch self {
        case .plan, .sessions, .context, .mcp: return true
        default: return false
        }
    }

    public var icon: String {
        switch self {
        case .agent: return "sparkles"
        case .shell: return "apple.terminal"
        case .tasks: return "checklist"
        case .git: return "arrow.triangle.branch"
        case .files: return "folder"
        case .web: return "globe"
        case .plan: return "point.3.connected.trianglepath.dotted"
        case .sessions: return "bubble.left.and.bubble.right"
        case .context: return "text.book.closed"
        case .mcp: return "puzzlepiece.extension"
        case .knowledge: return "books.vertical"
        }
    }

    public var label: String {
        switch self {
        case .agent: return L10n.agent
        case .shell: return L10n.sessionTabShell
        case .tasks: return L10n.tasks
        case .git: return L10n.sessionTabGit
        case .files: return L10n.sessionTabFiles
        case .web: return L10n.sessionTabWeb
        case .plan: return L10n.projectTabPlan
        case .sessions: return L10n.sessions
        case .context: return L10n.projectTabContext
        case .mcp: return L10n.projectTabMcp
        case .knowledge: return L10n.knowledgeTab
        }
    }

    /// Saved layouts may name tabs that no longer exist (`runs`): they fall back to tasks instead
    /// of failing to decode the whole session list.
    public init(from decoder: Decoder) throws {
        let raw = try decoder.singleValueContainer().decode(String.self)
        self = SessionTab(rawValue: raw) ?? .tasks
    }
}

/// The tabs a session hides: one rule for the Mac, the iPad and the sessions of
/// another engine on the Mac. What a session holds decides it (a project, a Git
/// repository, a page an agent opened, being Koe); each app only adds the tabs it
/// cannot offer at all (`unavailable`), such as those a remote engine's session has not on the Mac.
public struct SessionTabRules: Equatable {
    /// The session belongs to a project: its views, and its tasks, which the
    /// engine keeps per project.
    public var hasProject: Bool
    /// Koe's session, the only one with the global knowledge base.
    public var isKoe: Bool
    /// The session's folder holds a Git repository. Nil while the engine has not
    /// said: the tab stays hidden until it does, as on a folder without one.
    public var hasGitRepository: Bool?
    /// An agent opened a page for the session.
    public var hasWebPage: Bool
    /// Tabs this app cannot offer for the session, whatever it holds.
    public var unavailable: Set<SessionTab>

    public init(hasProject: Bool, isKoe: Bool, hasGitRepository: Bool?, hasWebPage: Bool,
                unavailable: Set<SessionTab> = []) {
        self.hasProject = hasProject
        self.isKoe = isKoe
        self.hasGitRepository = hasGitRepository
        self.hasWebPage = hasWebPage
        self.unavailable = unavailable
    }

    public var hidden: Set<SessionTab> {
        var hidden = SessionTab.parked.union(unavailable)
        if !hasWebPage { hidden.insert(.web) }
        if hasGitRepository != true { hidden.insert(.git) }
        if !hasProject {
            hidden.formUnion(SessionTab.allCases.filter(\.isProjectTab))
            hidden.insert(.tasks)
        }
        // The global knowledge base is written only from Koe.
        if !isKoe { hidden.insert(.knowledge) }
        // The agent's tab is where a hidden selection falls back to.
        hidden.remove(.agent)
        return hidden
    }
}

/// When a session's page is placed (`PanelLayout.placeWebPage`), on the iPad, whose tab bar every session
/// shares: when its agent asks for it (`open_webview`), at once for the session on screen and when
/// it next shows for another; and the first time a session with a page shows since the app started
/// (a page opened while the app was not running). Showing a session again never moves its panels:
/// the user may have left the page for another tab. Structured signals only: the agent's request,
/// the sessions shown and their page, never a time.
///
/// The agent's request and the session's page come by separate ways: the request in the device's
/// `webview.open`, the page in the session's state, which the engine clears before each
/// `webview.open` and the device publishes again after it. Whatever their order, the request waits
/// until its session shows with a page, and a page that went makes the next one a new page.
public struct WebPageArrivals: Equatable {
    /// Sessions whose agent asked for a page that is not placed yet.
    private var asked: Set<UUID> = []
    /// Sessions shown with their page since the app started, or since their page last went.
    private var shown: Set<UUID> = []

    public init() {}

    /// An agent asked to show its session's page. True when it is placed now: its session is
    /// the one on screen and has its page; otherwise the request waits for `shows`.
    public mutating func agentAsked(for session: UUID, onScreen: UUID?, hasPage: Bool) -> Bool {
        asked.insert(session)
        guard session == onScreen else { return false }
        return shows(session, hasPage: hasPage)
    }

    /// The session's page went (its ×, another device, or the engine clearing it before the
    /// agent's next page): the next page it shows is a new one, placed as the first.
    public mutating func pageWent(_ session: UUID) {
        shown.remove(session)
    }

    /// The session shows, or its page reaches the session on screen (at launch the engine's state
    /// may come after the view). True when its page is to be placed: its agent asked for it
    /// meanwhile, or it is the first time it shows with its page since the app started or since
    /// its page went.
    public mutating func shows(_ session: UUID, hasPage: Bool) -> Bool {
        guard hasPage else { return false }
        let wasAsked = asked.remove(session) != nil
        let first = shown.insert(session).inserted
        return wasAsked || first
    }
}

/// A tab to select on a session once it is on screen, for navigation that
/// switches session first.
struct PendingSessionTab: Equatable {
    let sessionId: UUID
    let tab: SessionTab
}

extension UTType {
    /// A private type for dragging tabs between the session's bar and the drop zones of the content
    /// area. It travels only inside the app, so the Info.plist does not declare it.
    public static let koeSessionTab = UTType(exportedAs: "app.koecode.session-tab")
}

/// What a dragged tab carries. `SessionTab` goes in a type with a UTType of its own, so the drop
/// zones do not react to dragged text or other content.
public struct SessionTabDragPayload: Codable, Transferable {
    public let tab: SessionTab

    public init(tab: SessionTab) {
        self.tab = tab
    }

    public static var transferRepresentation: some TransferRepresentation {
        CodableRepresentation(contentType: .koeSessionTab)
    }
}
