// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
#if os(iOS)

import os
import SwiftUI
import UniformTypeIdentifiers

public struct SharedRecordingSettingsView: View {
    @Environment(CloudSettingsService.self) var cloudSettings

    @State private var showExportFolderPicker = false
    @State private var exportFolderPath: String?
    @State private var exportFolderUnavailable = false
    #if os(iOS)
    @State private var streamingServices: [StreamingService] = []
    @State private var editingService: StreamingService?
    #endif

    public init() {}

    public var body: some View {
        @Bindable var settings = cloudSettings

        Form {
            // MARK: - Conversation in recording mode
            Section {
                VStack(alignment: .leading, spacing: 4) {
                    HStack {
                        Text(L10n.silenceDurationRecording)
                        Spacer()
                        Text(cloudSettings.silenceDurationRecording.formatted(.number.precision(.fractionLength(1))) + " s")
                            .foregroundColor(.secondary)
                            .frame(width: 45)
                    }
                    SettingsSlider(value: $settings.silenceDurationRecording, bounds: 0.3...2.0, step: 0.1)
                        .accessibilityLabel(L10n.silenceDurationRecording)
                        .onChange(of: cloudSettings.silenceDurationRecording) { _, _ in
                            NotificationCenter.default.post(name: .voiceSettingsChanged, object: nil)
                        }
                }
            } header: {
                Label(L10n.silenceDurationRecordingHeader, systemImage: "waveform.badge.mic")
            } footer: {
                Text(L10n.silenceDurationRecordingDescription)
            }

            // MARK: - Export of recorded takes
            Section {
                if let path = exportFolderPath {
                    VStack(alignment: .leading, spacing: 4) {
                        Text((path as NSString).lastPathComponent)
                        Text(path)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .lineLimit(2)
                            .truncationMode(.middle)
                        if exportFolderUnavailable {
                            Text(L10n.recordingExportFolderUnavailable)
                                .font(.caption)
                                .foregroundStyle(.orange)
                        }
                    }
                    HStack {
                        Button(L10n.recordingExportChangeFolder) {
                            showExportFolderPicker = true
                        }
                        Spacer()
                        Button(L10n.recordingExportRemoveFolder, role: .destructive) {
                            SessionRecordingExporter.clearFolder()
                            refreshExportFolderState()
                        }
                    }
                } else {
                    Button(L10n.recordingExportChooseFolder) {
                        showExportFolderPicker = true
                    }
                }
            } header: {
                Label(L10n.recordingExportHeader, systemImage: "externaldrive.badge.timemachine")
            } footer: {
                Text(L10n.recordingExportDescription)
            }

            // MARK: - Content overlay
            #if os(iOS)
            // Builds without KOE_GLASSES (the App Store one) never see the glasses.
            #if KOE_GLASSES
            if FeatureFlags.liveVideoSourceEnabled {
                GlassesSettingsSection()
            }
            #endif
            if FeatureFlags.contentOverlayRecordingEnabled {
                Section {
                    Picker(L10n.contentOverlayResolution, selection: $settings.contentOverlayVideoWidth) {
                        Text(L10n.contentOverlayResolution720p).tag(720)
                        Text(L10n.contentOverlayResolution1080p).tag(1080)
                    }
                    Picker(L10n.contentOverlayFrameRate, selection: $settings.contentOverlayFrameRate) {
                        Text(L10n.contentOverlayFrameRate24).tag(24)
                        Text(L10n.contentOverlayFrameRate30).tag(30)
                    }
                } header: {
                    Label(L10n.contentOverlayHeader, systemImage: "rectangle.stack.badge.play")
                }

                // MARK: - Streaming services
                // The RTMP stream leaves from this iPhone, and its key stays in this device's keychain.
                if FeatureFlags.liveStreamingEnabled {
                Section {
                    ForEach(streamingServices) { service in
                        Button {
                            editingService = service
                        } label: {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(service.name.isEmpty ? L10n.streamingServiceUnnamed : service.name)
                                    .foregroundStyle(.primary)
                                Text(service.url)
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                                    .lineLimit(1)
                                    .truncationMode(.middle)
                            }
                        }
                    }
                    .onDelete { offsets in
                        for index in offsets {
                            StreamingServiceStore.delete(streamingServices[index].id)
                        }
                        refreshStreamingServices()
                    }
                    Button {
                        editingService = StreamingService()
                    } label: {
                        Label(L10n.streamingAddService, systemImage: "plus")
                    }
                } header: {
                    Label(L10n.streamingServicesHeader, systemImage: "dot.radiowaves.left.and.right")
                } footer: {
                    Text(L10n.streamingServicesFooter)
                }
                }
            }
            #endif
        }
        .formStyle(.grouped)
        #if os(macOS)
        .scrollContentBackground(.hidden)
        #endif
        .fileImporter(isPresented: $showExportFolderPicker, allowedContentTypes: [.folder]) { result in
            if case .success(let url) = result {
                do {
                    try SessionRecordingExporter.setFolder(url)
                } catch {
                    Logger.ui.error("Recording export folder bookmark failed: \(error.localizedDescription)")
                }
            }
            refreshExportFolderState()
        }
        .task {
            refreshExportFolderState()
            #if os(iOS)
            refreshStreamingServices()
            #endif
        }
        #if os(iOS)
        .sheet(item: $editingService) { service in
            StreamingServiceEditor(service: service) {
                refreshStreamingServices()
            }
        }
        #endif
    }

    /// The folder's state is not observable: it is read on entering the view and after each change made
    /// here.
    private func refreshExportFolderState() {
        exportFolderPath = SessionRecordingExporter.displayPath
        exportFolderUnavailable = SessionRecordingExporter.isFolderUnavailable
    }

    #if os(iOS)
    private func refreshStreamingServices() {
        streamingServices = StreamingServiceStore.services()
    }
    #endif
}

