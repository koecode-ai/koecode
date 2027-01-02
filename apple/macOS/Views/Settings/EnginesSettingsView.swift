// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import KoeWire
import SwiftUI

/// Settings › Engines: one card with a row per engine, this computer's first, then the remote
/// engines the Mac is paired with, and «Add engine…» under them; a row opens the engine's page
/// in place of the list.
struct EnginesSettingsView: View {
    @Environment(MacOSServices.self) private var services
    @Environment(EngineService.self) private var engineService
    @Environment(MacOpenPanels.self) private var openPanels
    @Environment(\.appNavigation) private var navigation
    @State private var showAddEngine = false

    var body: some View {
        let engines = services.macEngines
        let localName = openPanels.actions.localEngineDisplayName
        Group {
            switch engines.shownSettingsPage(navigation.stack.enginePage) {
            case MacEngines.localKey?:
                OwnEnginePage()
            case let page? where engines.hiddenEntry(page) != nil:
                NeedsProEnginePage(engines: engines, engineKey: page, localName: localName)
                    .id(page)
            case let page?:
                RemoteEnginePage(engines: engines, engineKey: page, localName: localName)
                    .id(page)
            case nil:
                list(engines, localName: localName)
            }
        }
        // An engine that leaves the registry (forgotten) takes its page with it: back to where
        // you were.
        .onChange(of: engines.shownSettingsPage(navigation.stack.enginePage)) { _, shown in
            if shown == nil, navigation.stack.enginePage != nil { navigation.stack.back() }
        }
    }

