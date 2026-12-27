// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import Network
import SwiftUI
import XCTest
#if os(iOS)
@testable import iOS
#else
@testable import KoeCode
#endif

@MainActor
final class EngineConnectionSettingsTests: XCTestCase {
    private let engine = FakeEngine()
    private let rows = [DirectAddress(kind: .shortName, host: "studio", port: 4321)]
    private var transport: EngineTransportDouble { engine.current! }
    private var calls: [RPC] {
        transport.sentFrames.compactMap {
            if case .rpc(let rpc) = $0.message { return rpc }
            return nil
        }
    }

    private func waitFor(_ condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(3)
        while !condition() {
            if Date() > deadline { throw EngineRPCError.timedOut }
            try await Task.sleep(for: .milliseconds(5))
        }
    }

    private func connect(_ role: EngineConnectionSettings.Role = .local,
                         authenticated: Bool = true) async -> EngineClient {
        engine.welcome.authenticated = authenticated
        var config = engine.configuration()
        config.automaticRetry = false
        let client = EngineClient(configuration: config, settings: EngineConnectionSettings(role: role))
        addTeardownBlock { await client.disconnect() }
        _ = await client.connect()
        return client
    }

    private func answerReads(_ settings: EngineConnectionSettings, fixed: Bool = false) async throws {
        try await waitFor { self.calls.count == 2 }
        for rpc in calls {
            switch rpc.method {
            case RPCMethods.LocalNetworkStatus.name:
                let status = LocalNetworkStatus(enabled: true, tcp: .init(state: .listening), addresses: rows)
                transport.deliver(Frame(RPCResult(id: rpc.id, RPCMethods.LocalNetworkStatus.self, result: .init(status: status))))
            case RPCMethods.RemoteStatus.name:
                let status = RemoteStatus(enabled: false, state: .off, forwardNodeKey: "test",
                                          relay: .init(kind: .koecode), relayFixed: fixed)
                transport.deliver(Frame(RPCResult(id: rpc.id, RPCMethods.RemoteStatus.self, result: .init(status: status))))
            default: XCTFail(rpc.method)
            }
        }
        try await waitFor { settings.direct != nil && settings.remote != nil }
    }

    private func submit(_ edit: EngineConnectionSettings.Edit, to settings: EngineConnectionSettings,
                        answer: (RPC) -> RPCResult) async throws -> Bool {
        let count = calls.count
        let task = Task { await settings.apply(edit) }
        try await waitFor { self.calls.count > count }
        let rpc = try XCTUnwrap(calls.last)
        XCTAssertEqual(rpc.method, edit.method)
        XCTAssertEqual(settings.pending, edit)
        XCTAssertFalse(settings.canEdit(.rotate))
        let second = await settings.apply(.direct(false))
        XCTAssertFalse(second)
        transport.deliver(Frame(answer(rpc)))
        return await task.value
    }

    func testDiscoveryOffersOnlyCurrentVisibleAnnouncements() {
        let browser = MacBrowser()
        XCTAssertTrue(browser.shownServices.isEmpty)
        let service = MacBrowser.DiscoveredService(id: "studio", name: "Studio",
            endpoint: .service(name: "Studio", type: "_koecode._tcp", domain: "local.", interface: nil))
        browser.discoveredServices = [service]
        XCTAssertEqual(browser.shownServices, [service])
        browser.browserDenied = true
        XCTAssertTrue(browser.shownServices.isEmpty)
        browser.stopBrowsing()
        browser.browserDenied = false
        XCTAssertTrue(browser.shownServices.isEmpty)
    }

    #if os(macOS)
    func testLongValuesLeaveRoomForTheLabel() async throws {
        try TestHostIsolation.require()
        var labelWidth: CGFloat = 0
        let row = LabeledContent {
            Text("[2001:db8:115c:a1e0::abcd:1234]:8765")
                .font(.body.monospaced())
        } label: {
            EngineRowLabel(title: L10n.pairingDetailsAddresses, hint: L10n.engineCardAddresses)
                .frame(maxWidth: .infinity, alignment: .leading)
                .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { labelWidth = $0 }
        }
        .labeledContentStyle(EngineValueStyle())
        .frame(width: 300)
        let window = AppWindowRig.layOutWindow(row, size: CGSize(width: 300, height: 600), appearance: .aqua)
        window.setFrameOrigin(CGPoint(x: -30000, y: -30000))
        window.orderBack(nil)
        defer { window.orderOut(nil); window.contentViewController = nil }
        try await waitFor { labelWidth > 0 }
        XCTAssertGreaterThanOrEqual(labelWidth, 290, "The label needs the full row above a long endpoint")
    }

