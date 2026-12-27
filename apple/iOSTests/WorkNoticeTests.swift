// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI
import XCTest
@testable import iOS

@MainActor
final class WorkNoticeTests: XCTestCase {
    private func waitFor(file: StaticString = #filePath, line: UInt = #line, _ condition: () -> Bool) async throws {
        for _ in 0..<250 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTFail("Timed out waiting for the work view", file: file, line: line)
        throw WaitError.timeout
    }

    private enum WaitError: Error { case timeout }

    #if DEBUG
    func testEngineStripVisibility() {
        let connected = ScreenshotDemo.Work.recovered.presentation
        XCTAssertFalse(EngineStatusStrip.showsEngine(visibleCount: 1, notice: connected.notice))
        for work in [ScreenshotDemo.Work.failed, .returning, .revoked] {
            XCTAssertTrue(EngineStatusStrip.showsEngine(visibleCount: 1, notice: work.presentation.notice))
        }
        XCTAssertTrue(EngineStatusStrip.showsEngine(visibleCount: 2, notice: connected.notice))
    }

    @Observable
    fileprivate final class Controls {
        var work = ScreenshotDemo.Work.open
        var target = ScreenshotDemo.WorkPopover.avatar
        var avatar = CGRect.zero
        var menu = CGRect.zero
    }

    /// The same controls that the title and header mount, on a narrow proposal.
    private struct Title: View {
        let controls: Controls
        let actions = EngineNoticeActions(id: UUID(), name: "Studio") { _, _ in }

        var body: some View {
            let engine = controls.work.presentation
            HStack(spacing: 2) {
                if controls.target == .header, let notice = engine.notice {
                    EngineNoticeButton(notice: notice, actions: actions, isHeader: true) {
                        Text(actions.name).frame(height: 44)
                    }
                } else {
                    SessionAvatar(size: UIDevice.current.userInterfaceIdiom == .pad ? .pad : .phone,
                                  project: nil, isKoe: true, sessionColor: .green, engine: engine, actions: actions)
                        .fixedSize()
                        .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { controls.avatar = $0 }
                }
                Text(String(repeating: "Recipes ", count: 15))
                    .titlePartMenu(help: L10n.sessionActions) { Button(L10n.clearContext) {} }
                    .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { controls.menu = $0 }
            }
            .frame(width: 244)
            .environment(\.workPopover, controls.target)
        }
    }

    func testTitleAndHeaderPresentIndependentPopoversAndReleaseOnRecovery() async throws {
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let previous = scene.keyWindow
        let window = UIWindow(windowScene: scene)
        defer { window.isHidden = true; previous?.makeKey() }
        for target in [ScreenshotDemo.WorkPopover.avatar, .header, .menu] {
            let controls = Controls()
            controls.target = target
            controls.work = target == .header ? .revoked : .open
            let host = UIHostingController(rootView: Title(controls: controls))
            window.rootViewController = host
            window.makeKeyAndVisible()
            try await waitFor { host.presentedViewController?.viewIfLoaded?.window != nil }
            let popover = try XCTUnwrap(host.presentedViewController)
            XCTAssertNotNil(popover.popoverPresentationController)
            if target != .header {
                XCTAssertGreaterThanOrEqual(controls.avatar.width, 44)
                XCTAssertGreaterThanOrEqual(controls.menu.width, 44)
                XCTAssertLessThanOrEqual(controls.avatar.maxX, controls.menu.minX)
                XCTAssertLessThanOrEqual(controls.menu.maxX - controls.avatar.minX, 245)
            }
            try await waitFor { !popover.isBeingPresented }
            controls.work = .appOld
            await Task.yield()
            XCTAssertTrue(host.presentedViewController === popover)
            if target == .menu {
                host.dismiss(animated: false)
            } else {
                controls.work = .recovered
            }
            try await waitFor { host.presentedViewController == nil }
        }
    }
    #endif