    private func list(_ engines: MacEngines, localName: String) -> some View {
        Form {
            Section {
                EngineListRow(name: localName, detail: localDetail, state: localState) {
                    navigation.stack.push(.engine(MacEngines.localKey))
                }
                ForEach(engines.remoteRows(localName: localName)) { row in
                    EngineListRow(name: row.name, detail: row.address, state: row.state) {
                        navigation.stack.push(.engine(row.id))
                    }
                }
                Button {
                    showAddEngine = true
                } label: {
                    Label(L10n.enginesAdd, systemImage: "plus")
                }
                .buttonStyle(.borderless)
            } header: {
                Label(L10n.engineCardList, systemImage: "server.rack")
            } footer: {
                Text(L10n.engineCardAuto)
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
        .formStyle(.grouped)
        .scrollContentBackground(.hidden)
        .sheet(isPresented: $showAddEngine) {
            AddEngineSheet(flow: engines.pairingFlow, browser: engines.browser)
                .onAppear { services.engineLocalNetwork.begin() }
                .onDisappear { services.engineLocalNetwork.end() }
        }
    }

    private var localDetail: String {
        if case .connected(let info) = engineService.state {
            return Self.localDetail(version: info.engineVersion)
        }
        return L10n.enginesThisComputer
    }

    static func localDetail(version: String) -> String {
        L10n.enginesThisComputerVersion(version: version.hasPrefix("v") ? String(version.dropFirst()) : version)
    }

    private var localState: EngineLiveState {
        engineService.presentation.liveState
    }
}

/// An engine's row: its name and address line, its live state and a chevron; the whole row
/// opens the engine's page.
private struct EngineListRow: View {
    let name: String
    let detail: String
    let state: EngineLiveState
    let open: () -> Void

    var body: some View {
        SettingsNavigationRow(open: open) {
            VStack(alignment: .leading, spacing: 2) {
                Text(name)
                    .lineLimit(1)
                Text(detail)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            Spacer()
            EngineStateBadge(state: state)
        }
    }
}

/// «Add engine…»: a pasted `koecode://pair` link, shown before anything is sent, or an
/// address, a port and the engine's PIN. Driven by the shared `EnginePairingFlow`; with
/// `repairing`, the PIN flow towards that entry's address updates it.
struct AddEngineSheet: View {
    let flow: EnginePairingFlow
    /// The engines found on the local network; nil when pairing again (the entry is known).
    var browser: MacBrowser?
    var repairing: PairedMac?

    @Environment(\.appNavigation) private var navigation
    @Environment(\.dismiss) private var dismiss
    @State private var linkText = ""
    @State private var manual = false
    @State private var searched = false
    @State private var host = ""
    @State private var pin = ""
    @FocusState private var pinFocused: Bool
    #if DEBUG
    var scene: PairingScene?
    #endif

    private var phase: EnginePairingFlow.Phase {
        #if DEBUG
        if let scene { return scene.phase }
        #endif
        return flow.phase
    }

    private var pinError: EnginePairingError? {
        #if DEBUG
        if scene?.name == "wrong" { return .wrongPin }
        #endif
        return flow.pinError
    }

    private var target: String {
        #if DEBUG
        if scene != nil { return "Estudio" }
        #endif
        return flow.targetName
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            if flow.showsEngineLimit(repairing: repairing?.id) || phase == .failed(.severalEnginesArePro) {
                Text(L10n.engineCardWindowOne).font(.title2.bold())
                Text(L10n.pairingErrorSeveralEnginesProMac)
                HStack {
                    Button(L10n.cancel) { close() }.keyboardShortcut(.cancelAction)
                    Spacer()
                    Button(L10n.pairingSeveralEnginesSignIn, action: openAccount)
                    Button(L10n.buyingGetPro, action: openAccount)
                        .keyboardShortcut(.defaultAction)
                }
            } else {
                Text(repairing == nil ? L10n.addMac : L10n.engineCardPair).font(.title2.bold())
                content
                HStack {
                    Spacer()
                    if phase == .success {
                        Button(L10n.done) { close() }.keyboardShortcut(.defaultAction)
                    } else {
                        Button(L10n.cancel) { close() }.keyboardShortcut(.cancelAction)
                    }
                }
            }
        }
        .padding(20)
        .frame(width: 460)
        .fixedSize(horizontal: false, vertical: true)
        .onDisappear { browser?.stopBrowsing() }
        .onAppear {
            flow.cancel()
            #if DEBUG
            if let scene {
                manual = scene.name == "manual"
                linkText = scene.link?.absoluteString ?? ""
            }
            #endif
            if repairing == nil && !flow.showsEngineLimit() { browser?.startBrowsing() }
            if let repairing {
                host = repairing.localHost.isEmpty ? (repairing.remoteHost ?? "") : repairing.localHost
                let port = repairing.routes.snapshot.first?.port ?? repairing.port
                if port != PairingLink.defaultPort {
                    host = (host.contains(":") ? "[\(host)]" : host) + ":\(port)"
                }
            }
        }
    }

    @ViewBuilder
    private var content: some View {
        switch phase {
        case .idle:
            form
        case .failed(let error):
            Label(error.message, systemImage: "exclamationmark.triangle")
                .foregroundStyle(.red)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                Button(L10n.enginesAddTryAgain) { flow.cancel() }
                if error == .identityLost { NewIdentityButton { flow.replaceLostIdentity() } }
            }
        case .connecting:
            progress(L10n.connecting)
        case .awaitingPin:
            pinForm
        case .verifying:
            progress(L10n.enginesAddVerifying)
        case .finishing:
            progress(L10n.pairingFinishing)
        case .success:
            Label(L10n.linkDevicePaired(device: flow.pairedMac.map { PairedMac.sanitizedName($0.name) } ?? target),
                  systemImage: "checkmark.circle.fill")
                .foregroundStyle(.green)
        }
    }

    private func openAccount() {
        navigation.stack.push(.section(.account))
        close()
    }

    @ViewBuilder
    private var form: some View {
        Text(L10n.engineCardWindowHelp).fixedSize(horizontal: false, vertical: true)
        if let link = try? PairingLink(parsing: linkText) {
            LinkPreview(link: link)
            HStack {
                Button(L10n.back) { linkText = "" }
                Button(L10n.engineCardWindowConfirm) { flow.start(linkText: linkText, repairing: repairing?.id) }
                    .keyboardShortcut(.defaultAction)
            }
        } else if manual {
            manualAddress
            Button(L10n.back) { manual = false }
        } else {
            GroupBox(L10n.engineCardWindowAlternatives) {
                VStack(spacing: 10) {
                    HStack {
                        Text(L10n.welcomeConnectPaste)
                        Spacer()
                        Button(L10n.editPaste) {
                            linkText = NSPasteboard.general.string(forType: .string) ?? ""
                            if (try? PairingLink(parsing: linkText)) == nil {
                                flow.start(linkText: linkText, repairing: repairing?.id)
                            }
                        }
                    }
                    if repairing == nil || repairing?.routes.snapshot.first != nil {
                        Divider()
                        Button { manual = true } label: {
                            HStack {
                                Text(L10n.engineCardWindowAddress)
                                Spacer()
                                Image(systemName: "chevron.right").foregroundStyle(.secondary)
                            }.contentShape(Rectangle())
                        }.buttonStyle(.plain)
                    }
                }.padding(8)
            }
            if repairing == nil, let browser { discovered(browser) }
        }
    }

    private var manualAddress: some View {
        GroupBox(L10n.engineCardWindowAddress) {
            VStack(alignment: .leading, spacing: 8) {
                Text(L10n.engineCardWindowAddressHelp).font(.caption).foregroundStyle(.secondary)
                TextField(L10n.enginesAddAddressPlaceholder, text: $host)
                    .textFieldStyle(.roundedBorder)
                Text(L10n.engineCardWindowAddressHint).font(.caption).foregroundStyle(.secondary)
                if !host.isEmpty && PairingAddress.parse(host) == nil {
                    Text(L10n.engineCardWindowAddressInvalid).foregroundStyle(.red)
                }
                Button(L10n.engineCardWindowContinue) { connect() }
                    .disabled(PairingAddress.parse(host) == nil)
            }
            .padding(4)
        }
    }

    /// The engines advertised on the local network; picking one asks for its PIN. Without the
    /// local network permission it says so, and the link and the address still work.
    @ViewBuilder
    private func discovered(_ browser: MacBrowser) -> some View {
        let services = browser.shownServices
        GroupBox {
            VStack(alignment: .leading, spacing: 8) {
                if browser.browserDenied {
                    Label(L10n.enginesAddLocalNetworkDenied, systemImage: "exclamationmark.triangle")
                        .foregroundStyle(.secondary)
                } else if services.isEmpty {
                    if searched {
                        Text(L10n.engineCardWindowEmpty)
                        Text(L10n.engineCardWindowEmptyHelp).font(.callout).foregroundStyle(.secondary)
                    } else {
                        Text(L10n.engineCardWindowSearch).foregroundStyle(.secondary)
                            .task {
                                do { try await Task.sleep(for: .seconds(3)); searched = true } catch {}
                            }
                    }
                } else {
                    ForEach(services) { service in
                        if service.id != services.first?.id { Divider() }
                        HStack {
                            Image(systemName: "laptopcomputer").font(.title2).foregroundStyle(.tint)
                            Text(service.name).fontWeight(.medium)
                            Spacer()
                            Button(L10n.engineCardWindowConfirm) {
                                pin = ""
                                flow.start(service: service)
                            }
                        }
                    }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(8)
        } label: {
            HStack {
                Text(L10n.engineCardWindowNetwork)
                if !browser.browserDenied && (!services.isEmpty || !searched) {
                    ProgressView().controlSize(.small)
                }
            }
        }
    }

    @ViewBuilder
    private var pinForm: some View {
        Text(L10n.engineCardWindowWith(name: target))
            .font(.headline)
        Text(L10n.engineCardWindowCode).font(.callout)
        CodeEntry(value: $pin, length: 6, label: L10n.enginesAddPin,
                  focused: $pinFocused, invalid: pinError != nil) { _ in submitPin() }
            .onAppear { pinFocused = true }
        if let error = pinError {
            Text(error == .wrongPin ? L10n.engineCardWindowWrong : error.message)
                .font(.callout)
                .foregroundStyle(.red)
        }
    }

    private func progress(_ text: String) -> some View {
        HStack(spacing: 8) {
            ProgressView().controlSize(.small)
            Text(text)
        }
    }

    private func connect() {
        guard let address = PairingAddress.parse(host) else { return }
        let host = address.host
        let portNumber = address.port
        pin = ""
        if let repairing {
            flow.start(repairing: repairing, host: host, port: portNumber)
        } else {
            flow.start(host: host, port: portNumber)
        }
    }

    private func submitPin() {
        let typed = pin.trimmingCharacters(in: .whitespaces)
        guard EngineCPace.isPin(typed) else { return }
        pin = ""
        flow.submitPin(typed)
    }

    private func close() {
        flow.cancel()
        dismiss()
    }
}

/// What a pasted link says before anything is sent: the engine's name, its first address (or
/// «From any network» when it only has a Tailcat one, never shown) and its short fingerprint.
private struct LinkPreview: View {
    let link: PairingLink

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let name = link.name, !name.isEmpty {
                LabeledContent(L10n.enginesAddName, value: PairedMac.sanitizedName(name))
            }
            LabeledContent(L10n.enginesAddAddress, value: address)
            LabeledContent(L10n.enginesAddFingerprint) {
                Text(PairingLink.shortFingerprint(hex: link.fingerprint))
                    .font(.body.monospaced())
            }
        }
        .font(.callout)
    }

    private var address: String {
        guard let host = link.hosts.first else { return L10n.enginesRemoteAccess }
        let shown = host.contains(":") && !host.hasPrefix("[") ? "[\(host)]" : host
        return "\(shown):\(link.port)"
    }
}
