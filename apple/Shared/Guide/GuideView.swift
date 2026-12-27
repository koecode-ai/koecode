// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The in-app guide: a side index with one page per topic on wide layouts
// (Mac window, iPad), and an index list that pushes pages on compact width
// (iPhone). On the Mac and the iPad it is a sheet over the app's window,
// opened through `GuideNavigation.open`.

import SwiftUI

/// The guide's state: the page it shows and whether its sheet is up over the app's window (the Mac
/// and the iPad). Every way into the guide there (Help menu, the «?» of the tabs and screens, the
/// home, the what's-new notes) goes through `open`; the iPhone pushes its pages instead.
@MainActor @Observable
final class GuideNavigation {
    static let shared = GuideNavigation()
    var selection: GuidePage? = .quickstart
    /// The guide's sheet is up (`guideSheet()`).
    var isPresented = false
    /// Bumped when the page is chosen from outside the index (a way into the guide, a link in a
    /// page): the index scrolls to it. A tap in the index changes only `selection`, so the index
    /// stays where it is.
    private(set) var revealCount = 0

    /// The guide's sheet, on `page`, or on the page it showed last.
    func open(_ page: GuidePage? = nil) {
        if let page {
            show(page)
        }
        isPresented = true
    }

    /// `page`, chosen from outside the index, with the guide up or not.
    func show(_ page: GuidePage) {
        selection = page
        revealCount += 1
    }

    func close() {
        isPresented = false
    }
}

struct GuideView: View {
    @Bindable private var navigation = GuideNavigation.shared
    /// Shows «Close» (the guide presented as a sheet).
    var showsCloseButton = false
    #if os(iOS)
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    /// Both columns from the start: the index shows with the page, even in portrait.
    @State private var iPadColumns = NavigationSplitViewVisibility.all
    #else
    @FocusState private var indexFocused: Bool
    @Environment(\.controlActiveState) private var controlActiveState
    @State private var focusedOnKey = false
    #endif

    var body: some View {
        #if os(iOS)
        if horizontalSizeClass == .compact {
            NavigationStack {
                GuideIndexList()
                    .navigationTitle(L10n.guideTitle)
                    .navigationBarTitleDisplayMode(.inline)
                    .toolbar { closeToolbarItem }
            }
        } else {
            splitView
        }
        #else
        if showsCloseButton {
            sheetLayout
        } else {
            splitView
        }
        #endif
    }

    #if os(macOS)
    /// The guide as the Mac's sheet, laid out as the desktop's: «KoeCode Guide» on top, the index
    /// and the page, and «Close» at the bottom right. A sheet has no window bar to hold the title.
    private var sheetLayout: some View {
        VStack(spacing: 0) {
            HStack {
                Text(L10n.guideTitle)
                    .font(.headline)
                Spacer()
            }
            .padding(.horizontal, 20)
            .padding(.vertical, 14)
            Divider()
            splitView
                .toolbar(removing: .sidebarToggle)
            Divider()
            HStack {
                Spacer()
                closeButton
                    .buttonStyle(.borderedProminent)
            }
            .padding(12)
        }
        // The keyboard starts on the index, not on the first control of the page (a version's
        // «How it's used», whose focus ring came out beside it). The sheet turning key hands its
        // first responder to the key view loop, which would pass the index by: the index takes it
        // then, the first time.
        .defaultFocus($indexFocused, true)
        .onChange(of: controlActiveState, initial: true) { _, state in
            guard state == .key, !focusedOnKey else { return }
            focusedOnKey = true
            indexFocused = true
        }
    }
    #endif

    /// «Close», with Esc.
    private var closeButton: some View {
        Button(L10n.close) { navigation.close() }
            .keyboardShortcut(.cancelAction)
    }

