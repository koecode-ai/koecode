// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The header of the screens opened from the project's side bar (Plan, Contexto,
// MCP and Koe's Conocimiento): the tab's icon and title, the screen's short line,
// and a «?» that opens the guide's page for the screen, where its concepts are
// explained. The texts
// stay short on purpose: the explanations live in the guide.

import SwiftUI

struct ProjectScreenHeader<Actions: View>: View {
    let symbol: String
    let title: String
    var subtitle: String?
    let guidePage: GuidePage
    /// Off where the container already names the screen (the iPhone's sheets):
    /// only the line and the «?» stay.
    var showsTitle = true
    @ViewBuilder var actions: () -> Actions

    var body: some View {
        if showsTitle {
            HStack(alignment: .center, spacing: 12) {
                Image(systemName: symbol)
                    .font(.system(size: 24))
                    .foregroundStyle(Color.accentColor)
                    .frame(width: 34, height: 34)
                VStack(alignment: .leading, spacing: 2) {
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Text(title)
                            .font(.title2.weight(.semibold))
                        GuideHelpButton(page: guidePage)
                    }
                    if let subtitle {
                        subtitleText(subtitle)
                    }
                }
                Spacer(minLength: 8)
                actions()
            }
        } else {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                if let subtitle {
                    subtitleText(subtitle)
                }
                GuideHelpButton(page: guidePage)
                Spacer(minLength: 0)
                actions()
            }
        }
    }

    private func subtitleText(_ text: String) -> some View {
        Text(text)
            .font(.callout)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }
}

extension ProjectScreenHeader where Actions == EmptyView {
    init(symbol: String, title: String, subtitle: String? = nil, guidePage: GuidePage, showsTitle: Bool = true) {
        self.init(symbol: symbol, title: title, subtitle: subtitle, guidePage: guidePage,
                  showsTitle: showsTitle, actions: { EmptyView() })
    }
}

extension ProjectScreenHeader {
    /// The header of a side bar tab, with its icon and label.
    init(tab: SessionTab, subtitle: String? = nil, showsTitle: Bool = true,
         @ViewBuilder actions: @escaping () -> Actions) {
        self.init(symbol: tab.icon, title: tab.label, subtitle: subtitle,
                  guidePage: tab.guidePage ?? .projects, showsTitle: showsTitle, actions: actions)
    }
}

extension ProjectScreenHeader where Actions == EmptyView {
    init(tab: SessionTab, subtitle: String? = nil, showsTitle: Bool = true) {
        self.init(tab: tab, subtitle: subtitle, showsTitle: showsTitle, actions: { EmptyView() })
    }
}

extension SessionTab {
    /// The guide's page that explains the tab's screen, for the project's screens.
    var guidePage: GuidePage? {
        switch self {
        case .plan: .plans
        case .context, .knowledge: .knowledge
        case .mcp: .mcp
        case .sessions: .projects
        default: nil
        }
    }
}

/// The «?» of a screen: opens the guide on `page`. The Mac and the iPad show it as a sheet over the
/// window (`GuideNavigation.open`); the iPhone pushes the page.
struct GuideHelpButton: View {
    let page: GuidePage

    #if os(iOS)
    @Environment(\.pushesDetails) private var pushesDetails
    @State private var pushedPage: GuidePage?
    #endif

    var body: some View {
        Button(action: open) {
            Image(systemName: "questionmark.circle")
                .font(.body)
                .foregroundStyle(.secondary)
                .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .help(L10n.guideOpenPage(page: page.title))
        .accessibilityLabel(L10n.guideOpenPage(page: page.title))
        #if os(iOS)
        .modifier(GuideLinkDestination(linkedPage: $pushedPage, enabled: pushesDetails))
        #endif
    }

    private func open() {
        #if os(iOS)
        if pushesDetails {
            pushedPage = page
            return
        }
        #endif
        GuideNavigation.shared.open(page)
    }
}
