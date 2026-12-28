// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

struct PrivacyPolicyLink: View {
    var body: some View {
        Link(L10n.settingsPrivacyPolicy, destination: Self.destination(language: BundledMarkdown.language))
    }

    static func destination(language: String) -> URL {
        URL(string: language == "es" ? "https://koecode.ai/privacy-es" : "https://koecode.ai/privacy-en")!
    }
}

struct AccountSignIn: View {
    @ObservedObject var account: ProAccount
    let hint: String
    var cancel: (() -> Void)?
    @State private var address = ""
    @State private var code = ""
    @FocusState private var focused: Bool

    var body: some View {
        switch account.step {
        case .address:
            VStack(alignment: .leading) {
                #if os(iOS)
                Text(L10n.proDesktopAddress)
                #endif
                TextField(L10n.proDesktopAddress, text: $address, prompt: Text(L10n.accountEmailPlaceholder))
                    .textContentType(.emailAddress)
                    #if os(iOS)
                    .keyboardType(.emailAddress)
                    .textInputAutocapitalization(.never)
                    #endif
                    .autocorrectionDisabled()
                    .onSubmit(send)
                Text(hint).font(.callout).foregroundStyle(.secondary)
                #if os(iOS)
                PrivacyPolicyLink().font(.footnote)
                #endif
            }
            HStack {
                Button(L10n.accountSendCode, action: send)
                    .buttonStyle(.borderedProminent).disabled(!valid)
                cancelButton
            }
        case .code(let email):
            HStack {
                Text(L10n.proDesktopAddress)
                Spacer()
                Text(email).foregroundStyle(.secondary)
                Button(L10n.proDesktopChange) { change(email) }.buttonStyle(.borderless).fixedSize()
            }
            VStack(alignment: .leading, spacing: 8) {
                Text(L10n.accountCodePlaceholder)
                CodeEntry(value: $code, length: ProAccount.codeDigits, label: L10n.accountCodePlaceholder,
                          focused: $focused, invalid: account.failure == .wrongCode, emailCode: true) { submit($0) }
                if account.failure == .wrongCode {
                    Text(L10n.accountErrorWrongCode).font(.callout).foregroundStyle(.red)
                }
                Text(L10n.proDesktopSent).font(.callout).foregroundStyle(.secondary)
            }
            .onAppear { focused = account.failure == nil }
            .sheet(isPresented: Binding(get: {
                if case .installationLimit(_, let devices) = account.failure { return !devices.isEmpty }
                return false
            }, set: { if !$0 && !account.busy { change(email) } })) {
                if case .installationLimit(let limit, let devices) = account.failure {
                    ReplaceInstallation(limit: limit, devices: devices, cancel: { change(email) }) {
                        submit(code, replacing: $0)
                    }
                }
            }
            HStack {
                Button(L10n.accountSendCodeAgain) {
                    code = ""
                    Task { await account.retrySignIn(); focused = true }
                }.buttonStyle(.bordered)
                #if os(iOS)
                Button(L10n.cancel) { change(email) }.buttonStyle(.borderless)
                #else
                cancelButton
                #endif
            }
        }
        if account.busy { ProgressView().controlSize(.small) }
    }

    @ViewBuilder private var cancelButton: some View {
        if let cancel {
            Button(L10n.cancel) {
                change(address)
                cancel()
            }.buttonStyle(.bordered)
        }
    }

    private var valid: Bool { ProAccount.looksLikeAnAddress(ProAccount.trimmedAddress(address)) }

    private func send() {
        guard valid, !account.busy else { return }
        Task { await account.startSignIn(email: address) }
    }

    private func change(_ email: String) {
        address = email
        code = ""
        account.restartSignIn()
    }

    private func submit(_ value: String, replacing: String? = nil) {
        Task {
            await account.finishSignIn(code: value, replacing: replacing)
            if case .installationLimit(_, let devices) = account.failure, !devices.isEmpty { return }
            code = ""
            focused = !account.signedIn
        }
    }
}

struct ReplaceInstallation: View {
    let limit: Int
    let devices: [ProDevice]
    let cancel: () -> Void
    let confirm: (String) -> Void
    @State private var selected: String?

    var body: some View {
        let sorted = devices.sorted { ($0.lastActive ?? .max) < ($1.lastActive ?? .max) }
        let choice = selected ?? sorted.first?.id
        VStack(alignment: .leading, spacing: 14) {
            Text(L10n.proDesktopLimit(count: String(limit))).font(.headline)
            #if os(macOS)
            Text(L10n.proDesktopChoose)
            #else
            Text(L10n.proMobileChoose)
            #endif
            ForEach(sorted) { item in
                Button { selected = item.id } label: {
                    HStack {
                        Image(systemName: choice == item.id ? "checkmark.circle.fill" : "circle")
                            .foregroundStyle(Color.accentColor)
                        AccountDeviceLabel(device: item)
                        Spacer()
                    }.contentShape(Rectangle())
                }.buttonStyle(.plain)
            }
            #if os(macOS)
            Text(L10n.proDesktopRemote).font(.callout).foregroundStyle(.secondary)
            #else
            Text(L10n.proMobileReplace).font(.callout).foregroundStyle(.secondary)
            #endif
            HStack {
                Button(L10n.cancel, action: cancel).keyboardShortcut(.cancelAction)
                Spacer()
                Button(L10n.proDesktopReplace) { if let choice { confirm(choice) } }
                    .buttonStyle(.borderedProminent).disabled(choice == nil)
            }
        }
        .padding(22)
        #if os(macOS)
        .frame(width: 440)
        #else
        .presentationDetents([.large])
        #endif
    }
}