    func testExpandedAddressHelpRemainsVisibleWithAnOverride() async throws {
        try TestHostIsolation.require()
        var mac = PairedMac(id: UUID(), name: "Studio", localHost: "studio.local", remoteHost: nil,
                            port: 4321, deviceId: UUID(), addedAt: .now)
        mac.routes.edit(.init(host: "alternate.example", port: 1234))
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { AccessibilityProbe.setAssistiveAppAttached(false) }
        let form = Form {
            OfflineEngineSection(mac: mac, presentation: EnginePresentation(),
                                 actions: .init(id: mac.id, name: mac.name) { _, _ in },
                                 save: { _, _ in false }, editing: true)
        }.formStyle(.grouped)
        let window = AppWindowRig.layOutWindow(form, size: CGSize(width: 350, height: 640), appearance: .aqua)
        window.setFrameOrigin(CGPoint(x: -30000, y: -30000))
        window.orderBack(nil)
        defer { window.orderOut(nil); window.contentViewController = nil }
        let page = try XCTUnwrap(window.contentView)
        try await waitFor { AccessibilityProbe.contains(text: L10n.hostRemoteHint, in: page) }
        XCTAssertTrue(AccessibilityProbe.contains(text: L10n.enginesAddPort, in: page))
        XCTAssertTrue(AccessibilityProbe.contains(text: "1234", in: page))
        XCTAssertFalse(AccessibilityProbe.contains(text: "8765", in: page))
    }

    func testMountedFormTracksAnotherDeviceAndKeepsThePendingChangeUnconfirmed() async throws {
        try TestHostIsolation.require()
        let client = await connect()
        let settings = client.settings
        try await answerReads(settings)
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { AccessibilityProbe.setAssistiveAppAttached(false) }
        let window = AppWindowRig.layOutWindow(EngineConnectionsForm(settings: settings) { .computer },
                                               size: CGSize(width: 540, height: 800), appearance: .aqua)
        window.setFrameOrigin(CGPoint(x: -30000, y: -30000))
        window.orderBack(nil)
        defer { window.orderOut(nil); window.contentViewController = nil }
        let page = try XCTUnwrap(window.contentView)
        func shows(_ text: String) -> Bool { AccessibilityProbe.contains(text: text, in: page) }
        try await waitFor { shows(rows[0].diagnosticEndpoint) }
        XCTAssertFalse(shows(L10n.remoteAccessRotate))
        XCTAssertTrue(shows(rows[0].diagnosticEndpoint))
        let toggle = try XCTUnwrap(AccessibilityProbe.element(named: L10n.remoteAccess, role: .checkBox, in: page))
        XCTAssertNotNil(AccessibilityProbe.element(named: L10n.engineCardNear, role: .checkBox, in: page))
        // AppKit may return false for a switch even when it dispatches the action.
        // Check the outbound call and the resulting UI.
        _ = toggle.accessibilityPerformPress?()
        try await waitFor { settings.pending == .remote(true) && self.calls.count == 3 }
        XCTAssertEqual(settings.remote?.enabled, false)
        let rpc = try XCTUnwrap(calls.last)
        XCTAssertEqual(rpc.method, RPCMethods.RemoteSet.name)
        XCTAssertEqual(rpc.params, ["enabled": .bool(true)])
        transport.deliver(Frame(RPCResult(id: rpc.id, error: RPCError(code: .invalidParams, message: ""))))
        try await waitFor { shows(L10n.remoteAccessSetFailed) }
        XCTAssertEqual(settings.remote?.enabled, false)
        transport.deliver(Frame(RemoteChanged(enabled: true, state: .off, relay: .init(kind: .none)).asMessage, seq: 1))
        try await waitFor { settings.privateConnection && !shows(L10n.remoteAccessRotate) }
        XCTAssertEqual(calls.count, 3)
    }
    #endif