    private func engine(session id: UUID, koe: Bool) -> FakeEngine {
        let engine = FakeEngine()
        let name = koe ? "Koe" : String(repeating: "Recipes ", count: 15)
        let session = KoeWire.Session(id: EngineID.wire(id), rev: 1, name: name, kind: .agent,
            path: "~/Recipes", fullPath: "/tmp/Recipes", sortOrder: 0, isOrchestrator: koe,
            agentSessionID: "agent", status: .running, activity: .idle, turnOrigin: nil,
            activeSubagentIDs: [], pendingPermission: nil, holdingPeerMessage: false)
        engine.rpcResponder = { rpc in
            if rpc.method == RPCMethods.SessionList.name {
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: [session]))
            }
            if rpc.method == RPCMethods.SessionSend.name, case .string(let message)? = rpc.params?["message_id"] {
                return RPCResult(id: rpc.id, RPCMethods.SessionSend.self, result: SessionSendResult(itemID: message))
            }
            return RPCResult(id: rpc.id, result: [:])
        }
        return engine
    }

    func testTunnelOnlyRepairUsesLinksAndChecksVisibilityAgain() {
        let mac = PairedMac(id: UUID(), name: "Studio", routes: EngineRoutes(source: .link([])),
                            port: 8765, deviceId: UUID(), addedAt: .now)
        var visible = true
        var sheet: WorkNoticeSheet?
        let router = WorkNoticeRouter(visible: { visible && mac.id == $0 ? mac : nil }, connection: { _ in nil },
            retry: { _ in XCTFail("Unexpected retry") }, push: nil, present: { sheet = $0 },
            openURL: { _ in XCTFail("Unexpected URL") })
        let action = WorkNoticeAction { router.perform($0, $1) }
        let actions = action.actions(id: mac.id, name: mac.name)
        actions(.pairAgain)
        guard case .repair(let repair) = sheet else { return XCTFail("Missing pairing sheet") }
        XCTAssertEqual(repair.id, mac.id)
        XCTAssertTrue(repair.host.isEmpty)
        visible = false
        sheet = nil
        for action in [EngineConnectionNotice.Action.pairAgain, .retry, .updateApp, .details] { actions(action) }
        XCTAssertNil(sheet)
    }

    private func openPair(in state: AppState, first: UUID, second: UUID,
                          a: FakeEngine, b: FakeEngine) async throws -> HostConnections {
        let pins = CertificateService()
        if pins.getIdentity() == nil { _ = try pins.generateIdentity(commonName: "Work test") }
        let identity = EngineDeviceIdentity(try XCTUnwrap(pins.getIdentity()))
        let engines = HostConnections(appState: state)
        for (id, fake) in [(first, a), (second, b)] {
            var config = HostConnection.Configuration(primary: .init(host: "work.invalid", port: 8765),
                identity: identity, trust: .pinned(try XCTUnwrap(identity.certificateDER)),
                client: HostConnection.deviceClientInfo())
            config.wrapTransport = { _ in fake.factory() }
            engines.open(id, configuration: config)
        }
        try await waitFor { state.sessions.count == 2 }
        return engines
    }

    #if DEBUG && targetEnvironment(simulator)
    private struct WorkTitle: View {
        let state: AppState
        let host: HostConnection
        let session: ObservedSession
        let other: UUID

        var body: some View {
            if UIDevice.current.userInterfaceIdiom == .pad {
                let title = SessionTitleData(id: session.id, name: session.name, isKoe: session.isOrchestrator)
                IPadSessionTitleMenu(title: title, session: session, host: host, newSession: { _ in })
            } else {
                SessionTitleView(appState: state, engine: host.presentation, isShowingChat: true,
                                 sessionListTitle: "", focusedEngineId: other)
            }
        }
    }

    func testAccessibleTitles() async throws {
        let detach = try AccessibilityProbe.attachAssistiveApp()
        defer { detach() }
        let services = iOSServices(shared: SharedServices())
        let state = services.appState
        let first = UUID(), second = UUID(), normal = UUID(), koe = UUID()
        let a = engine(session: normal, koe: false), b = engine(session: koe, koe: true)
        let engines = try await openPair(in: state, first: first, second: second, a: a, b: b)
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let previous = scene.keyWindow
        let window = UIWindow(windowScene: scene)
        defer { window.isHidden = true; previous?.makeKey() }
        for id in [normal, koe] {
            let host = try XCTUnwrap(engines.connection(forSession: id))
            host.selectSession(id)
            let session = state.observedSession(for: id)
            let owner = id == normal ? first : second
            let other = id == normal ? second : first
            engines.focus(other)
            let pad = UIDevice.current.userInterfaceIdiom == .pad
            var received: [EngineConnectionNotice.Action] = []
            let root = WorkTitle(state: state, host: host, session: session, other: other)
                .frame(width: 244).environment(services).environment(state)
                .environment(\.workNoticeAction, WorkNoticeAction { key, action in
                    XCTAssertEqual(key, owner)
                    received.append(action)
                })
            let controller = UIHostingController(rootView: root)
            window.rootViewController = controller
            window.makeKeyAndVisible()

            func button(_ label: String, in view: UIView) -> NSObject? {
                AccessibilityProbe.elements(view).first { $0.accessibilityLabel == label && $0.accessibilityTraits.contains(.button) }
            }
            func show(_ stage: ScreenshotDemo.Work) async throws -> NSObject {
                host.showForScreenshots(stage.presentation)
                let notice = try XCTUnwrap(stage.presentation.notice)
                let label = notice.label(engine: services.engineName(owner))
                try await waitFor { button(label, in: controller.view) != nil }
                controller.view.layoutIfNeeded()
                let nodes = AccessibilityProbe.elements(controller.view)
                XCTAssertEqual(nodes.count, 2)
                let avatar = try XCTUnwrap(nodes.first { $0.accessibilityLabel == label })
                XCTAssertTrue(avatar.accessibilityTraits.contains(.button))
                XCTAssertEqual(avatar.accessibilityHint, L10n.engineNoticeHint)
                let frame = avatar.accessibilityFrame
                XCTAssertGreaterThanOrEqual(frame.width, 44)
                XCTAssertGreaterThanOrEqual(frame.height, 44)
                XCTAssertTrue(frame.contains(avatar.accessibilityActivationPoint))
                let title = try XCTUnwrap(nodes.first { $0 !== avatar })
                XCTAssertTrue(title.accessibilityLabel?.contains(session.name) == true)
                XCTAssertLessThanOrEqual(frame.maxX, title.accessibilityFrame.minX)
                XCTAssertEqual(title.accessibilityTraits.contains(.button), pad)
                if pad {
                    XCTAssertGreaterThanOrEqual(title.accessibilityFrame.width, 44)
                    XCTAssertGreaterThanOrEqual(title.accessibilityFrame.height, 44)
                }
                return avatar
            }
            func open(_ stage: ScreenshotDemo.Work) async throws -> UIViewController {
                let avatar = try await show(stage)
                XCTAssertNil(controller.presentedViewController)
                XCTAssertTrue(avatar.accessibilityActivate())
                try await waitFor { controller.presentedViewController?.isBeingPresented == false }
                let panel = try XCTUnwrap(controller.presentedViewController)
                XCTAssertNotNil(panel.popoverPresentationController)
                return panel
            }
            for stage in [ScreenshotDemo.Work.first, .failed, .revoked, .appOld, .engineOld] {
                let panel = try await open(stage)
                let notice = try XCTUnwrap(stage.presentation.notice)
                let nodes = AccessibilityProbe.elements(panel.view)
                let labels = nodes.compactMap(\.accessibilityLabel)
                XCTAssertTrue(labels.contains { $0.contains(notice.title) })
                XCTAssertTrue(labels.contains(notice.advice))
                if let detail = notice.detail { XCTAssertTrue(labels.contains(detail)) }
                for action in notice.actions {
                    let control = try XCTUnwrap(button(action.title, in: panel.view))
                    XCTAssertFalse(control.accessibilityTraits.contains(.notEnabled))
                    XCTAssertTrue(control.accessibilityFrame.contains(control.accessibilityActivationPoint))
                }
                let primary = try XCTUnwrap(notice.actions.first)
                XCTAssertTrue(try XCTUnwrap(button(primary.title, in: panel.view)).accessibilityActivate())
                try await waitFor { controller.presentedViewController == nil }
                XCTAssertEqual(received, [primary])
                received.removeAll()
            }
            // Escape must leave the trigger reachable without entering the title menu.
            for action in [L10n.engineDetails, L10n.retry] {
                let attempt = try await open(.failed)
                let control = try XCTUnwrap(button(action, in: attempt.view))
                XCTAssertTrue(control.accessibilityPerformEscape())
                try await waitFor { controller.presentedViewController == nil }
                XCTAssertTrue(received.isEmpty)
            }
            let panel = try await open(.returning)
            host.showForScreenshots(ScreenshotDemo.Work.revoked.presentation)
            try await waitFor { button(L10n.hostRepairAction, in: panel.view) != nil }
            XCTAssertTrue(controller.presentedViewController === panel)
            host.showForScreenshots(ScreenshotDemo.Work.recovered.presentation)
            try await waitFor { controller.presentedViewController == nil }
            let remaining = AccessibilityProbe.elements(controller.view)
            XCTAssertEqual(remaining.filter { $0.accessibilityTraits.contains(.button) }.count, pad ? 1 : 0)
            let title = try XCTUnwrap(remaining.first)
            XCTAssertEqual(title.accessibilityValue, session.phaseText)
            if pad {
                XCTAssertTrue(title.accessibilityActivate())
                try await waitFor { controller.presentedViewController?.isBeingPresented == false }
                controller.dismiss(animated: false)
                try await waitFor { controller.presentedViewController == nil }
            }
        }
        await engines.close(first)
        await engines.close(second)
    }
    #endif

    func testTwoEnginesAndWorkDestinations() async throws {
        let state = AppState()
        let first = UUID(), second = UUID(), normal = UUID(), koe = UUID()
        let a = engine(session: normal, koe: false), b = engine(session: koe, koe: true)
        let engines = try await openPair(in: state, first: first, second: second, a: a, b: b)
        let home = try XCTUnwrap(engines.connection(forSession: normal))
        let other = try XCTUnwrap(engines.connection(forSession: koe))
        home.selectSession(normal)
        home.terminals.retain(sessionId: normal, slot: .agent)
        let observed = state.observedSession(for: normal)
        let title = observed.name
        XCTAssertGreaterThan(title.count, 70)
        state.appendMessageBeforeThinking(ChatMessage(text: "Recipes", type: .assistant), for: normal)
        for fake in [a, b] {
            fake.openError = .connectionFailed(posixCode: 61, description: "refused")
            fake.transports.last?.closeByPeer(code: 1001)
        }
        try await waitFor { [home, other].allSatisfy { $0.presentation.status.isFailure && !$0.sessionFeed.isAuthenticated } }
        XCTAssertTrue(observed === state.observedSession(for: normal))
        XCTAssertEqual(observed.name, title)
        XCTAssertEqual(home.terminals.consumerCount(sessionId: normal, slot: .agent), 1)
        XCTAssertEqual(home.presentation.sessionStatusColor(observed.sessionStatusColor), .red)
        XCTAssertEqual(observed.messages.last?.text, "Recipes")
        XCTAssertEqual(state.activeSessionId, normal)
        XCTAssertTrue(state.observedSession(for: koe).isOrchestrator)
        XCTAssertNotNil(home.sendPrompt("one", to: normal, isVoice: false))
        XCTAssertNotNil(home.sendPrompt("two", to: koe, isVoice: true))
        for id in [normal, koe] { XCTAssertEqual(state.messages(for: id).last?.status, .queued) }
        let mac = PairedMac(id: second, name: "Studio", localHost: "work.invalid", remoteHost: nil,
                            port: 8765, deviceId: UUID(), addedAt: .now)
        var sheet: WorkNoticeSheet?
        var url: URL?
        var route: PhoneRoute?
        var router = WorkNoticeRouter(visible: { $0 == second ? mac : nil }, connection: { engines.connections[$0] },
            retry: { engines.connections[$0]?.connectIfNeeded(manual: true) }, push: { route = $0 },
            present: { sheet = $0 }, openURL: { url = $0 })
        router.perform(first, .details)
        XCTAssertNil(route)
        router.perform(second, .details)
        XCTAssertEqual(route, .engine(second))
        let navigation = AppNavigationModel(layout: .wide)
        router.push = { if case .engine(let id) = $0 { navigation.openEngine(id) } }
        let actions = EngineNoticeActions(id: second, name: mac.name, perform: router.perform)
        actions(.details)
        XCTAssertNil(sheet)
        XCTAssertEqual(navigation.stack.settings, [.section(.engines), .engine(second)])
        navigation.stack.back()
        XCTAssertEqual(navigation.stack.top, .section(.engines))
        actions(.pairAgain)
        guard case .repair(let repair) = sheet else { return XCTFail("Missing pairing") }
        XCTAssertEqual(repair.id, second)
        XCTAssertEqual(repair.host, "work.invalid")
        actions(.updateApp)
        XCTAssertEqual(url?.absoluteString, "https://apps.apple.com/app/id6758522991")
        XCTAssertTrue(engines.connection === home)
        b.openError = nil
        actions(.retry)
        try await waitFor { state.messages(for: koe).last?.status == .sent }
        XCTAssertNil(other.presentation.notice)
        XCTAssertEqual(state.messages(for: normal).last?.status, .queued)
        a.openError = nil
        home.connectIfNeeded(manual: true)
        try await waitFor { state.messages(for: normal).last?.status == .sent }
        for (fake, id) in [(a, normal), (b, koe)] {
            let sends = fake.transports.flatMap(\.sentFrames).compactMap { frame -> RPC? in
                guard case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.SessionSend.name else { return nil }
                return rpc
            }
            XCTAssertEqual(sends.map { $0.params?["session_id"] }, [.string(EngineID.wire(id))])
        }
        XCTAssertEqual(home.presentation.sessionStatusColor(observed.sessionStatusColor), observed.sessionStatusColor)
        home.terminals.release(sessionId: normal, slot: .agent)
        await engines.close(first)
        await engines.close(second)
    }
}
