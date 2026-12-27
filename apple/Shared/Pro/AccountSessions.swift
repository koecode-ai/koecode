// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

extension ProDevice {
    var displayName: String {
        guard let label, !label.isEmpty else { return ProAccountSettingsView.platformName(platform) }
        return label
    }

    var symbol: String {
        switch platform {
        case "ios", "android": "iphone"
        case "ipados": "ipad"
        default: "desktopcomputer"
        }
    }
}

struct AccountDeviceLabel: View {
    let device: ProDevice

    var body: some View {
        Label {
            VStack(alignment: .leading) {
                Text(device.displayName)
                Group {
                    if device.this == true {
                        #if os(macOS)
                        Text(L10n.enginesThisComputer)
                        #else
                        Text(L10n.accountDeviceThis)
                        #endif
                    } else if let last = device.lastActive {
                        let time = Date(timeIntervalSince1970: TimeInterval(last))
                        Text(L10n.accountDeviceActive(date: time.formatted(.relative(presentation: .named))))
                    }
                }.font(.caption).foregroundStyle(.secondary)
            }
        } icon: { Image(systemName: device.symbol) }
    }
}

enum AccountExit: Identifiable {
    case here, other(ProDevice), all

    var id: String {
        switch self {
        case .here: "here"
        case .other(let device): device.id
        case .all: "all"
        }
    }

    var title: String {
        switch self {
        case .here:
            #if os(macOS)
            L10n.proDesktopAskHere
            #else
            L10n.proMobileAsk
            #endif
        case .other(let device): L10n.proDesktopAsk(device: device.displayName)
        case .all: L10n.proDesktopAskAll
        }
    }

    func apply(to account: ProAccount) async {
        switch self {
        case .here: await account.signOut()
        case .other(let device): await account.removeDevice(device.id)
        case .all: await account.signOutEverywhere()
        }
    }
}

struct AccountSessions: View {
    @ObservedObject var account: ProAccount
    let answer: ProAccountAnswer
    @Binding var exit: AccountExit?

    var body: some View {
        Section {
            ForEach(answer.devices.sorted { $0.this == true && $1.this != true }) { device in
                HStack {
                    AccountDeviceLabel(device: device)
                    Spacer()
                    if device.this == true || account.canRemove(device) {
                        Button(L10n.proDesktopLeave) {
                            exit = device.this == true ? .here : .other(device)
                        }.buttonStyle(.bordered).fixedSize()
                    }
                }
            }
            if !answer.devices.contains(where: { $0.this == true }) {
                Button(L10n.proDesktopLeave) { exit = .here }
            }
            Button(L10n.proDesktopAll) { exit = .all }
        } header: {
            Label(L10n.proDesktopSessions, systemImage: "desktopcomputer")
        } footer: {
            #if os(macOS)
            if account.state == .pro { Text(L10n.proDesktopUsed) }
            else if answer.subscription == "ended" { Text(L10n.proDesktopFreeApps) }
            #endif
        }
    }
}

struct AccountExitSheet: View {
    @ObservedObject var account: ProAccount
    let intent: AccountExit
    let pairings: [PairedMac]
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let pro = account.state == .pro
        VStack(alignment: .leading, spacing: 18) {
            Text(intent.title).font(.headline)
            if case .other = intent {
                Label(pro ? L10n.proDesktopRemote : L10n.proDesktopRemoteFree, systemImage: "person.crop.circle")
            } else {
                if case .all = intent {
                    Label(L10n.accountSignOutEverywhereNote, systemImage: "person.2")
                }
                let hidden = ProEngines.hiddenEngines(pairings, state: .signedOut).map(\.name)
                if pro && !hidden.isEmpty {
                    Label(L10n.proDesktopHidden(names: hidden.formatted(.list(type: .and))), systemImage: "server.rack")
                }
                #if os(iOS)
                if account.hasPush {
                    Label(intent.id == "all" ? L10n.proMobilePushAll : L10n.proMobilePush, systemImage: "bell.slash")
                }
                #else
                if case .all = intent, account.hasPush {
                    Label(L10n.proDesktopPush, systemImage: "bell.slash")
                }
                #endif
                Label(consequence, systemImage: "star")
            }
            HStack {
                Button(L10n.cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                Spacer()
                Button(L10n.accountSignOut, role: .destructive) {
                    dismiss()
                    Task { await intent.apply(to: account) }
                }.buttonStyle(.borderedProminent).tint(.red)
            }
        }
        .padding(24)
        #if os(macOS)
        .frame(width: 440)
        #else
        .presentationDetents([.medium, .large])
        #endif
    }

    private var consequence: String {
        guard account.state == .pro else { return L10n.proDesktopAgain }
        if account.answer?.ending == true { return L10n.proDesktopUntil }
        #if os(macOS)
        return L10n.proDesktopKeep
        #else
        return L10n.proMobileKeep
        #endif
    }
}
