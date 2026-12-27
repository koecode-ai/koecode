// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
import KoeWire
import SwiftUI
import UserNotifications
#if os(iOS)
import UIKit
#else
import AppKit
#endif

struct SharedNotificationSettingsView: View {
    /// The engine keeps the switches; this view reads and changes them there.
    var switches: EngineAlertSwitches = .shared
    @AppStorage(NotificationPreferences.soundKey) private var sound: NotificationSoundChoice = .chime
    @AppStorage(NotificationPreferences.otherKey) private var other: NotificationSoundChoice = .soft
    var demoStatus: UNAuthorizationStatus?
    @State private var failure: String?
    @Environment(\.scenePhase) private var scenePhase

    @State private var status: UNAuthorizationStatus?
    @State private var showsDeniedAlert = false
    @State private var testSent = false
    #if os(macOS)
    var deviceClient: EngineClient?
    #if DEBUG
    var demoDelivery: DeviceAlertTest?
    #endif
    #endif
    #if os(iOS)
    /// Alerts outside the app come through the push relay, which is Pro.
    @ObservedObject private var account = ProAccount.shared
    #endif

    private var allowed: Bool {
        status != nil && status != .denied && status != .notDetermined
    }

    private var device: String {
        #if os(iOS)
        L10n.noticeDevice
        #else
        L10n.noticeComputer
        #endif
    }

    var body: some View {
        #if DEBUG && os(iOS)
        if ScreenshotDemo.notificationEnd {
            ScrollViewReader { proxy in
                settingsForm.task {
                    try? await Task.sleep(for: .milliseconds(700))
                    proxy.scrollTo("notificationEnd", anchor: .bottom)
                }
            }
        } else {
            settingsForm
        }
        #else
        settingsForm
        #endif
    }

    private var settingsForm: some View {
        Form {
            Section {
                permissionRow
                Group {
                    #if os(iOS)
                    HStack {
                        Self.label(L10n.noticeWhen, account.hasPush ? L10n.noticeAnytime : L10n.noticeClosed)
                        Spacer()
                        Text(account.hasPush ? L10n.always : L10n.noticeOpen)
                            .foregroundStyle(account.hasPush ? Color.green : Color.secondary)
                    }
                    #endif
                    picker(L10n.noticeWaitingSound, L10n.noticeWaitingDetail, informational: false)
                    picker(L10n.noticeOtherSound, L10n.noticeOtherDetail, informational: true)
                    HStack {
                        Self.label(L10n.noticeCheck, L10n.noticeTestDetail)
                        Spacer()
                        Button(testSent ? L10n.notificationTestSent : L10n.noticeTry) { sendTest() }
                            .buttonStyle(.bordered)
                    }
                }
                .disabled(!allowed)
                .opacity(allowed ? 1 : 0.5)
                #if os(macOS)
                if let deviceClient {
                    DeviceAlertTestRow(client: deviceClient).id(ObjectIdentifier(deviceClient))
                }
                #if DEBUG
                if let demoDelivery { DeviceAlertResults(test: demoDelivery, testing: false) {} }
                #endif
                #endif
            } header: {
                Label(device, systemImage: "bell")
            }

            Section {
                SharedSettingToggleRow(title: L10n.noticeWaiting, description: L10n.noticeWaitingInfo,
                    isOn: Binding(get: { switches.settings?.needsYou ?? true }, set: switches.setNeedsYou))
                SharedSettingToggleRow(title: L10n.noticePlan, description: L10n.noticePlanInfo,
                    isOn: Binding(get: { switches.settings?.planFinished ?? true }, set: switches.setPlanFinished))
                SharedSettingToggleRow(title: L10n.noticeKoe, description: L10n.noticeKoeInfo,
                    isOn: Binding(get: { switches.settings?.koeMessage ?? true }, set: switches.setKoeMessage))
                SharedSettingToggleRow(title: L10n.noticeTurn, description: L10n.noticeTurnInfo,
                    isOn: Binding(get: { switches.settings?.turnEnded ?? false }, set: switches.setTurnEnded))
                    .id("notificationEnd")
            } header: {
                Label(L10n.noticeEvents, systemImage: "sparkles")
            } footer: {
                if !switches.isAvailable {
                    Text(L10n.alertsSwitchesNoEngine)
                }
                if switches.saveFailed { Text(L10n.noticeFailed).foregroundStyle(.red) }
            }
            .disabled(!switches.isAvailable)
        }
        .formStyle(.grouped)
        .task { await refreshStatus() }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active { Task { await refreshStatus() } }
        }
        .alert(failure ?? "", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {}
        .alert(L10n.notificationsOffTitle, isPresented: $showsDeniedAlert) {
            Button(L10n.noticeSystem) { Self.openSystemSettings() }
            Button(L10n.cancel, role: .cancel) {}
        } message: {
            Text(L10n.notificationsOffMessage)
        }
    }

