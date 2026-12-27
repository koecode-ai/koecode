// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the window shows with no session open: the home (Shared/Home/HomeView.swift) with the
// Mac's ways in, or the own engine's state when it cannot be reached.

import SwiftUI

/// The home on the Mac: the three ways in. «Create your first project» is the sidebar's «New
/// project» (the window asks the sidebar for it), the voice card opens the guide's sheet on
/// «Talking to the agent», and «Pair your phone» the pairing sheet of Settings › Devices, its state
/// from the engine's paired devices (`EngineDevicesModel`, the list Settings › Devices shows).
struct MacHomeView: View {
    var onNewProject: () -> Void
    /// Koe's session with the request typed in its chat.
    var onAskKoe: (String) -> Void
    @Environment(MacOSServices.self) private var macOSServices
    @State private var showsPairing = false

    /// The window's view captures open a card's sheet over the home (ViewCaptureTests).
    static let openForCaptures = Notification.Name("MacHomeView.openForCaptures")

    var body: some View {
        let devices = macOSServices.engineDevices
        HomeView(actions: HomeActions(
            createProject: onNewProject,
            openVoiceGuide: { Self.openVoiceGuide() },
            phone: HomePhone(state: Self.phoneState(devices.devices), link: { showsPairing = true }),
            openGuide: { GuideNavigation.shared.open(.quickstart) },
            openKoeGuide: { GuideNavigation.shared.open(.koe) },
            askKoe: onAskKoe
        ))
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color(nsColor: .textBackgroundColor))
        .onAppear { devices.begin() }
        .onDisappear { devices.end() }
        .sheet(isPresented: $showsPairing) {
            PairingSheetView()
        }
        .onReceive(NotificationCenter.default.publisher(for: Self.openForCaptures)) { note in
            switch note.object as? String {
            case HomeWay.project.rawValue: onNewProject()
            case HomeWay.voice.rawValue: Self.openVoiceGuide()
            case HomeWay.phone.rawValue: showsPairing = true
            default: break
            }
        }
    }

    /// The voice card: the guide on «Talking to the agent».
    private static func openVoiceGuide() {
        GuideNavigation.shared.open(.voice)
    }

    /// The phone card's state from the engine's paired devices.
    static func phoneState(_ devices: [EngineDevice]) -> HomePhoneState {
        HomePhoneState(devices: devices.map {
            HomePhoneState.Device(name: $0.name, connected: $0.connected, pairedAt: $0.pairedAt)
        })
    }
}

/// The Mac's own engine could not be reached (or will not talk to this app) and no session is
/// known: its state, why, a retry and the way to its settings, instead of the welcome.
struct EngineUnreachableView: View {
    let service: EngineService
    var onOpenSettings: () -> Void
    @Environment(\.macNoticeRouter) private var router
    @State private var retrying = false

    var body: some View {
        if let notice = service.presentation.notice, let router {
            EngineOfflineExplanation(notice: notice, actions: router.actions(
                MacEngines.localKey, name: router.engines.localEngineName() ?? L10n.enginesThisComputer))
                .frame(width: 330)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            stopped
        }
    }

    private var stopped: some View {
        let model = EngineSettingsModel(service: service)
        return ContentUnavailableView {
            Label(model.status, systemImage: "bolt.horizontal.circle")
        } description: {
            if let detail = model.detail {
                Text(detail)
            }
        } actions: {
            Button(L10n.retry) {
                retrying = true
                Task { @MainActor in
                    _ = try? await service.engine()
                    retrying = false
                }
            }
            .disabled(retrying)
            Button(L10n.engineOpenSettings, action: onOpenSettings)
                .buttonStyle(.link)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

extension NoSessionPlaceholder {
    /// The Mac, with its one engine. While the sessions left running reopen it stays neutral;
    /// an engine that failed, stopped or speaks another protocol shows its state even with
    /// sessions known, since none of them would open.
    static func mac(engine: EngineServiceState, listsLoaded: Bool, restoring: Bool, hasSessions: Bool) -> Self {
        let lists: EngineLists
        switch engine {
        case .failed, .stopped, .appTooOld, .versionMismatch: lists = .unreachable
        case .unused, .starting, .updating, .connected: lists = listsLoaded ? .loaded : .waiting
        }
        if lists == .unreachable { return .unreachable }
        if restoring { return .loading }
        return resolve(engines: [lists], hasSessions: hasSessions)
    }
}
