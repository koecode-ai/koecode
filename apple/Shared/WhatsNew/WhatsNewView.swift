// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The "Novedades" screen shown once after an update, and the version history
// page of the guide. Both are built from the same
// cards: illustrated for the big features, an SF Symbol for the rest, and a
// plain list for the minor changes.

import SwiftUI

/// How a card's "see in the guide" link reaches the page.
enum WhatsNewGuideLink {
    /// Selects the page in the guide's split view (Mac window, iPad sheet).
    case select
    /// Pushes the page inside the current NavigationStack (iPhone, iOS sheet).
    case push
    /// Lets the container decide (the Mac sheet closes and opens the guide's sheet).
    case open((GuidePage) -> Void)
}

struct WhatsNewPlatformChips: View {
    let platforms: [WhatsNewPlatform]

    var body: some View {
        HStack(spacing: 6) {
            ForEach(platforms, id: \.self) { platform in
                Label(platform.title, systemImage: platform.symbol)
                    .font(.caption.weight(.medium))
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .background(Capsule().fill(Color.primary.opacity(0.07)))
            }
        }
    }
}

struct WhatsNewFeatureCard: View {
    let feature: WhatsNewFeature
    let guideLink: WhatsNewGuideLink
    @State private var showsDetails = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let illustration = feature.illustration {
                Image(illustration)
                    .resizable()
                    .aspectRatio(2, contentMode: .fit)
                    .frame(maxWidth: .infinity)
                    .accessibilityHidden(true)
            }
            HStack(alignment: .top, spacing: 12) {
                if feature.illustration == nil {
                    Image(systemName: feature.symbol ?? "sparkles")
                        .font(.title3)
                        .foregroundStyle(.tint)
                        .frame(width: 36, height: 36)
                        .background(RoundedRectangle(cornerRadius: 9).fill(Color.accentColor.opacity(0.12)))
                        .accessibilityHidden(true)
                }
                VStack(alignment: .leading, spacing: 6) {
                    Text(feature.title)
                        .font(.title3.weight(.semibold))
                        .fixedSize(horizontal: false, vertical: true)
                    WhatsNewPlatformChips(platforms: feature.platforms)
                }
            }
            MarkdownDocumentView(text: feature.summary)
            if !feature.details.isEmpty {
                DisclosureGroup(isExpanded: $showsDetails) {
                    MarkdownDocumentView(text: feature.details)
                        .padding(.top, 6)
                } label: {
                    Text(L10n.whatsNewHowTo)
                        .font(.callout.weight(.medium))
                }
            }
            if let page = feature.guidePage {
                guideButton(page)
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 14).fill(Color.primary.opacity(0.04)))
        .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(Color.primary.opacity(0.08)))
    }

    @ViewBuilder
    private func guideButton(_ page: GuidePage) -> some View {
        let label = Label(L10n.whatsNewOpenGuide(page: page.title), systemImage: "book")
            .font(.callout)
        switch guideLink {
        case .select:
            Button { GuideNavigation.shared.show(page) } label: { label }
                .buttonStyle(.borderless)
        case .push:
            NavigationLink { GuidePageView(page: page, guideLink: .push) } label: { label }
                .buttonStyle(.borderless)
        case .open(let open):
            Button { open(page) } label: { label }
                .buttonStyle(.borderless)
        }
    }
}

struct WhatsNewItemsList: View {
    let items: [WhatsNewItem]

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(L10n.whatsNewMore)
                .font(.headline)
            ForEach(items, id: \.self) { item in
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Image(systemName: "circle.fill")
                        .font(.system(size: 5))
                        .foregroundStyle(.secondary)
                        .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 }
                    inline(item.text)
                        .fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 8)
                    if item.platforms.count < WhatsNewPlatform.allCases.count {
                        HStack(spacing: 4) {
                            ForEach(item.platforms, id: \.self) { platform in
                                Image(systemName: platform.symbol)
                                    .help(platform.title)
                                    .accessibilityLabel(platform.title)
                            }
                        }
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func inline(_ text: String) -> Text {
        InlineSymbol.text(text)
    }
}

