// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import KoeWire
import SwiftUI

struct EngineSettingsSection: View {
    @Environment(EngineService.self) private var engineService
    @Environment(MacOpenPanels.self) private var openPanels
    @State private var identity: EngineInfoResult?
    @State private var showRestartConfirmation = false
    @State private var isRestarting = false
    @State private var restartError: String?

    private var model: EngineSettingsModel {
        EngineSettingsModel(service: engineService)
    }

    var body: some View {
        let model = model
        Section {
            if let engineName = openPanels.engineHost?.engineName, engineName.name != nil {
                EngineNameEditor(model: engineName)
                EngineColorPicker(model: engineName)
            }

            LabeledContent(L10n.status) {
                HStack(spacing: 6) {
                    if model.state.isConnected { Circle().fill(.green).frame(width: 8, height: 8) }
                    Text(model.state.isConnected ? L10n.remoteAccessStateRunning : model.status)
                }
            }
            if let detail = model.detail {
                Text(detail).font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
            }
            if let info = model.connectedInfo {
                EngineVersionRow(version: info.engineVersion, engine: identity?.engine)
                if let wait = model.restartWaitText {
                    Label(wait, systemImage: "clock.arrow.circlepath")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                if let fingerprint = identity?.fingerprint { EngineFingerprint(hex: fingerprint) }
            }

            LabeledContent(L10n.engineAgentLabel) {
                Button(L10n.engineOpenLoginItems) { model.openLoginItems() }
            }
            if let notice = model.notice {
                Label(notice, systemImage: "exclamationmark.triangle")
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }

            LabeledContent(L10n.engineCardLog) {
                Button(L10n.engineShowLog) {
                    revealLog(model.logPath ?? engineService.configuration.engineLogURL.path)
                }
            }

            HStack {
                Button {
                    showRestartConfirmation = true
                } label: {
                    Label(L10n.engineCardRestart, systemImage: "arrow.clockwise")
                }
                .buttonStyle(.bordered)
                .disabled(!model.canRestart || isRestarting)
                .confirmationDialog(L10n.engineRestartConfirmTitle,
                                    isPresented: $showRestartConfirmation,
                                    titleVisibility: .visible) {
                    Button(L10n.engineRestartConfirmButton, role: .destructive) { restart(model) }
                    Button(L10n.cancel, role: .cancel) {}
                } message: {
                    Text(L10n.engineRestartConfirmMessage)
                }
                if isRestarting {
                    ProgressView().controlSize(.small)
                }
            }

            if let restartError {
                Text(restartError)
                    .font(.caption)
                    .foregroundStyle(.red)
            }
        } header: {
            Label(L10n.engine, systemImage: "cpu")
        }
        .task(id: engineService.state.isConnected) {
            identity = nil
            guard engineService.state.isConnected, let client = engineService.client else { return }
            let info = try? await client.call(RPCMethods.EngineInfo.self, .init(), timeout: .seconds(5))
            if !Task.isCancelled { identity = info }
        }
        .onAppear { model.appeared() }
    }

    private func restart(_ model: EngineSettingsModel) {
        isRestarting = true
        restartError = nil
        Task {
            restartError = await model.restart()
            isRestarting = false
        }
    }

    private func revealLog(_ path: String) {
        let url = URL(fileURLWithPath: path)
        if FileManager.default.fileExists(atPath: path) {
            NSWorkspace.shared.activateFileViewerSelecting([url])
        } else {
            NSWorkspace.shared.open(url.deletingLastPathComponent())
        }
    }
}