    fileprivate static func label(_ title: String, _ detail: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title)
            Text(detail).font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        }
    }

    private func picker(_ title: String, _ detail: String, informational: Bool) -> some View {
        let selection = Binding<NotificationSoundChoice>(get: { informational ? other : sound }, set: { choice in
            guard NotificationPreferences.prepare(informational ? sound : choice, informational ? choice : other) else {
                failure = L10n.noticeFailed
                return
            }
            if informational { other = choice } else { sound = choice }
            Task {
                do { try await NotificationPreferences.preview(choice) }
                catch { failure = L10n.notificationsTestFailed }
            }
        })
        return HStack {
            Self.label(title, detail)
            Spacer()
            Picker(title, selection: selection) {
                ForEach(NotificationSoundChoice.allCases) { choice in
                    Text(choice.displayName).tag(choice)
                }
            }
            .labelsHidden()
            .pickerStyle(.menu)
            .fixedSize()
        }
    }

    private var permissionRow: some View {
        HStack {
            VStack(alignment: .leading, spacing: 4) {
                Text(L10n.settingsNotifications)
                if status != nil && !allowed {
                    Text(L10n.noticeMissing).font(.caption).foregroundStyle(.red)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            Spacer()
            if allowed {
                Text(L10n.notificationsPermissionAllowed).foregroundStyle(.green)
            } else if status == .denied {
                Button(L10n.noticeSystem) { Self.openSystemSettings() }.buttonStyle(.bordered).fixedSize()
            } else if status == .notDetermined {
                Button(L10n.allow) { requestPermission() }.buttonStyle(.bordered)
            } else {
                ProgressView()
            }
        }
    }

    private func refreshStatus() async {
        if let demoStatus { status = demoStatus; return }
        #if DEBUG && os(iOS)
        switch ScreenshotDemo.scene {
        case .settingsNotifications, .settingsNotificationsPro: status = .authorized; return
        case .notificationsDenied: status = .denied; return
        case .notificationsPending: status = .notDetermined; return
        default: break
        }
        #endif
        status = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
    }

    private func requestPermission() {
        Task {
            do { _ = try await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge]) }
            catch { failure = error.localizedDescription }
            await refreshStatus()
        }
    }

    private func sendTest() {
        Task {
            switch await AgentNotificationTest.send() {
            case .denied:
                showsDeniedAlert = true
            case .failed: failure = L10n.notificationsTestFailed
            case .sent:
                testSent = true
            }
            await refreshStatus()
        }
    }

    static func openSystemSettings() {
        #if os(iOS)
        if let url = URL(string: UIApplication.openNotificationSettingsURLString) {
            UIApplication.shared.open(url)
        }
        #else
        let bundleId = Bundle.main.bundleIdentifier ?? ""
        if let url = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension?id=\(bundleId)") {
            NSWorkspace.shared.open(url)
        }
        #endif
    }
}

#if os(macOS)
struct DeviceAlertTest {
    let devices: [PushDeviceStatus]
    var outcome: AlertTestResult?

    func message(for device: PushDeviceStatus) -> String {
        let result = outcome?.pushDeliveries.first { $0.deviceID == device.deviceID }?.result
        if result == nil, device.provider == nil, outcome?.reason != "no_relay" {
            return L10n.pushAlertsTestNoDevices
        }
        switch result ?? outcome?.reason {
        case "sent": return L10n.pushAlertsSent
        case "no_permit": return L10n.pushAlertsResultNoPermit
        case "invalid_permit": return L10n.pushAlertsResultInvalidPermit
        case "not_entitled": return L10n.pushAlertsResultNotEntitled
        case "unreachable": return L10n.pushAlertsResultUnreachable
        case "unregistered": return L10n.pushAlertsResultUnregistered
        case "rejected": return L10n.pushAlertsResultRefused
        case "no_relay": return L10n.pushAlertsTestNoRelay
        case "no_devices": return L10n.pushAlertsTestNoDevices
        case "pending": return L10n.pushAlertsTestPending
        case "queue_full": return L10n.pushAlertsTestBusy
        default: return L10n.pushAlertsResultOther
        }
    }
}

private struct DeviceAlertTestRow: View {
    let client: EngineClient
    @State private var test: DeviceAlertTest?
    @State private var testing = false

    var body: some View {
        Group {
            if let test {
                DeviceAlertResults(test: test, testing: testing) { testing = true }
            }
        }
        .task {
            guard await client.state.info?.capabilities.contains(.pushRelay) == true,
                  let status = try? await client.call(RPCMethods.AlertStatus.self, .init()),
                  status.relay, !status.devices.isEmpty else { return }
            test = DeviceAlertTest(devices: status.devices)
        }
        .task(id: testing) {
            guard testing else { return }
            defer { testing = false }
            test?.outcome = nil
            do {
                let sent = try await client.call(RPCMethods.AlertTest.self, .init(), timeout: .seconds(110))
                test?.outcome = sent
            } catch {
                test?.outcome = .init(pushDeliveries: [], reason: "failed")
            }
        }
    }
}

private struct DeviceAlertResults: View {
    let test: DeviceAlertTest
    let testing: Bool
    let send: () -> Void

    var body: some View {
        HStack {
            SharedNotificationSettingsView.label(L10n.pushAlertsCheck, L10n.pushAlertsDetail)
            Spacer()
            Button(L10n.noticeTry, action: send).buttonStyle(.bordered).disabled(testing)
        }
        if test.outcome != nil {
            ForEach(test.devices, id: \.deviceID) { device in
                let name = device.name?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                LabeledContent(name.isEmpty ? L10n.pushAlertsUnnamed : name) {
                    Text(test.message(for: device)).multilineTextAlignment(.trailing)
                }
            }
        }
    }
}
#endif