/// One version: its heading, then its features and minor changes.
struct WhatsNewReleaseView: View {
    let release: WhatsNewRelease
    let guideLink: WhatsNewGuideLink
    /// The history shows a heading per version; the post-update sheet names
    /// the version in its title instead when there is only one.
    var showsHeading = true

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if showsHeading {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(L10n.whatsNewVersionHeading(version: release.version))
                        .font(.title2.weight(.bold))
                    if let date = release.date {
                        Text(date.formatted(date: .long, time: .omitted))
                            .foregroundStyle(.secondary)
                    }
                    if release.isDraft {
                        draftBadge
                    }
                }
            } else if release.isDraft {
                draftBadge
            }
            ForEach(release.features) { feature in
                WhatsNewFeatureCard(feature: feature, guideLink: guideLink)
            }
            if !release.items.isEmpty {
                WhatsNewItemsList(items: release.items)
                    .padding(.top, 4)
            }
        }
    }

    private var draftBadge: some View {
        Text(L10n.whatsNewDraft)
            .font(.caption.weight(.semibold))
            .foregroundStyle(.orange)
            .padding(.horizontal, 8)
            .padding(.vertical, 2)
            .background(Capsule().strokeBorder(Color.orange))
    }
}

/// Every version, newest first: the guide's "Novedades" page.
struct WhatsNewHistoryView: View {
    let guideLink: WhatsNewGuideLink

    var body: some View {
        let releases = WhatsNewCatalog.releases
        VStack(alignment: .leading, spacing: 32) {
            if releases.isEmpty {
                Text(L10n.whatsNewEmpty)
                    .foregroundStyle(.secondary)
            }
            ForEach(releases) { release in
                WhatsNewReleaseView(release: release, guideLink: guideLink)
            }
        }
    }
}

/// Shown once after an update.
struct WhatsNewSheet: View {
    let releases: [WhatsNewRelease]
    let guideLink: WhatsNewGuideLink
    /// Opens the full history; nil on iOS, where it is pushed in place.
    var onOpenHistory: (() -> Void)?
    let onDone: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    header
                    ForEach(releases) { release in
                        WhatsNewReleaseView(release: release, guideLink: guideLink, showsHeading: releases.count > 1)
                    }
                }
                .frame(maxWidth: 680, alignment: .leading)
                .padding(.horizontal, 24)
                .padding(.vertical, 24)
                .frame(maxWidth: .infinity)
            }
            Divider()
            HStack {
                historyButton
                Spacer()
                Button(L10n.whatsNewContinue, action: onDone)
                    .buttonStyle(.borderedProminent)
                    .keyboardShortcut(.defaultAction)
            }
            .padding(.horizontal, 24)
            .padding(.vertical, 14)
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(releases.count == 1 ? L10n.whatsNewVersionTitle(version: releases[0].version) : L10n.whatsNewTitle)
                .font(.largeTitle.weight(.bold))
            Text(L10n.whatsNewSubtitle)
                .foregroundStyle(.secondary)
            Label(L10n.whatsNewAskKoe, systemImage: "pawprint")
                .font(.callout)
                .foregroundStyle(.secondary)
                .padding(.top, 2)
        }
    }

    @ViewBuilder
    private var historyButton: some View {
        if let onOpenHistory {
            Button(L10n.whatsNewAllVersions, action: onOpenHistory)
        } else {
            NavigationLink(L10n.whatsNewAllVersions) {
                GuidePageView(page: .whatsNew, guideLink: .push)
            }
        }
    }
}

/// Presents `WhatsNewTracker`'s releases over the main window.
struct WhatsNewPresenter: ViewModifier {
    private var tracker: WhatsNewTracker { .shared }
    func body(content: Content) -> some View {
        content
            .sheet(isPresented: Binding(
                get: { !tracker.presented.isEmpty },
                set: { if !$0 { tracker.dismiss() } }
            )) {
                sheet
            }
            .task {
                // Let the window and the restored sessions settle first.
                try? await Task.sleep(for: .seconds(1))
                tracker.presentPending()
            }
    }

    #if os(macOS)
    /// A card's guide link or «All versions» on the Mac: this sheet goes and the guide's sheet
    /// (`guideSheet()`) comes, on `page`, over the same window.
    static func openGuide(_ page: GuidePage) {
        WhatsNewTracker.shared.dismiss()
        GuideNavigation.shared.open(page)
    }
    #endif

    @ViewBuilder
    private var sheet: some View {
        #if os(macOS)
        WhatsNewSheet(
            releases: tracker.presented,
            guideLink: .open { Self.openGuide($0) },
            onOpenHistory: { Self.openGuide(.whatsNew) },
            onDone: { tracker.dismiss() }
        )
        .frame(width: 640, height: 720)
        #else
        NavigationStack {
            WhatsNewSheet(releases: tracker.presented, guideLink: .push, onDone: { tracker.dismiss() })
                .navigationBarTitleDisplayMode(.inline)
        }
        .presentationSizing(.page)
        #endif
    }
}

extension View {
    func whatsNewPresenter() -> some View {
        modifier(WhatsNewPresenter())
    }
}