    func testFormWarningsFollowLiveEditsAndPath() async throws {
        let client = await connect()
        let settings = client.settings
        try await answerReads(settings)
        func warning(_ edit: EngineConnectionSettings.Edit, _ path: EngineConnectionPath = .computer) -> String? {
            ConnectionWarning(edit, settings: settings, path: path)?.message
        }
        XCTAssertNil(warning(.direct(true)))
        XCTAssertEqual(warning(.direct(false)), L10n.engineCardLocal)
        XCTAssertNil(warning(.additional("")))
        XCTAssertEqual(warning(.rotate), L10n.remoteAccessRotateConfirmMessage)
        XCTAssertEqual(warning(.rotate, .tailcatRelay), L10n.remoteAccessRotateConfirmMessage)
        transport.deliver(Frame(RemoteChanged(enabled: true, state: .running, relay: .init(kind: .koecode)).asMessage, seq: 1))
        try await waitFor { settings.remote?.enabled == true }
        XCTAssertNil(warning(.direct(false)))
        XCTAssertEqual(warning(.direct(false), .lan), L10n.engineCardLoseNear)
        XCTAssertEqual(warning(.relay(.init(kind: .own)), .tailcatDirect), L10n.engineCardHandover)
        let accepted = try await submit(.direct(false), to: settings) { rpc in
            let status = LocalNetworkStatus(enabled: false, tcp: .init(state: .off), addresses: [])
            return RPCResult(id: rpc.id, RPCMethods.LocalNetworkSet.self, result: .init(status: status))
        }
        XCTAssertTrue(accepted)
        XCTAssertEqual(warning(.remote(false), .tailcatRelay), L10n.engineCardAway)
        XCTAssertEqual(warning(.remote(false)), L10n.engineCardLocal)
        XCTAssertFalse(settings.privateConnection)
    }

    func testFormUsesListenerAndLocalizedReasonIndependentlyOfPreference() {
        let reason = TextType(code: "remote_waiting_for_device", text: "fallback")
        var remote = RemoteStatus(enabled: true, state: .off, reason: reason, forwardNodeKey: "")
        XCTAssertEqual(remote.effectiveState, L10n.remoteAccessStateOff)
        XCTAssertNotEqual(remote.explanation, "fallback")
        XCTAssertEqual(remote.explanation, EngineText.display(reason))
        remote.state = .failed
        XCTAssertEqual(remote.effectiveState, L10n.remoteAccessStateFailed)
        remote.state = .starting
        XCTAssertEqual(remote.effectiveState, L10n.remoteAccessStateStarting)
        remote.state = .running
        XCTAssertEqual(remote.effectiveState, L10n.remoteAccessStateRunning)
        var direct = LocalNetworkStatus(enabled: true, tcp: .init(state: .awaitingIdentity))
        XCTAssertEqual(direct.listenerState, L10n.localNetworkAwaitingIdentity)
        direct.tcp.state = .listening
        XCTAssertEqual(direct.listenerState, L10n.localNetworkListening)
    }

    func testIndependentDraftsSurviveRejectionAndClearOnlyOnAcceptance() async throws {
        let client = await connect()
        let settings = client.settings
        try await answerReads(settings)
        var drafts = ConnectionDrafts(url: "https://relay.example.org", additional: "bad address")
        let rejected = try await submit(.additional(try XCTUnwrap(drafts.additional)), to: settings) {
            RPCResult(id: $0.id, error: RPCError(code: .invalidParams, message: ""))
        }
        XCTAssertFalse(rejected)
        XCTAssertNil(settings.direct?.additionalAddress)
        XCTAssertEqual(settings.failure, L10n.localNetworkAddressInvalid)
        XCTAssertEqual(drafts.additional, "bad address")
        drafts.additional = ""
        drafts.accepted(.relay(.init(kind: .own, url: drafts.url)))
        XCTAssertNil(drafts.url)
        XCTAssertEqual(drafts.additional, "")
        drafts.accepted(.additional(""))
        XCTAssertNil(drafts.additional)
    }