#if os(iOS)
/// Adds or edits a streaming service. Its stream key is read from the keychain on opening and written
/// only when the user changes it; it never goes through CloudSettingsService (see StreamingServiceStore).
/// With another server in the form, the saved key is not offered: it was entered for the one before.
private struct StreamingServiceEditor: View {
    @Environment(\.dismiss) private var dismiss

    let service: StreamingService
    let onSave: () -> Void

    @State private var name: String
    @State private var url: String
    /// Its saved key is loaded in `.task` and not in the init, which runs inside SwiftUI's render pass:
    /// SecItemCopyMatching can block the main thread while the keychain is busy.
    @State private var key = StreamKeyField()
    @State private var saveFailed = false

    init(service: StreamingService, onSave: @escaping () -> Void) {
        self.service = service
        self.onSave = onSave
        _name = State(initialValue: service.name)
        _url = State(initialValue: service.url)
    }

    private var edited: StreamingService {
        StreamingService(id: service.id, name: name.trimmingCharacters(in: .whitespaces),
                         url: url.trimmingCharacters(in: .whitespaces))
    }

    private var isOfServer: Bool { edited.hasServer(service.url) }

    private var asksForKeyAgain: Bool { key.typed == nil && !key.saved.isEmpty && !isOfServer }

    private var streamKey: Binding<String> {
        Binding(get: { key.text(isOfServer: isOfServer) }, set: { key.give($0, isOfServer: isOfServer) })
    }

    private func save() {
        // The key first: without it the form stays open with everything typed.
        guard StreamingServiceStore.keys.save(key.typed?.trimmingCharacters(in: .whitespaces), changing: service, to: edited) else {
            saveFailed = true
            return
        }
        StreamingServiceStore.upsert(edited)
        onSave()
        dismiss()
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField(L10n.streamingServiceName, text: $name)
                    TextField(L10n.streamingServiceUrl, text: $url)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                Section {
                    SecureField(L10n.streamingServiceKey, text: streamKey)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                } footer: {
                    if saveFailed {
                        Text(L10n.streamingServiceKeyNotSaved).foregroundStyle(.red)
                    } else if asksForKeyAgain {
                        Text(L10n.streamingServiceKeyOtherServer).foregroundStyle(.orange)
                    } else {
                        Text(L10n.streamingServiceKeyNote)
                    }
                }
            }
            .navigationTitle(name.isEmpty ? L10n.streamingAddService : name)
            .navigationBarTitleDisplayMode(.inline)
            .task {
                if case .found(let saved) = StreamingServiceStore.keys.key(for: service) { key.saved = saved }
            }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(L10n.cancel) { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.save) { save() }
                        .disabled(edited.url.isEmpty)
                }
            }
        }
    }
}
#endif

#if os(iOS) && KOE_GLASSES
/// The Ray-Ban Meta glasses, off until the person turns them on: turning them on is what asks iOS
/// for Bluetooth.
private struct GlassesSettingsSection: View {
    @Environment(CloudSettingsService.self) private var cloudSettings
    @Environment(LiveVideoSourceManager.self) private var liveVideoSourceManager

    var body: some View {
        @Bindable var settings = cloudSettings
        Section {
            Toggle(L10n.glassesEnabled, isOn: Binding(
                get: { liveVideoSourceManager.glasses.isEnabled },
                set: { liveVideoSourceManager.setGlassesEnabled($0) }
            ))
            if liveVideoSourceManager.glasses.isEnabled {
                Picker(L10n.glassesStreamResolution, selection: $settings.glassesStreamResolution) {
                    Text(L10n.glassesStreamResolutionHigh).tag("high")
                    Text(L10n.glassesStreamResolutionMedium).tag("medium")
                    Text(L10n.glassesStreamResolutionLow).tag("low")
                }
            }
        } header: {
            Label(L10n.liveVideoSourceGlasses, systemImage: "eyeglasses")
        } footer: {
            Text(L10n.glassesEnabledDescription)
        }
    }
}
#endif

#Preview {
    SharedRecordingSettingsView()
        .environment(CloudSettingsService.shared)
}
#endif
