// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// What the window shows without Settings: the bottom of the navigation stack, always one.
public enum NavigationBase: Hashable {
    /// The empty home, with no session on screen.
    case home
    /// Koe, the orchestrator.
    case koe
    /// A session.
    case session(UUID)
    /// A project's page, for a project without a main session (the Mac).
    case project(UUID)
}

/// An entry of Settings above the base.
public enum SettingsRoute: Hashable {
    /// The list of sections. A page of its own on the phones; on wide screens the sidebar is the
    /// root and it takes no place in the stack.
    case root
    /// A section: General, Engines, Agents…
    case section(SettingsCategory)
    /// An engine's page (Settings › Engines).
    case engine(UUID)
    /// A license's page, by its notice's name; `licenses` is the page that lists them.
    case license(String)

    /// The list of third-party licenses (Settings › Help and About).
    public static let licenses: SettingsRoute = .license("licenses")

    /// The section this entry is or belongs to, for «the last section seen» and the sidebar's mark.
    var section: SettingsCategory? {
        switch self {
        case .root, .license: return nil
        case .section(let category): return category
        case .engine:
            return .engines
        }
    }
}

/// The one navigation stack of an Apple app: where you are, and where back takes you. A base
/// (a session, Koe or the home) and the Settings entries above it. Every back button, key and
/// gesture goes through its operations, and nothing else keeps where you are. It is not saved:
/// the app starts on its base.
///
/// The rule is common to every app: its table of cases is `../assets/navigation/cases.json`,
/// which `NavigationCasesTests` compares with these operations.
public struct AppNavigation: Equatable {
    /// Wide screens (the Mac and the iPad) have Settings' root in the sidebar and change sections
    /// in place; phones push every level.
    public enum Layout: String, Equatable {
        case wide
        case phone
    }

    public let layout: Layout
    public private(set) var base: NavigationBase
    /// The Settings entries above the base, the top last.
    public private(set) var settings: [SettingsRoute] = []
    /// The section `open` enters on wide screens: the last one seen, General the first time.
    public private(set) var lastSection: SettingsCategory = .general

    public init(layout: Layout, base: NavigationBase = .home,
                settings: [SettingsRoute] = [], lastSection: SettingsCategory = .general) {
        self.layout = layout
        self.base = base
        self.settings = settings
        self.lastSection = lastSection
    }

    // MARK: Reading

    public var isInSettings: Bool { !settings.isEmpty }
    /// The entry on top, nil with the base alone.
    public var top: SettingsRoute? { settings.last }
    /// How many entries the stack has, the base included: back shows with more than one.
    public var depth: Int { settings.count + 1 }
    /// The section shown or the one the page on top belongs to (the sidebar's mark).
    public var section: SettingsCategory? { settings.last(where: { $0.section != nil })?.section }
    /// The engine whose page is on top.
    public var enginePage: UUID? {
        if case .engine(let id) = top { return id }
        return nil
    }

    // MARK: Operations

    /// Enters Settings over the base: on wide screens the last section seen, on phones the root.
    /// Already in Settings, it does nothing.
    public mutating func open() {
        guard settings.isEmpty else { return }
        settings = [layout == .wide ? .section(lastSection) : .root]
        remember()
    }

    /// Chooses a section from the list of sections (a link to one is a `push`). On wide screens it
    /// changes the section in place, with nothing above it, and does not stack; on phones it pushes it.
    public mutating func section(_ category: SettingsCategory) {
        switch layout {
        case .wide: settings = [.section(category)]
        case .phone: push(.section(category))
        }
        remember()
    }

    /// Pushes a page (an engine or a license), from a row or from a link such as the
    /// session's «Engine details», or a section from a link to it. The one on top already does not stack again.
    public mutating func push(_ route: SettingsRoute) {
        guard top != route else { return }
        settings.append(route)
        remember()
    }

    /// Back where you were: drops the entry on top. With the base alone it does nothing.
    public mutating func back() {
        guard !settings.isEmpty else { return }
        settings.removeLast()
        remember()
    }

    /// Up to a level, as the breadcrumbs do: down to that entry if it is in the stack, or the
    /// entry on top swapped for it if it is not (you came by a link).
    public mutating func up(_ route: SettingsRoute) {
        if let index = settings.lastIndex(of: route) {
            settings.removeSubrange((index + 1)...)
        } else if settings.isEmpty {
            settings = [route]
        } else {
            settings[settings.count - 1] = route
        }
        remember()
    }

    /// A new base (a session, Koe, a notification): the stack is that base alone.
    public mutating func select(_ newBase: NavigationBase) {
        base = newBase
        settings = []
    }

    /// The session on screen changed, by whatever path (a tap, a new session, a notification, an
    /// agent's request): it is the new base, alone. With none any more (it was closed) nobody went
    /// anywhere: Settings stays, over the home.
    public mutating func follow(session id: UUID?) {
        if let id { select(.session(id)) } else { rebase(session: nil) }
    }

    /// The base under what is on screen, which stays: the session already there when the window
    /// shows, or the home once its session is gone (a project's page is still itself).
    public mutating func rebase(session id: UUID?) {
        if let id {
            base = .session(id)
        } else if case .session = base {
            base = .home
        }
    }

    /// The base stays and Settings goes: what leaving Settings for the same base does.
    public mutating func close() {
        settings = []
    }

    /// Only a section entry counts as seen: a page reached by a link was not entered by its section.
    private mutating func remember() {
        for case .section(let seen) in settings.reversed() {
            lastSection = seen
            return
        }
    }
}

import Observation

/// The app's one stack, shared by its views (the environment's `\.appNavigation`).
@Observable
public final class AppNavigationModel {
    /// The environment's default: one instance, since a new one on each read would redraw whoever reads it.
    static let unshown = AppNavigationModel(layout: .wide)

    public var stack: AppNavigation

    public init(layout: AppNavigation.Layout) {
        stack = AppNavigation(layout: layout)
    }
}

import SwiftUI

extension EnvironmentValues {
    /// The window's navigation stack. The Mac's and the iPad's windows put theirs; a view without
    /// one (a preview, the iPhone, which keeps its own `NavigationPath`) gets one no window shows.
    @Entry var appNavigation = AppNavigationModel.unshown
    /// Settings is drawn from the stack under its island (the iPad's detail): its pages go through
    /// the stack, and the island's back is the only one. False on the iPhone and in the sheet over
    /// the connection screen, which push on their own `NavigationStack`.
    @Entry var settingsInIsland = false
}
