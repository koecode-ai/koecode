// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// The names of the places of the navigation stack, which the stack itself does not know: the
/// session or project on the base, an engine's and a license's.
struct NavigationPlaceNames {
    var session: (UUID) -> String? = { _ in nil }
    var project: (UUID) -> String? = { _ in nil }
    var engine: (UUID) -> String? = { _ in nil }
    var license: (String) -> String? = { $0 }

    /// The base as a place: the session's name, Koe, the home or the project's name.
    func name(of base: NavigationBase) -> String {
        switch base {
        case .home: return L10n.navigationHome
        case .koe: return L10n.settingsKoe
        case .session(let id): return session(id) ?? L10n.navigationHome
        case .project(let id): return project(id) ?? L10n.navigationHome
        }
    }

    /// A Settings entry as a place: its section's or its page's name.
    func name(of route: SettingsRoute) -> String {
        switch route {
        case .root: return L10n.settings
        case .section(let category): return category.displayName
        case .engine(let id): return engine(id) ?? L10n.engineFallbackName
        case .licenses: return L10n.settingsLicenses
        case .license(let id): return license(id) ?? id
        }
    }
}

/// Where the back button and the stack's menu lead: the base, or an entry of Settings.
enum NavigationPlace: Equatable {
    case base(NavigationBase)
    case settings(SettingsRoute)
}

/// The island of Settings on the Mac and the iPad, read from the stack: the breadcrumbs
/// (Settings › Engines › Mac mini), whether the back button shows and what it says, and the
/// stack's menu that holding it down opens. Pure: the views draw it and the tests check it.
struct SettingsIsland: Equatable {
    /// One breadcrumb. `target` is the `up` it does when pressed, nil when it cannot be pressed
    /// («Settings», whose root is the sidebar, and the last one, which is where you are).
    struct Crumb: Equatable {
        let title: String
        let target: SettingsRoute?
        /// The last one: in the text's colour and bold; the others grey.
        let isCurrent: Bool
    }

    /// An entry of the stack's menu: a place below the top, and how many `back` reach it.
    struct MenuEntry: Equatable {
        let title: String
        let place: NavigationPlace
        let steps: Int
    }

    let crumbs: [Crumb]
    /// The back button's place, nil with the base alone (no button).
    let backPlace: NavigationPlace?
    /// The back button's label and tooltip: «Back to {place}», naming the session when it leads there.
    let backLabel: String?
    /// The stack's menu, the nearest place first, ending on the base.
    let menu: [MenuEntry]

    var showsBack: Bool { backPlace != nil }

    init(_ stack: AppNavigation, names: NavigationPlaceNames) {
        crumbs = Self.crumbs(stack, names: names)
        let below = Self.places(below: stack, names: names)
        menu = below.enumerated().map { MenuEntry(title: $1.title, place: $1.place, steps: $0 + 1) }
        backPlace = menu.first?.place
        backLabel = menu.first.map { L10n.backTo(place: $0.title) }
    }

    /// The tooltip with the platform's other shortcut (Esc is common): ⌘[ on the Mac.
    func backHelp(shortcut: String?) -> String? {
        guard let place = menu.first?.title else { return nil }
        guard let shortcut else { return L10n.backTo(place: place) }
        return L10n.backToShortcut(place: place, shortcut: shortcut)
    }

    /// «Settings», then the top entry's section when the top is a page of it, then the top. The
    /// section of a page is pressed (`up` swaps the page for it, even when it is not in the stack).
    private static func crumbs(_ stack: AppNavigation, names: NavigationPlaceNames) -> [Crumb] {
        guard let top = stack.top else { return [] }
        var crumbs = [Crumb(title: L10n.settings, target: nil, isCurrent: top == .root)]
        if top == .root { return crumbs }
        for parent in parents(of: top, in: stack) {
            crumbs.append(Crumb(title: names.name(of: parent), target: parent, isCurrent: false))
        }
        crumbs.append(Crumb(title: names.name(of: top), target: nil, isCurrent: true))
        return crumbs
    }

    /// The levels between «Settings» and the top, the outermost first.
    private static func parents(of top: SettingsRoute, in stack: AppNavigation) -> [SettingsRoute] {
        if case .section = top { return [] }
        if let section = top.section { return [.section(section)] }
        // A page with no section of its own (a license): what it was opened from, up to its section.
        let below = stack.settings.dropLast()
        guard let section = below.lastIndex(where: { if case .section = $0 { true } else { false } }) else { return [] }
        return Array(below[section...])
    }

    /// The places below the top, the nearest first: the Settings entries, then the base.
    private static func places(below stack: AppNavigation,
                               names: NavigationPlaceNames) -> [(title: String, place: NavigationPlace)] {
        guard !stack.settings.isEmpty else { return [] }
        let entries = stack.settings.dropLast().reversed().map {
            (title: names.name(of: $0), place: NavigationPlace.settings($0))
        }
        return entries + [(title: names.name(of: stack.base), place: .base(stack.base))]
    }
}

extension AppNavigation {
    /// Down to an entry of the stack's menu: as many `back` as it is below the top.
    mutating func back(steps: Int) {
        for _ in 0..<max(0, steps) { back() }
    }
}
