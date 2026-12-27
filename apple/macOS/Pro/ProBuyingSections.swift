// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

struct ProBuyingSections: View {
    @ObservedObject var account: ProAccount
    @ObservedObject var buying: ProBuying
    @State private var plan: ProPlan = .yearly

    init(account: ProAccount, buying: ProBuying) {
        self.account = account
        self.buying = buying
        #if DEBUG
        if account.demo == .email { _existing = State(initialValue: false) }
        #endif
    }

    @State private var existing: Bool?
    @State private var prices: ProPrices?
    @State private var loading = true
    @State private var attempt = 0

    static func settings(account: ProAccount, buying: ProBuying) -> some View {
        ProAccountSettingsView(account: account, sections: ProBuyingSections(account: account, buying: buying))
    }

    var body: some View {
        planSection
        if case .failed(let reason) = buying.phase {
            Text(ProBuying.text(reason)).foregroundStyle(.red)
        }
        if account.state == .signedOut {
            signIn
        } else if account.state == .noPro, let answer = account.answer {
            offer(answer).id(answer.email)
        }
    }

    private var planSection: some View {
        Section {
            if account.unverified {
                LabeledContent {
                    Text(L10n.proDesktopUnknown)
                } label: {
                    detail(L10n.accountProTitle, account.state == .clockWrong ? L10n.accountStateClockWrong : L10n.proDesktopOffline)
                }
            } else if account.state == .pro, let answer = account.answer {
                LabeledContent {
                    AccountStatus(answer: answer)
                } label: {
                    detail(L10n.accountProTitle, answer.ending ? L10n.proDesktopCancelled : nil)
                }
            } else {
                VStack(alignment: .leading) {
                    Text(L10n.proDesktopFree)
                    if !account.signedIn {
                        Text(L10n.proDesktopIntro).foregroundStyle(.secondary)
                    } else if let end = account.answer?.endedAt {
                        Text(L10n.proDesktopEnded(date: ProAccountSettingsView.date(end))).foregroundStyle(.red)
                    }
                }
            }
            if let answer = account.answer {
                LabeledContent(L10n.proDesktopEmail, value: answer.email)
                if account.unverified { AccountRetry(account: account) }
                if account.state == .pro {
                    if let days = answer.remaining, let end = answer.trialEndsAt {
                        let date = ProAccountSettingsView.date(end)
                        LabeledContent {
                            Text(days)
                        } label: {
                            detail(L10n.proDesktopPeriod, answer.nextCharge.map {
                                L10n.proDesktopCharge(date: date, amount: $0.text)
                            } ?? date)
                        }
                    } else if !answer.ending && !answer.inTrial, let renew = answer.renewsAt {
                        LabeledContent(L10n.proDesktopRenew, value: ProAccountSettingsView.date(renew))
                    }
                    HStack {
                        if answer.ending {
                            Button(L10n.proDesktopContinue, action: manage).buttonStyle(.borderedProminent)
                        }
                        Button(L10n.proDesktopManage, action: manage)
                    }.disabled(buying.phase == .opening)
                }
            }
        } header: {
            Label(L10n.proDesktopPlan, systemImage: "star.circle")
        }
        .onChange(of: account.answer?.email) {
            existing = nil
            prices = nil
            buying.cancel()
        }
    }

    private func manage() { Task { await buying.manage() } }

    private func detail(_ title: String, _ subtitle: String?) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(title)
            if let subtitle { Text(subtitle).font(.callout).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true) }
        }
    }

    @ViewBuilder private var benefits: some View {
        detail(L10n.proDesktopMany, L10n.proDesktopManyInfo)
        detail(L10n.proDesktopAlerts, L10n.proDesktopAlertsInfo)
    }

    private var signIn: some View {
        Section {
            if existing != true { benefits }
            if existing != nil || account.step != .address {
                AccountSignIn(account: account, hint: existing == true ? L10n.proDesktopExisting : L10n.proDesktopNew) {
                    existing = nil
                }
            } else {
                HStack {
                    Button(L10n.proDesktopUpgrade) { existing = false }.buttonStyle(.borderedProminent)
                    Button(L10n.proDesktopOwn) { existing = true }
                }
            }
        } header: {
            Label(existing == true ? L10n.proDesktopActivate : L10n.proDesktopUpgrade, systemImage: "star.circle")
        }
    }

    private func offer(_ answer: ProAccountAnswer) -> some View {
        Section {
            benefits
            if let prices, let eligible = answer.trialAvailable {
                let terms = [eligible ? L10n.proDesktopTerms : nil, prices.exclusive ? L10n.proDesktopTax : nil]
                    .compactMap { $0 }.joined(separator: " ")
                LabeledContent {
                    Picker(L10n.proDesktopPrice, selection: $plan) {
                        Text(L10n.proDesktopMonth(amount: prices.monthly.text)).tag(ProPlan.monthly)
                        Text(L10n.proDesktopYear(amount: prices.yearly.text)).tag(ProPlan.yearly)
                    }.labelsHidden().pickerStyle(.segmented).fixedSize()
                        .disabled(buying.phase == .waiting || buying.phase == .opening)
                } label: {
                    detail(L10n.proDesktopPrice, terms.isEmpty ? nil : terms)
                }
                if buying.phase == .waiting {
                    LabeledContent { ProgressView().controlSize(.small) } label: {
                        detail(L10n.proDesktopBrowser, L10n.proDesktopWait)
                    }
                    HStack {
                        Button(L10n.proDesktopReopen, action: buying.reopen)
                        Button(L10n.cancel, action: buying.cancel)
                    }
                } else {
                    HStack {
                        Button(eligible ? L10n.proDesktopTry : L10n.proDesktopBuy) {
                            Task { await buying.getPro(plan) }
                        }.buttonStyle(.borderedProminent).disabled(buying.phase == .opening)
                    }
                }
            } else if loading {
                ProgressView().controlSize(.small)
            } else {
                HStack {
                    Text(L10n.proDesktopMissing).foregroundStyle(.secondary)
                    Spacer()
                    Button(L10n.retry) { attempt += 1 }
                }
            }
        } header: {
            Label(answer.subscription == "ended" ? L10n.proDesktopReturn : L10n.proDesktopUpgrade, systemImage: "star.circle")
        }
        .task(id: attempt) {
            loading = true
            defer { loading = false }
            #if DEBUG
            if let sample = buying.sample { prices = sample; return }
            #endif
            if attempt > 0 { await account.refresh() }
            guard account.state == .noPro, account.answer?.trialAvailable != nil else { return }
            let fetched = try? await account.serviceClient?.prices()
            if !Task.isCancelled { prices = fetched }
        }
    }
}