    private var splitView: some View {
        NavigationSplitView(columnVisibility: columnVisibility) {
            ScrollViewReader { index in
                List(selection: $navigation.selection) {
                    ForEach(GuideIndex.bundled.guideSections) { section in
                        Section(section.title) {
                            ForEach(section.pages) { page in
                                Label(page.title, systemImage: page.symbol)
                                    .tag(page)
                                    .id(page)
                            }
                        }
                    }
                }
                // Room under the last page, which the index scrolls to as well (the Mac's List
                // ignores `contentMargins`; an inset reaches its scroll view on both).
                .safeAreaInset(edge: .bottom, spacing: 0) { Color.clear.frame(height: 12) }
                #if os(macOS)
                .focused($indexFocused)
                #endif
                // Opened on a page further down (the version history from the what's-new notes),
                // or moved to one with the guide up (Help › What's New, a «?», a link), the index
                // shows it chosen.
                .onAppear { reveal(in: index) }
                .onChange(of: navigation.revealCount) { reveal(in: index) }
            }
            .navigationTitle(L10n.guideTitle)
            #if os(macOS)
            .navigationSplitViewColumnWidth(min: 200, ideal: 230, max: 280)
            #endif
        } detail: {
            GuidePageView(page: navigation.selection ?? .quickstart)
                .id(navigation.selection)
                #if os(iOS)
                // On the page's bar, top right: still there with the index hidden.
                .toolbar { closeToolbarItem }
                #endif
        }
    }

    private func reveal(in index: ScrollViewProxy) {
        if let page = navigation.selection { index.scrollTo(page, anchor: .center) }
    }

    /// The Mac's sheet has no button to show the index again: it stays (a drag on its divider
    /// cannot fold it away). The iPad keeps its button and lets it go.
    private var columnVisibility: Binding<NavigationSplitViewVisibility> {
        #if os(macOS)
        .constant(.all)
        #else
        $iPadColumns
        #endif
    }

    #if os(iOS)
    @ToolbarContentBuilder
    private var closeToolbarItem: some ToolbarContent {
        if showsCloseButton {
            ToolbarItem(placement: .confirmationAction) {
                closeButton
            }
        }
    }
    #endif
}

extension View {
    /// The guide's sheet over this window, up while `GuideNavigation.shared.isPresented`: on the
    /// root of the Mac's window and of the iPad's, the one way the guide shows there.
    func guideSheet() -> some View {
        modifier(GuideSheetPresenter())
    }
}

private struct GuideSheetPresenter: ViewModifier {
    @Bindable private var navigation = GuideNavigation.shared
    #if os(macOS)
    @State private var windowSize = CGSize(width: 1280, height: 800)
    #endif

    func body(content: Content) -> some View {
        #if os(macOS)
        content
            .onGeometryChange(for: CGSize.self) { $0.size } action: { windowSize = $0 }
            .sheet(isPresented: $navigation.isPresented) {
                let size = GuideSheetSize.fitting(windowSize)
                GuideView(showsCloseButton: true)
                    .frame(width: size.width, height: size.height)
            }
            .onDisappear { navigation.close() }
        #else
        content
            .sheet(isPresented: $navigation.isPresented) {
                GuideView(showsCloseButton: true)
                    .presentationSizing(.page)
            }
            // The root that holds the sheet goes (the iPad's window turns compact and takes the
            // iPhone's stack, or the connection screen comes): the sheet goes with it, never to
            // come back on its own once the root returns.
            .onDisappear { navigation.close() }
        #endif
    }
}

#if os(macOS)
/// The guide's sheet on the Mac: as large as reads well, inside the window with a margin round it.
enum GuideSheetSize {
    static let preferred = CGSize(width: 980, height: 720)
    static let minimum = CGSize(width: 640, height: 460)
    static let margin: CGFloat = 96

    static func fitting(_ window: CGSize) -> CGSize {
        CGSize(width: max(minimum.width, min(preferred.width, window.width - margin)),
               height: max(minimum.height, min(preferred.height, window.height - margin)))
    }
}
#endif