    func testPatchesPreservePreferencesAndRotationIsSeparate() async throws {
        let client = await connect(.paired { $0 == "engine-fake" })
        let model = client.settings
        try await answerReads(model)
        XCTAssertTrue(model.localOnly(after: .direct(false)))
        XCTAssertTrue(model.interrupts(.lan, edit: .direct(false)))
        XCTAssertFalse(model.interrupts(.computer, edit: .direct(false)))
        XCTAssertTrue(model.interrupts(.tailcatDirect, edit: .rotate))
        let own = Relay(kind: .own, url: "https://relay.example.org")
        for relay in [own, Relay(kind: .none), Relay(kind: .koecode)] {
            let accepted = try await submit(.relay(relay), to: model) { rpc in
                XCTAssertEqual(rpc.params, ["relay": relay.toValue()])
                let status = RemoteStatus(enabled: false, state: .off, forwardNodeKey: "test", relay: relay)
                return RPCResult(id: rpc.id, RPCMethods.RemoteSet.self, result: .init(status: status))
            }
            XCTAssertTrue(accepted)
            XCTAssertEqual(model.remote?.enabled, false)
            XCTAssertEqual(model.remote?.relay, relay)
            XCTAssertEqual(model.privateConnection, relay.kind != .koecode)
        }
        let enabled = try await submit(.remote(true), to: model) { rpc in
            XCTAssertEqual(rpc.params, ["enabled": .bool(true)])
            let status = RemoteStatus(enabled: true, state: .starting, forwardNodeKey: "test", relay: .init(kind: .koecode))
            return RPCResult(id: rpc.id, RPCMethods.RemoteSet.self, result: .init(status: status))
        }
        XCTAssertTrue(enabled)
        XCTAssertEqual(model.remote?.state, .starting)
        XCTAssertFalse(model.localOnly(after: .direct(false)))
        let rotated = try await submit(.rotate, to: model) { rpc in
            XCTAssertTrue(rpc.params?.isEmpty ?? true)
            let status = RemoteStatus(enabled: true, state: .running, address: "test", forwardNodeKey: "test",
                                      relay: .init(kind: .koecode))
            return RPCResult(id: rpc.id, RPCMethods.RemoteRotate.self, result: .init(status: status))
        }
        XCTAssertTrue(rotated)
        XCTAssertEqual(model.remote?.state, .running)
        XCTAssertNil(model.remote?.address)
        XCTAssertEqual(model.remote?.forwardNodeKey, "")
    }

    func testAbsentRowsPreserveEmptyClearsAndReplyPrecedesClose() async throws {
        let client = await connect()
        let model = client.settings
        try await answerReads(model)
        for address in ["studio.net", "other.net:1234", "", "studio.net"] {
            let accepted = try await submit(.additional(address), to: model) { rpc in
                XCTAssertEqual(rpc.params, ["additional_address": .string(address)])
                let status = LocalNetworkStatus(enabled: true, tcp: .init(state: .listening), additionalAddress: address)
                return RPCResult(id: rpc.id, RPCMethods.LocalNetworkSet.self, result: .init(status: status))
            }
            XCTAssertTrue(accepted)
            XCTAssertEqual(model.direct?.additionalAddress, address)
            XCTAssertEqual(model.direct?.addresses, rows)
        }
        let transport = transport
        engine.rpcResponder = { [weak transport] rpc in
            XCTAssertEqual(rpc.params, ["enabled": .bool(false)])
            let status = LocalNetworkStatus(enabled: false, tcp: .init(state: .off), addresses: [], additionalAddress: "studio.net")
            transport?.deliver(Frame(RPCResult(id: rpc.id, RPCMethods.LocalNetworkSet.self, result: .init(status: status))))
            transport?.deliver(Frame(Close(code: .slowConsumer, message: "")))
            return nil
        }
        let accepted = await model.apply(.direct(false))
        XCTAssertTrue(accepted)
        try await waitFor { !model.online }
        XCTAssertNil(model.failure)
        XCTAssertEqual(model.direct?.additionalAddress, "studio.net")
        XCTAssertEqual(model.direct?.addresses, [])
        XCTAssertTrue(model.localOnly())
        XCTAssertFalse(model.canEdit(.remote(true)))
    }

    func testRejectionAndMethodPermission() async throws {
        let client = await connect()
        let model = client.settings
        try await answerReads(model)
        let invalid = await model.apply(.relay(.init(kind: .own, url: "http://relay.example.org")))
        XCTAssertFalse(invalid)
        XCTAssertEqual(calls.count, 2)
        XCTAssertEqual(model.failure, L10n.remoteAccessUrlInvalid)
        let rejected = try await submit(.relay(.init(kind: .own, url: "https://relay.example.org")), to: model) {
            RPCResult(id: $0.id, error: RPCError(code: .invalidParams, message: ""))
        }
        XCTAssertFalse(rejected)
        XCTAssertEqual(model.failure, L10n.remoteAccessRelayFailed)
        XCTAssertEqual(model.remote?.relay?.kind, .koecode)
        let denied = try await submit(.rotate, to: model) {
            RPCResult(id: $0.id, error: RPCError(code: .unauthorized, message: ""))
        }
        XCTAssertFalse(denied)
        XCTAssertFalse(model.canEdit(.rotate))
        XCTAssertTrue(model.canEdit(.remote(true)))
        XCTAssertEqual(model.failure, L10n.connectionSettingsDenied)
    }

