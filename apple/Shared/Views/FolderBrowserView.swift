// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// The engine's folders, where «New project» chooses its root folder (`FolderBrowser`): where the
/// open folder is, the one above, the folders inside it and «New folder…». Whoever shows it gives
/// it its title and its «Use» button, on while `FolderBrowser.canUse`.
struct FolderBrowserView: View {
    let browser: FolderBrowser
    /// A new folder was named: its path, which the engine makes with the project.
    let onNewFolder: (String) -> Void

    @State private var isNaming = false
    @State private var newName = ""
    /// Why the last name typed cannot be a folder's here.
    @State private var nameProblem: String?

    var body: some View {
        List {
            if let failure = browser.failure {
                failureSection(failure)
            } else if let listing = browser.listing {
                crumbsSection(listing)
                foldersSection(listing)
                newFolderSection
            } else {
                HStack {
                    Spacer()
                    ProgressView()
                    Spacer()
                }
                .listRowBackground(Color.clear)
            }
        }
        .disabled(browser.isLoading)
        .task {
            if browser.listing == nil { await browser.open(nil) }
        }
        // Another folder: a name refused in the last one says nothing here.
        .onChange(of: browser.listing?.path) { nameProblem = nil }
        .alert(L10n.newFolder, isPresented: $isNaming) {
            TextField(L10n.newSessionName, text: $newName)
                .autocorrectionDisabled()
            Button(L10n.folderUse, action: useNewFolder)
            Button(L10n.cancel, role: .cancel) {}
        } message: {
            Text(L10n.newFolderNote)
        }
    }

    // MARK: Where it is

    private func crumbsSection(_ listing: FolderBrowser.Listing) -> some View {
        Section {
            ScrollView(.horizontal) {
                HStack(spacing: 6) {
                    ForEach(browser.crumbs) { crumb in
                        if crumb != browser.crumbs.first {
                            Image(systemName: "chevron.forward")
                                .font(.caption2.weight(.semibold))
                                .foregroundStyle(.tertiary)
                                .accessibilityHidden(true)
                        }
                        Button {
                            open(crumb.path)
                        } label: {
                            if crumb.isHome {
                                Label(crumb.name, systemImage: "house")
                                    .labelStyle(.titleAndIcon)
                            } else {
                                Text(crumb.name)
                            }
                        }
                        .buttonStyle(.borderless)
                        .disabled(crumb == browser.crumbs.last)
                    }
                }
            }
            .scrollIndicators(.hidden)
            // A path longer than the row shows its end, the open folder.
            .defaultScrollAnchor(.trailing, for: .initialOffset)
            .defaultScrollAnchor(.trailing, for: .sizeChanges)
        } footer: {
            if let project = listing.project {
                Label(L10n.newProjectFolderTaken(project: project), systemImage: "exclamationmark.circle")
                    .modifier(WrappedFooter())
            }
        }
    }

    // MARK: The folders

    private func foldersSection(_ listing: FolderBrowser.Listing) -> some View {
        Section {
            if listing.parent != nil {
                Button { Task { await browser.goUp() } } label: {
                    Label(L10n.folderGoUp, systemImage: "arrow.up")
                }
                .buttonStyle(.borderless)
            }
            if listing.folders.isEmpty {
                Text(L10n.folderNoSubfolders)
                    .foregroundStyle(.secondary)
            }
            ForEach(listing.folders) { folder in
                row(folder)
            }
        } footer: {
            VStack(alignment: .leading, spacing: 6) {
                if listing.isTruncated {
                    Label(L10n.foldersTruncated, systemImage: "ellipsis.circle")
                }
                Text(L10n.folderBrowserNote)
            }
            .modifier(WrappedFooter())
        }
    }

    private func row(_ folder: FolderBrowser.Folder) -> some View {
        Button { Task { await browser.enter(folder) } } label: {
            HStack {
                Label {
                    Text(folder.name)
                        .foregroundStyle(folder.project == nil ? .primary : .tertiary)
                } icon: {
                    Image(systemName: "folder.fill")
                        .foregroundStyle(folder.project == nil ? AnyShapeStyle(.tint) : AnyShapeStyle(.tertiary))
                }
                .lineLimit(1)
                .truncationMode(.middle)
                Spacer()
                if let project = folder.project {
                    Text(L10n.folderTakenBy(project: project))
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                } else {
                    Image(systemName: "chevron.forward")
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(.tertiary)
                        .accessibilityHidden(true)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(folder.project != nil)
    }

    private var newFolderSection: some View {
        Section {
            Button {
                if nameProblem == nil { newName = "" }
                isNaming = true
            } label: {
                Label(L10n.newFolderEllipsis, systemImage: "folder.badge.plus")
            }
            .buttonStyle(.borderless)
        } footer: {
            if let nameProblem {
                Label(nameProblem, systemImage: "exclamationmark.circle")
                    .modifier(WrappedFooter())
            }
        }
    }

    // MARK: What did not open

    private func failureSection(_ failure: FolderBrowser.Failure) -> some View {
        Section {
            Label {
                Text(failure.reason)
            } icon: {
                Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.orange)
            }
            Button(L10n.retry) { Task { await browser.retry() } }
            // At the home itself there is nowhere else to go but the form.
            if browser.listing != nil || failure.path != nil {
                Button(L10n.back) { Task { await browser.goBack() } }
            }
        }
    }

    private func open(_ path: String) {
        Task { await browser.open(path) }
    }

    private func useNewFolder() {
        switch browser.newFolder(named: newName) {
        case .path(let path):
            nameProblem = nil
            onNewFolder(path)
        case .refused(let reason):
            nameProblem = reason
        }
    }
}

/// A section's footer in as many lines as it needs, also in the Mac's lists, which cut theirs to
/// one and draw it as a heading.
private struct WrappedFooter: ViewModifier {
    func body(content: Content) -> some View {
        #if os(macOS)
        content
            .font(.caption)
            .foregroundStyle(.secondary)
            .lineLimit(nil)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.vertical, 4)
        #else
        content
        #endif
    }
}
