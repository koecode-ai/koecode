// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import UserNotifications

struct WelcomeExplanation: View {
    let icon: String
    let title: String
    let detail: String

    var body: some View {
        HStack(spacing: 14) {
            Image(systemName: icon).font(.title).foregroundStyle(.blue).frame(width: 40)
            VStack(alignment: .leading, spacing: 3) {
                Text(title).bold()
                Text(detail).font(.subheadline).foregroundStyle(.secondary)
            }
            Spacer(minLength: 0)
        }
        .multilineTextAlignment(.leading)
    }
}

struct WelcomeAlerts: View {
    let prompt: String

    var body: some View {
        VStack(spacing: 22) {
            Image(systemName: "bell").font(.largeTitle).foregroundStyle(.blue)
                .frame(width: 76, height: 76).background(.blue.opacity(0.14), in: Circle())
            Text(L10n.welcomeAlertsTitle).font(.largeTitle.bold())
            Text(L10n.welcomeAlertsHint).font(.title3).foregroundStyle(.secondary)
            WelcomeExplanation(icon: "lock", title: L10n.welcomeAlertsPermission, detail: L10n.welcomeAlertsPermissionHint)
            WelcomeExplanation(icon: "questionmark.bubble", title: L10n.welcomeAlertsQuestion, detail: L10n.welcomeAlertsQuestionHint)
            WelcomeExplanation(icon: "checkmark.circle", title: L10n.welcomeAlertsDone, detail: L10n.welcomeAlertsDoneHint)
            Text(prompt).font(.subheadline).foregroundStyle(.secondary).padding(.top, 10)
        }
        .multilineTextAlignment(.center)
        .frame(maxWidth: 420)
        .padding(28)
    }

    static func request() async {
        #if os(macOS)
        let options: UNAuthorizationOptions = [.alert, .sound]
        #else
        let options: UNAuthorizationOptions = [.alert, .sound, .badge]
        #endif
        _ = try? await UNUserNotificationCenter.current().requestAuthorization(options: options)
    }
}

enum WelcomeItem: Equatable {
    case agent(String?), computer(String, anywhere: Bool), voice(Bool), alerts(Bool), phone(String?)

    var complete: Bool {
        switch self {
        case .agent(let name), .phone(let name): name != nil
        case .computer: true
        case .voice(let ready), .alerts(let ready): ready
        }
    }

    var content: (String, String, String) {
        switch self {
        case .agent(let name): ("terminal", name ?? L10n.agent, complete ? L10n.welcomeSummaryAgent : L10n.welcomeSummaryNoAgent)
        case .computer(let name, let anywhere): ("laptopcomputer", name, anywhere ? L10n.welcomeSummaryAny : L10n.welcomeSummaryLocal)
        case .voice: ("mic", L10n.voice, complete ? L10n.welcomeSummaryReady : L10n.welcomeSummaryPending)
        case .alerts: ("bell", L10n.welcomeAlerts, complete ? L10n.welcomeSummaryAlertsOn : L10n.welcomeSummaryAlertsOff)
        case .phone(let name): ("iphone", name ?? L10n.welcomeSummaryMobile, complete ? L10n.welcomeSummaryLinked : L10n.welcomeSummaryUnlinked)
        }
    }
}

struct WelcomeSummary: View {
    let first: WelcomeItem
    let voice: Bool
    var phone: WelcomeItem?
    @Environment(\.scenePhase) private var phase
    @State private var alerts = false

    var body: some View {
        let items = [first, .voice(voice), .alerts(alerts)] + (phone.map { [$0] } ?? [])
        VStack(spacing: 10) {
            VStack(spacing: 0) {
                ForEach(items.indices, id: \.self) { index in
                    if index > 0 { Divider() }
                    let item = items[index]
                    let (icon, title, detail) = item.content
                    HStack(spacing: 12) {
                        Image(systemName: icon).font(.title2).frame(width: 30)
                            .foregroundStyle(item.complete ? Color.blue : Color.secondary)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(title).fontWeight(.semibold)
                                .foregroundStyle(item.complete ? Color.primary : Color.secondary)
                            Text(detail).font(.caption).foregroundStyle(.secondary)
                        }
                        Spacer()
                        if item.complete {
                            Image(systemName: "checkmark.circle.fill").font(.title3).foregroundStyle(.green)
                        }
                    }
                    .padding(.horizontal, 16).padding(.vertical, 10)
                }
            }
            .background(.secondary.opacity(0.09), in: RoundedRectangle(cornerRadius: 16))
            if first.complete && items.contains(where: { !$0.complete }) {
                Text(L10n.welcomeSummaryHint).font(.caption).foregroundStyle(.secondary)
            }
        }
        .frame(maxWidth: 420)
        .task(id: phase) {
            #if DEBUG && os(iOS)
            if let step = ScreenshotDemo.welcomeStep {
                alerts = step == "finish"
                return
            }
            #endif
            #if DEBUG && os(macOS)
            if let captureAlerts = Self.captureAlerts {
                alerts = captureAlerts
                return
            }
            #endif
            let status = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
            alerts = status != .denied && status != .notDetermined
        }
    }

    #if DEBUG && os(macOS)
    static var captureAlerts: Bool?
    static var capturePhone: String?
    #endif
}