/// Index as a plain list that pushes each page; usable inside any existing
/// NavigationStack (iPhone settings, compact sheet).
struct GuideIndexList: View {
    var body: some View {
        List {
            ForEach(GuideIndex.bundled.guideSections) { section in
                Section(section.title) {
                    ForEach(section.pages) { page in
                        NavigationLink {
                            GuidePageView(page: page, guideLink: .push)
                        } label: {
                            Label(page.title, systemImage: page.symbol)
                        }
                    }
                }
            }
        }
    }
}

struct GuidePageView: View {
    let page: GuidePage
    /// How the version history's links reach other pages: selection in the
    /// split view, or a push where the guide is a NavigationStack.
    var guideLink: WhatsNewGuideLink = .select

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                if page.showsIllustration {
                    GuideIllustration(name: page.illustration)
                }
                Text(page.title)
                    .font(.largeTitle.weight(.bold))
                if page == .whatsNew {
                    WhatsNewHistoryView(guideLink: guideLink)
                } else if let markdown = page.markdown {
                    ForEach(Array(GuideBlock.split(markdown).enumerated()), id: \.offset) { _, block in
                        switch block {
                        case .text(let text):
                            MarkdownDocumentView(text: text)
                        case .illustration(let name):
                            GuideIllustration(name: name)
                        }
                    }
                } else {
                    Text(L10n.guideUnavailable)
                        .foregroundStyle(.secondary)
                }
            }
            .frame(maxWidth: 720, alignment: .leading)
            .padding(.horizontal, 24)
            .padding(.vertical, 20)
            .frame(maxWidth: .infinity)
        }
        #if os(iOS)
        .navigationTitle(page.title)
        .navigationBarTitleDisplayMode(.inline)
        #endif
        .environment(\.openURL, OpenURLAction { url in
            guard let target = GuidePage(guideURL: url) else { return .systemAction }
            follow(target)
            return .handled
        })
        .modifier(GuideLinkDestination(linkedPage: $linkedPage, enabled: guideLink.pushes))
    }

    @State private var linkedPage: GuidePage?

    private func follow(_ target: GuidePage) {
        switch guideLink {
        case .select: GuideNavigation.shared.show(target)
        case .push: linkedPage = target
        case .open(let open): open(target)
        }
    }
}

/// Pushes a linked page; only inside a NavigationStack, since a destination
/// outside one is ignored with a runtime warning.
struct GuideLinkDestination: ViewModifier {
    @Binding var linkedPage: GuidePage?
    let enabled: Bool

    func body(content: Content) -> some View {
        if enabled {
            content.navigationDestination(item: $linkedPage) { page in
                GuidePageView(page: page, guideLink: .push)
            }
        } else {
            content
        }
    }
}

private extension WhatsNewGuideLink {
    var pushes: Bool {
        if case .push = self { return true }
        return false
    }
}

/// A page body split around `![](asset-name)` lines, so a page can carry
/// extra illustrations between its Markdown sections.
enum GuideBlock: Equatable {
    case text(String)
    case illustration(String)

    static func split(_ markdown: String) -> [GuideBlock] {
        var blocks: [GuideBlock] = []
        var pending: [String] = []
        func flush() {
            let text = pending.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
            if !text.isEmpty { blocks.append(.text(text)) }
            pending = []
        }
        for line in markdown.components(separatedBy: "\n") {
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("!["), trimmed.hasSuffix(")"), !trimmed.contains("](sf:"),
               let open = trimmed.range(of: "](") {
                flush()
                blocks.append(.illustration(String(trimmed[open.upperBound..<trimmed.index(before: trimmed.endIndex)])))
            } else {
                pending.append(line)
            }
        }
        flush()
        return blocks
    }
}

struct GuideIllustration: View {
    let name: String

    var body: some View {
        Image(name)
            .resizable()
            .aspectRatio(2, contentMode: .fit)
            .frame(maxWidth: 640)
            .frame(maxWidth: .infinity)
            .accessibilityHidden(true)
    }
}
