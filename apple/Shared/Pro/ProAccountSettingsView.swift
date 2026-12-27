// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

struct ProAccountSettingsView: View {
    @ObservedObject var account: ProAccount
    nonisolated static func platformName(_ platform: String) -> String {
        switch platform {
        case "macos": return L10n.accountPlatformMacos
        case "ios": return L10n.accountPlatformIos
        case "ipados": return L10n.accountPlatformIpados
        case "android": return L10n.accountPlatformAndroid
        case "linux": return L10n.accountPlatformLinux
        case "windows": return L10n.accountPlatformWindows
        default: return platform
        }
    }

    static func date(_ seconds: Int64) -> String {
        Date(timeIntervalSince1970: TimeInterval(seconds)).formatted(date: .long, time: .omitted)
    }

    static func failureText(_ failure: ProAccount.Failure) -> String? {
        switch failure {
        case .wrongCode: return nil
        case .unreachable: return L10n.accountErrorUnreachable
        case .clockWrong: return L10n.accountErrorClock
        case .rateLimited: return L10n.accountErrorRateLimited
        case .other: return L10n.accountErrorOther
        case .installationLimit(_, let devices):
            guard devices.isEmpty else { return nil }
            #if os(macOS)
            return L10n.proDesktopLegacy
            #else
            return L10n.accountFailureLimit
            #endif
        }
    }

    #if os(macOS)
    let sections: ProBuyingSections
    #else
    init() {
        self.account = .shared
    }
    #endif

    @State private var exit: AccountExit?
    #if os(macOS)
    @Environment(MacOSServices.self) private var services
    private var registry: MacRegistry { services.macEngines.registry }
    #else
    @Environment(MacRegistry.self) private var registry
    #endif

    var body: some View {
        Form {
            #if os(macOS)
            sections
            #else
            mobile
            #endif
            if let failure = account.failure, let message = Self.failureText(failure) {
                Text(message).foregroundStyle(.red)
            }
            if let answer = account.answer, account.state == .pro || account.state == .noPro {
                AccountSessions(account: account, answer: answer, exit: $exit)
            }
        }
        .formStyle(.grouped)
        .disabled(account.busy)
        .task { await account.refreshForSettings() }
        #if DEBUG
        .task {
            guard let answer = account.answer else { return }
            try? await Task.sleep(for: .milliseconds(350))
            switch account.demo {
            case .here: exit = .here
            case .other: exit = answer.devices.last.map(AccountExit.other)
            case .all: exit = .all
            default: break
            }
        }
        #endif
        .sheet(item: $exit) { intent in
            AccountExitSheet(account: account, intent: intent, pairings: registry.macs)
        }
    }

    #if os(iOS)
    private var mobile: some View {
        Section {
            if let answer = account.answer {
                LabeledContent {
                    if account.state == .pro {
                        AccountStatus(answer: answer)
                    }
                } label: {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(account.state == .noPro ? L10n.proMobileFree : L10n.accountProTitle)
                        if account.state != .pro, let detail = detail(answer) {
                            Text(detail).font(.callout)
                                .foregroundStyle(account.unverified || answer.endedAt != nil ? Color.red : Color.secondary)
                        }
                    }
                }
                LabeledContent(L10n.proDesktopEmail, value: answer.email)
                if account.unverified { AccountRetry(account: account) }
            } else {
                AccountSignIn(account: account, hint: L10n.proMobileSend)
            }
        } header: {
            Label(account.signedIn ? L10n.proMobileTitle : L10n.accountSignIn, systemImage: "person.crop.circle")
        } footer: {
            if !account.signedIn { Text(L10n.proMobileInfo) }
        }
    }

    private func detail(_ answer: ProAccountAnswer) -> String? {
        if account.state == .clockWrong { return L10n.accountStateClockWrong }
        if account.state == .unreachable { return L10n.proMobileOffline }
        if let end = answer.endedAt { return L10n.proDesktopEnded(date: Self.date(end)) }
        return answer.subscription == "never" ? L10n.proMobileNever : nil
    }
    #endif
}

extension ProAccountAnswer {
    var ending: Bool { endsAt != nil || subscription == "canceling" }
    var inTrial: Bool { !ending && subscription == "trialing" }

    var remaining: String? {
        guard inTrial, let trialEndsAt else { return nil }
        let calendar = Calendar.current
        let end = Date(timeIntervalSince1970: TimeInterval(trialEndsAt))
        guard let days = calendar.dateComponents([.day], from: calendar.startOfDay(for: Date()),
                                                 to: calendar.startOfDay(for: end)).day, days >= 0 else { return nil }
        return days == 0 ? L10n.proDesktopToday : days == 1 ? L10n.proDesktopDay : L10n.proDesktopDays(count: String(days))
    }

    var shortStatus: String {
        ending ? L10n.proDesktopCancel : inTrial ? L10n.proDesktopTrial : L10n.accountStatePro
    }
}

extension ProAccount {
    var unverified: Bool { state == .clockWrong || state == .unreachable }
}

struct AccountStatus: View {
    let answer: ProAccountAnswer
    var body: some View {
        HStack(spacing: 5) {
            Circle().frame(width: 7, height: 7)
            let status = answer.endsAt.map { L10n.accountStateProEnds(date: ProAccountSettingsView.date($0)) } ?? answer.shortStatus
            #if os(iOS)
            Text([status, answer.remaining].compactMap { $0 }.joined(separator: " · "))
            #else
            Text(status)
            #endif
        }.foregroundStyle(answer.ending ? Color.orange : answer.inTrial ? Color.blue : Color.green)
    }
}

struct AccountRetry: View {
    @ObservedObject var account: ProAccount
    @State private var checking = false

    var body: some View {
        HStack {
            if checking { ProgressView() }
            Button(L10n.retry) {
                checking = true
                Task {
                    await account.refresh()
                    checking = false
                }
            }.disabled(checking)
        }
    }
}

#if os(iOS)
struct AccountMenuStatus: View {
    @ObservedObject private var account = ProAccount.shared

    var body: some View {
        Text(label).foregroundStyle(.secondary)
    }

    private var label: String {
        switch account.state {
        case .signedOut: L10n.accountSignIn
        case .pro: L10n.accountPro
        case .noPro: L10n.proMobileFree
        case .clockWrong, .unreachable: L10n.proDesktopUnknown
        }
    }
}
#endif