    func testFixedRelayAndRole() async throws {
        let fixed = await connect()
        try await answerReads(fixed.settings, fixed: true)
        XCTAssertFalse(fixed.settings.canEdit(.relay(.init(kind: .none))))
        XCTAssertTrue(fixed.settings.canEdit(.remote(true)))
        await fixed.disconnect()
        let unpaired = await connect(.unavailable)
        XCTAssertFalse(unpaired.settings.online)
        XCTAssertTrue(calls.isEmpty)
        await unpaired.disconnect()
        let guest = await connect(authenticated: false)
        XCTAssertFalse(guest.settings.online)
        XCTAssertTrue(calls.isEmpty)
    }

    func testFailedReadBlocksDestructiveEditUntilRefresh() async throws {
        let client = await connect()
        let model = client.settings
        try await waitFor { self.calls.count == 2 }
        for rpc in calls {
            if rpc.method == RPCMethods.RemoteStatus.name {
                transport.deliver(Frame(RPCResult(id: rpc.id, error: RPCError(code: .unavailable, message: ""))))
            } else {
                let status = LocalNetworkStatus(enabled: true, tcp: .init(state: .listening))
                transport.deliver(Frame(RPCResult(id: rpc.id, RPCMethods.LocalNetworkStatus.self, result: .init(status: status))))
            }
        }
        try await waitFor { model.direct != nil && model.readFailures.contains(.remote) }
        XCTAssertFalse(model.canEdit(.direct(false)))
        XCTAssertTrue(model.canEdit(.additional("")))
        await model.refresh()
        try await waitFor { self.calls.count == 4 }
        let rpc = try XCTUnwrap(calls.last { $0.method == RPCMethods.RemoteStatus.name })
        let status = RemoteStatus(enabled: true, state: .off, forwardNodeKey: "", relay: .init(kind: .none))
        transport.deliver(Frame(RPCResult(id: rpc.id, RPCMethods.RemoteStatus.self, result: .init(status: status))))
        try await waitFor { model.canEdit(.direct(false)) }
        XCTAssertTrue(model.localOnly(after: .direct(false)))
        XCTAssertTrue(model.readFailures.isEmpty)
    }

    func testEventWinsOverReadAndLossRefreshesWithoutResending() async throws {
        let client = await connect()
        let model = client.settings
        try await waitFor { self.calls.count == 2 }
        transport.deliver(Frame(RemoteChanged(enabled: true, state: .off, relay: .init(kind: .none)).asMessage, seq: 1))
        try await waitFor { model.remote?.enabled == true }
        try await answerReads(model)
        XCTAssertTrue(model.localOnly(after: .direct(false)))
        let task = Task { await model.apply(.remote(false)) }
        try await waitFor { self.calls.count == 3 }
        transport.cut()
        let accepted = await task.value
        XCTAssertFalse(accepted)
        XCTAssertEqual(model.failure, L10n.connectionSettingsLost)
        XCTAssertEqual(model.remote?.enabled, true)
        engine.welcome.bootID = "next"
        _ = await client.connect()
        try await waitFor { self.calls.count == 2 }
        let stale = LocalNetworkStatus(enabled: false, tcp: .init(state: .off), addresses: [])
        model.confirm(stale, generation: 1)
        XCTAssertEqual(model.direct?.enabled, true)
        XCTAssertFalse(model.canEdit(.remote(false)))
        try await answerReads(model)
        try await waitFor { model.remote?.enabled == false }
        XCTAssertEqual(calls.count, 2)
    }
}

