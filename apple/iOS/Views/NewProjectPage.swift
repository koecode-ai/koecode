// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// «New project» on the iPhone and iPad, pushed in «New session»'s sheet: the project as the
// lists will show it, its name, its root folder (the engine's folder browser, pushed in turn),
// its agent and model, its colour, its icon and its picture, the same fields as the Mac's and
// the desktop's. Nothing goes to the engine here: «Continue» hands the project back to «New
// session» (`NewProjectForm`), which makes it with its session.

import PhotosUI
import SwiftUI
import UIKit
import UniformTypeIdentifiers

struct NewProjectPage: View {
    /// What is filled in, kept by the sheet: going back and returning loses nothing.
    @Bindable var form: NewProjectForm
    /// The engine the project is created in.
    let engine: HostConnection
    let chooseFolder: () -> Void
    let onContinue: () -> Void

    /// The icons in a row: the iPad's sheet has room for ten.
    @State private var iconColumns = 7
    @FocusState private var isNameFocused: Bool
    @State private var showingPhotos = false
    @State private var showingFiles = false
    @State private var photo: PhotosPickerItem?

    private var agentForm: SessionAgentForm {
        SessionAgentForm(agents: engine.sessionAgents, selection: form.agent)
    }

    var body: some View {
        Form {
            identity
            folder
            Section {
                SessionAgentRows(form: agentForm, selection: $form.agent)
            } footer: {
                VStack(alignment: .leading, spacing: 6) {
                    if let reason = agentForm.blockReason {
                        Label(reason, systemImage: "exclamationmark.circle")
                    }
                    Text(L10n.projectAgentNote)
                }
            }
            Section(L10n.projectColor) {
                ProjectColorSwatches(selected: form.color, size: 32, choose: form.choose(color:))
            }
            Section(L10n.projectIcon) {
                ProjectIconGrid(selected: form.icon, color: form.color, isDimmed: form.picture != nil,
                                columns: iconColumns, size: 38, choose: form.choose(icon:))
                    .padding(.vertical, 2)
                    .onGeometryChange(for: Int.self) { $0.size.width > 420 ? 10 : 7 } action: { iconColumns = $0 }
            }
            picture
            // «Continue» goes back to «New session», whose «Create» makes both.
            Section {
            } footer: {
                Text(L10n.newProjectForSessionNote)
            }
        }
        .listSectionSpacing(.compact)
        .navigationTitle(L10n.newProject)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button(L10n.newProjectContinue, action: onContinue)
                    .buttonStyle(.borderedProminent)
                    .disabled(!form.isComplete(connected: engine.isConnected))
            }
        }
        .onAppear {
            if form.name.isEmpty { isNameFocused = true }
        }
        // The colour the engine would give, once there is an engine to ask.
        .task(id: engine.isConnected) {
            guard engine.isConnected else { return }
            await form.loadColor(from: engine.engineProvider)
        }
        .photosPicker(isPresented: $showingPhotos, selection: $photo, matching: .images)
        .onChange(of: photo) { _, item in
            guard let item else { return }
            photo = nil
            Task { @MainActor in
                form.choose(picture: try? await item.loadTransferable(type: Data.self))
            }
        }
        .fileImporter(isPresented: $showingFiles, allowedContentTypes: [.png, .jpeg, .gif]) { result in
            guard case .success(let url) = result else { return }
            let scoped = url.startAccessingSecurityScopedResource()
            defer { if scoped { url.stopAccessingSecurityScopedResource() } }
            form.choose(picture: try? Data(contentsOf: url))
        }
    }

    // MARK: The project's look and name

    private var identity: some View {
        Section {
            VStack(spacing: 14) {
                preview
                TextField(L10n.projectName, text: Binding(get: { form.name }, set: form.type(name:)))
                    .font(.title3.weight(.semibold))
                    .multilineTextAlignment(.center)
                    .submitLabel(.done)
                    .focused($isNameFocused)
                    .padding(.vertical, 10)
                    .padding(.horizontal, 12)
                    .background(Color(.tertiarySystemFill), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            }
            .padding(.vertical, 6)
        }
    }

    /// The project's picture, or its icon in its colour.
    @ViewBuilder
    private var preview: some View {
        let color = (form.color ?? .default).color
        Group {
            if let picture = form.picture, let image = UIImage(data: picture) {
                Image(uiImage: image)
                    .resizable()
                    .scaledToFit()
                    .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
            } else {
                Image(systemName: form.icon.rawValue)
                    .font(.system(size: 34))
                    .foregroundStyle(color)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(color.opacity(0.15), in: RoundedRectangle(cornerRadius: 18, style: .continuous))
            }
        }
        .frame(width: 72, height: 72)
        .accessibilityHidden(true)
    }

    // MARK: The folder

    private var folder: some View {
        Section {
            Button {
                isNameFocused = false
                chooseFolder()
            } label: {
                HStack {
                    Label(L10n.newProjectFolder, systemImage: "folder")
                        .foregroundStyle(.primary)
                    Spacer()
                    Text(form.shownFolder ?? L10n.choose)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Image(systemName: "chevron.forward")
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(.tertiary)
                        .accessibilityHidden(true)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(!engine.isConnected)
        } footer: {
            if !engine.isConnected {
                Label(L10n.engineDataOffline, systemImage: "exclamationmark.circle")
            } else {
                Text(L10n.selectNewProjectFolder)
            }
        }
    }

    // MARK: The picture

    private var picture: some View {
        Section {
            HStack(spacing: 16) {
                Menu {
                    Button(L10n.pictureFromPhotos, systemImage: "photo.on.rectangle") { showingPhotos = true }
                    Button(L10n.pictureFromFiles, systemImage: "folder") { showingFiles = true }
                } label: {
                    Label(form.picture == nil ? L10n.projectPictureSelect : L10n.projectPictureChange, systemImage: "photo")
                }
                Spacer()
                if form.picture != nil {
                    Button(L10n.projectPictureRemove, role: .destructive, action: form.removePicture)
                }
            }
            .buttonStyle(.borderless)
        } header: {
            Text(L10n.newProjectPicture)
        } footer: {
            VStack(alignment: .leading, spacing: 6) {
                if let problem = form.pictureProblem {
                    Label(problem, systemImage: "exclamationmark.circle")
                }
                Text(L10n.projectPictureNote)
            }
        }
    }
}