/// Shared by the simulator's link pairing and the Mac test host's PIN pairing.
/// Both transports terminate at the same isolated engine. Never enable the
/// tunnel with a public relay selected.
@MainActor
func exerciseConnectionSettings(local: EngineClient, device: HostConnection) async throws {
    let computer = local.settings, mobile = device.settings
    func eventually(_ condition: () -> Bool, line: UInt = #line) async throws {
        for _ in 0..<250 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTFail("Settings did not converge", line: line)
        throw EngineRPCError.timedOut
    }
    func readBoth() async throws {
        try await checkConnectionSettings(local, device)
    }
    func change(_ owner: EngineConnectionSettings, _ edit: EngineConnectionSettings.Edit,
                line: UInt = #line) async throws {
        guard await owner.apply(edit) else {
            XCTFail(owner.failure ?? "Edit unavailable", line: line)
            throw EngineRPCError.timedOut
        }
        try await readBoth()
    }
    _ = await device.connect()
    try await readBoth()
    XCTAssertEqual(device.presentation.route?.isTailcat, false)
    XCTAssertEqual(computer.remote?.enabled, false)
    try await change(computer, .additional("studio.example.org"))
    XCTAssertEqual(mobile.direct?.additionalAddress, "studio.example.org")
    try await change(mobile, .additional("lab.example.org"))
    XCTAssertEqual(computer.direct?.additionalAddress, "lab.example.org")
    try await change(computer, .additional(""))
    XCTAssertTrue(mobile.direct?.additionalAddress?.isEmpty ?? true)
    let invalid = await mobile.apply(.relay(.init(kind: .own, url: "http://example.org")))
    XCTAssertFalse(invalid)
    try await readBoth()
    XCTAssertEqual(computer.remote?.relay?.kind, .koecode)
    let unavailable = await mobile.apply(.relay(.init(kind: .own, url: "https://127.0.0.1:1")))
    XCTAssertFalse(unavailable)
    XCTAssertNotNil(mobile.failure)
    try await readBoth()
    XCTAssertEqual(computer.remote?.relay?.kind, .koecode)
    XCTAssertFalse(mobile.privateConnection)
    try await change(mobile, .relay(.init(kind: .none)))
    guard computer.remote?.relay?.kind == RelayKind.none else { return XCTFail("Expected no relay") }
    XCTAssertTrue(computer.privateConnection)
    try await change(computer, .relay(.init(kind: .koecode)))
    XCTAssertFalse(mobile.privateConnection)
    try await change(mobile, .relay(.init(kind: .none)))
    try await change(computer, .remote(true))
    XCTAssertEqual(mobile.remote?.state, .off)
    try await change(mobile, .remote(false))
    XCTAssertEqual(computer.remote?.relay?.kind, RelayKind.none)
    try await change(computer, .additional("studio.example.org"))
    XCTAssertTrue(mobile.localOnly(after: .direct(false)))
    XCTAssertTrue(mobile.interrupts(device.presentation.route, edit: .direct(false)))
    let confirmed = await mobile.apply(.direct(false))
    XCTAssertTrue(confirmed)
    XCTAssertNil(mobile.failure)
    XCTAssertEqual(mobile.direct?.enabled, false)
    try await eventually { !mobile.online && computer.direct?.enabled == false }
    _ = try await local.call(RPCMethods.LocalNetworkStatus.self, .init())
    XCTAssertTrue(computer.localOnly())
    XCTAssertFalse(computer.privateConnection)
    XCTAssertEqual(computer.direct?.addresses, [])
    XCTAssertEqual(computer.direct?.additionalAddress, "studio.example.org")
    await device.disconnect()
    let reopened = await computer.apply(.direct(true))
    XCTAssertTrue(reopened)
    _ = await device.connect()
    try await readBoth()
    XCTAssertEqual(mobile.direct?.enabled, true)
    XCTAssertEqual(mobile.direct?.additionalAddress, "studio.example.org")
    try await change(mobile, .additional(""))
}

/// Compare each form with fresh reads as well as with its peer. Two equally
/// stale snapshots must not pass, and the tunnel credentials stay out of logs.
@MainActor
func checkConnectionSettings(_ local: EngineClient, _ device: HostConnection) async throws {
    for client in [local, device.client] {
        let direct = try await client.call(RPCMethods.LocalNetworkStatus.self, .init()).status
        let remote = try await client.call(RPCMethods.RemoteStatus.self, .init()).status
        XCTAssertEqual(client.settings.direct, direct)
        XCTAssertEqual(client.settings.remote?.enabled, remote.enabled)
        XCTAssertEqual(client.settings.remote?.state, remote.state)
        XCTAssertEqual(client.settings.remote?.relay, remote.relay)
        XCTAssertEqual(client.settings.remote?.relayFixed, remote.relayFixed)
        XCTAssertEqual(client.settings.remote?.reason, remote.reason)
    }
    XCTAssertEqual(local.settings.direct, device.settings.direct)
    XCTAssertEqual(local.settings.remote, device.settings.remote)
}
