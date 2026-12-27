// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import SwiftTerm
import XCTest
@testable import KoeCode

extension MacTerminal {
    convenience init(client: EngineClient, engineSessionId: String, slot: TerminalSlot) {
        self.init(terminals: HostTerminals(client: client, streams: TerminalStreamService(keepsHistory: false)),
                  id: UUID(uuidString: engineSessionId)!, slot: slot)
    }

    var engineSessionId: String { EngineID.wire(id) }
    var clientId: String? { terminals.subscriptions.clientId }
    var driverClientId: String? { terminals.subscriptions.driver(key) }
    var drives: Bool { terminals.subscriptions.isDriving(key) }
    var openOn: TerminalOpenOn? { terminals.openOn(sessionId: id, slot: slot) }

    func sendInput(_ text: String, after delay: TimeInterval = 0) {
        terminals.subscriptions.send(Data(text.utf8), to: key, after: delay)
    }


    /// Inspect text directly so palette and cursor escape sequences cannot affect assertions.
    var screenText: String { (terminalView as? RendererAwareTerminalView)?.screenText ?? "" }
}

extension RendererAwareTerminalView {
    var screenText: String {
        let snapshot = terminalContentSnapshot(region: .history(maximumScrollbackRows: 10_000))
        return snapshot?.rows.map(\.text).joined(separator: "\n") ?? ""
    }
}

/// `MacTerminal` and an engine `MacPanelResources` over the in-memory engine, binary bytes
/// included: the terminal rpcs and stream frames it sends, and the bytes it paints and hands to
/// the terminal stream.
@MainActor
final class MacTerminalTests: XCTestCase {
    static let appId = UUID()
    static let engineId = appId.uuidString.lowercased()
    /// `FakeEngine.makeWelcome`'s client id.
    nonisolated static let ownClientId = "client-1"

    private var engine: FakeEngine!
    private var client: EngineClient!
    private var buffers: [String: Data] = [:]
    private var subscribeDriver: String?

    override func setUp() async throws {
        try await super.setUp()
        engine = FakeEngine()
        buffers = [:]
        subscribeDriver = "other-client"
        installResponder()
        var welcome = FakeEngine.makeWelcome()
        welcome.terminalDevice = Self.ownDevice
        engine.welcome = welcome
        client = EngineClient(configuration: engine.configuration { timing in
            timing.reconnectInitialDelay = .milliseconds(20)
            timing.reconnectMaxDelay = .milliseconds(20)
        })
        let state = await client.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
    }

    override func tearDown() async throws {
        await client?.disconnect()
        client = nil
        engine = nil
        try await super.tearDown()
    }

    private func installResponder() {
        let buffers = buffers
        let driver = subscribeDriver
        engine.rpcResponder = { rpc in
            switch rpc.method {
            case RPCMethods.TerminalSubscribe.name:
                let slot = rpc.params?["slot"]?.stringValue ?? ""
                return RPCResult(id: rpc.id, RPCMethods.TerminalSubscribe.self, result: TerminalSubscribeResult(
                    buffer: buffers[slot] ?? Data(), cols: 80, rows: 24, driverClientID: driver,
                    openOn: Self.device(of: driver), openOnClientID: driver, openOnDevice: Self.deviceId(of: driver)))
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(
                    sessions: [EngineSessionTranslatorTests.session(rev: 1)]))
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
    }

    // MARK: Helpers

    private func sentRPCs(_ method: String) -> [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == method { return rpc }
            return nil
        }
    }

    private func sentInput(slot: String) -> Data {
        engine.transports.flatMap(\.sentFrames).reduce(into: Data()) { data, frame in
            if case .terminalIn(let input) = frame.message, input.slot == slot,
               input.sessionID == Self.engineId {
                data.append(input.data)
            }
        }
    }

    private func subscribedProvider(slot: TerminalSlot = .agent,
                                    buffer: Data = Data()) async throws -> (MacTerminal, OutputRecorder) {
        buffers[slot.rawValue] = buffer
        installResponder()
        let provider = MacTerminal(client: client, engineSessionId: Self.engineId, slot: slot)
        let recorder = OutputRecorder(provider)
        provider.onSubmit = { recorder.userInputs += 1 }
        provider.onExit = { recorder.exits += 1 }
        provider.attach()
        try await waitUntil(2, "terminal.subscribe") { provider.isSubscribed }
        return (provider, recorder)
    }

    /// The device a client's connection is on, unnamed: the terminal is open where it drives.
    /// The Mac as the engine names it where terminals are open (`welcome.terminal_device`).
    nonisolated static let ownDevice = "mac"

    /// The device of a connection, as the engine names it: the Mac's own, any other one its own.
    nonisolated private static func deviceId(of client: String?) -> String? {
        client.map { $0 == ownClientId ? ownDevice : $0 }
    }

    nonisolated private static func device(of client: String?) -> ClientInfo? {
        client.map { ClientInfo(kind: $0 == ownClientId ? .macApp : .ipad, deviceName: "", appVersion: "1") }
    }

    /// `terminal.driver` as the engine sends it to every subscriber, the driver too; without
    /// `openOn`, the terminal is open on the device of its driver.
    private func deliverDriver(_ driver: String?, cols: Int64 = 80, rows: Int64 = 24,
                               openOn: ClientInfo? = nil, openOnClientID: String? = nil) {
        let named = openOn != nil
        engine.current?.deliver(Frame(TerminalDriver(sessionID: Self.engineId, slot: "agent", driverClientID: driver,
                                                     openOn: named ? openOn : Self.device(of: driver),
                                                     openOnClientID: named ? openOnClientID : driver,
                                                     openOnDevice: Self.deviceId(of: named ? openOnClientID ?? driver : driver),
                                                     cols: cols, rows: rows)))
    }

    private func deliverOut(_ bytes: [UInt8], slot: String = TerminalSlot.agent.rawValue) {
        engine.current?.deliver(Frame(TerminalOut(sessionID: Self.engineId, slot: slot, data: Data(bytes))))
    }

    // MARK: Subscribe and output, binary included

    func testSubscribesWithTheViewSizeAndPaintsTheBuffer() async throws {
        let (provider, recorder) = try await subscribedProvider(buffer: Data("hola\r\n".utf8))
        let calls = sentRPCs(RPCMethods.TerminalSubscribe.name)
        XCTAssertEqual(calls.count, 1)
        let params = try calls[0].params(RPCMethods.TerminalSubscribe.self)
        XCTAssertEqual(params.sessionID, Self.engineId)
        XCTAssertEqual(params.slot, "agent")
        XCTAssertEqual(params.cols, Int64(provider.size.cols))
        XCTAssertEqual(params.rows, Int64(provider.size.rows))
        XCTAssertGreaterThan(provider.size.cols, 0)
        XCTAssertEqual(recorder.data, Data("hola\r\n".utf8))
        XCTAssertTrue(provider.isRunning)
        XCTAssertNil(provider.terminalView.window)
    }

    func testBinaryAndSplitUTF8OutputPassesUntouched() async throws {
        let (provider, recorder) = try await subscribedProvider()
        // "€" is E2 82 AC: split across two frames, with bytes that are no UTF-8 at all.
        let parts: [[UInt8]] = [[0x61, 0xE2, 0x82], [0xAC, 0x00, 0xFF, 0xFE], Array("fin €\r\n".utf8)]
        for part in parts { deliverOut(part) }
        let expected = Data(parts.flatMap { $0 })
        try await waitUntil(2, "all output") { recorder.data.count == expected.count }
        XCTAssertEqual(recorder.data, expected)

        // Another session's or slot's output is not this terminal's.
        deliverOut([0x41], slot: "shell")
        engine.current?.deliver(Frame(TerminalOut(sessionID: UUID().uuidString.lowercased(), slot: "agent", data: Data([0x42]))))
        deliverOut([0x43])
        try await waitUntil(2, "the next output") { recorder.data.count == expected.count + 1 }
        XCTAssertEqual(recorder.data.last, 0x43)

        let screen = provider.screenText
        XCTAssertTrue(screen.contains("a€"), screen)
        XCTAssertTrue(screen.contains("fin €"), screen)
    }

    // MARK: Input

    func testTypedBytesGoOutAsTerminalInInOrder() async throws {
        subscribeDriver = nil
        let (provider, recorder) = try await subscribedProvider()
        let view = try XCTUnwrap(provider.terminalView as? RendererAwareTerminalView)
        provider.send(source: view, data: ArraySlice(Array("ls".utf8)))
        provider.send(source: view, data: [0x0D])
        provider.sendInput("ñ")
        provider.sendInput("!", after: 0.01)
        provider.terminals.subscriptions.send(Data([0x03]), to: provider.key)
        let expected = Data("ls\rñ!".utf8) + Data([0x03])
        try await waitUntil(2, "terminal.in") { sentInput(slot: "agent") == expected }
        XCTAssertEqual(recorder.userInputs, 1)
        XCTAssertEqual(sentInput(slot: "agent"), expected, "typing sends each keystroke once")
    }

    func testALargePasteIsSplitIntoFrames() async throws {
        let (provider, _) = try await subscribedProvider()
        let text = String(repeating: "x", count: EngineTerminalInput.chunkBytes * 2 + 10)
        provider.sendInput(text)
        try await waitUntil(2, "the whole paste") { sentInput(slot: "agent").count == text.utf8.count }
        let frames = engine.transports.flatMap(\.sentFrames).filter { $0.message.type == .terminalIn }
        XCTAssertEqual(frames.count, 3)
    }

    // MARK: Size

    /// protocol.md «Terminals: open on one device»: while the terminal is open on another device,
    /// a relayout of the Mac is only `terminal.resize`, which the engine keeps: the Mac never
    /// takes the terminal by itself, so the PTY does not bounce between sizes.
    /// Quick relayouts reach the engine in the order made, so the PTY ends at the last size.
    func testResizesReachTheEngineInTheOrderMade() async throws {
        let (provider, _) = try await subscribedProvider()
        let widths = Array(80...119)
        for cols in widths { provider.resize(cols: cols, rows: 30) }
        try await waitUntil(2, "every terminal.resize") {
            sentRPCs(RPCMethods.TerminalResize.name).count == widths.count
        }
        let sent = try sentRPCs(RPCMethods.TerminalResize.name).map { Int(try $0.params(RPCMethods.TerminalResize.self).cols) }
        XCTAssertEqual(sent, widths)
    }

    func testAResizeWhileAnotherDeviceDrivesDoesNotTakeTheControl() async throws {
        let (provider, _) = try await subscribedProvider()
        XCTAssertEqual(provider.driverClientId, "other-client")
        XCTAssertFalse(provider.drives)

        provider.resize(cols: 100, rows: 30)
        provider.resize(cols: 101, rows: 30)
        try await waitUntil(2, "terminal.resize") { sentRPCs(RPCMethods.TerminalResize.name).count == 2 }
        let resize = try sentRPCs(RPCMethods.TerminalResize.name)[1].params(RPCMethods.TerminalResize.self)
        XCTAssertEqual([resize.cols, resize.rows], [101, 30])
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertTrue(sentRPCs(RPCMethods.TerminalDrive.name).isEmpty, "a relayout took the control")
        XCTAssertFalse(provider.drives)
    }

    /// The Terminal button takes it (`take`): one `terminal.drive` at the view's size; a second
    /// press while that one is out sends nothing more. Where it is open comes from the engine.
    func testATakeOpensItHereOnce() async throws {
        let (provider, _) = try await subscribedProvider()
        XCTAssertTrue(sentRPCs(RPCMethods.TerminalDrive.name).isEmpty, "subscribing took it")
        XCTAssertEqual(provider.away, TerminalAway(device: nil))
        provider.resize(cols: 100, rows: 30)
        provider.take()
        provider.take()
        XCTAssertNil(provider.away, "a take is not away")
        try await waitUntil(2, "terminal.drive") { !sentRPCs(RPCMethods.TerminalDrive.name).isEmpty }
        let drive = try sentRPCs(RPCMethods.TerminalDrive.name)[0].params(RPCMethods.TerminalDrive.self)
        XCTAssertEqual([drive.cols, drive.rows], [100, 30])
        XCTAssertEqual(drive.slot, "agent")
        // Where it is open comes from the engine, not from the answer to the call; a stale
        // `terminal.driver` of the other device meanwhile does not make it away again.
        deliverDriver("other-client", cols: 60, rows: 20)
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertNotEqual(provider.openOn, .here)
        XCTAssertNil(provider.away)
        deliverDriver(Self.ownClientId, cols: 100, rows: 30)
        try await waitUntil(2, "open here") { provider.openOn == .here && provider.drives }
        XCTAssertEqual(sentRPCs(RPCMethods.TerminalDrive.name).count, 1)
        provider.take()
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(sentRPCs(RPCMethods.TerminalDrive.name).count, 1, "taken again while open here")
    }

    /// A take goes through the connection open when it was made: once that connection falls
    /// before the engine said the terminal is open here, the take is gone, the terminal is away
    /// again and the next connection subscribes without `drive`: no intent waits for a connection.
    func testATakeDiesWithItsConnection() async throws {
        let (provider, _) = try await subscribedProvider()
        let answers = engine.rpcResponder
        // terminal.drive is never answered: the connection falls first.
        engine.rpcResponder = { rpc in rpc.method == RPCMethods.TerminalDrive.name ? nil : answers?(rpc) }
        provider.take()
        XCTAssertNil(provider.away)
        try await waitUntil(2, "terminal.drive") { !sentRPCs(RPCMethods.TerminalDrive.name).isEmpty }
        engine.current?.cut()
        try await waitUntil(3, "subscribed again") { sentRPCs(RPCMethods.TerminalSubscribe.name).count == 2 }
        try await waitUntil(2, "resubscribed") { provider.isSubscribed }
        let params = try XCTUnwrap(sentRPCs(RPCMethods.TerminalSubscribe.name).last).params(RPCMethods.TerminalSubscribe.self)
        XCTAssertNil(params.drive, "a take outlived its connection")
        XCTAssertNotNil(provider.away)
        XCTAssertEqual(sentRPCs(RPCMethods.TerminalDrive.name).count, 1)
    }

    /// Subscribing takes nothing, also with the view on screen. Every subscription of the view
    /// says `resume`, the first one too (the app started again on its terminal), before and after
    /// another device took it: the engine, which keeps where the terminal is open, gives it back
    /// only while it is still this device's. The client keeps no memory of its own.
    func testEveryViewSubscriptionSaysResume() async throws {
        subscribeDriver = Self.ownClientId
        installResponder()
        let provider = MacTerminal(client: client, engineSessionId: Self.engineId, slot: .agent)
        provider.attach()
        try await waitUntil(2, "terminal.subscribe") { provider.isSubscribed && provider.openOn == .here }
        engine.current?.cut()
        try await waitUntil(3, "subscribed again") { sentRPCs(RPCMethods.TerminalSubscribe.name).count == 2 }
        try await waitUntil(2, "resubscribed") { provider.isSubscribed }

        subscribeDriver = "ipad"
        installResponder()
        deliverDriver("ipad")
        try await waitUntil(2, "open on the iPad") { provider.openOn == .elsewhere(nil) }
        engine.current?.cut()
        try await waitUntil(3, "subscribed a third time") { sentRPCs(RPCMethods.TerminalSubscribe.name).count == 3 }
        let params = try sentRPCs(RPCMethods.TerminalSubscribe.name).map { try $0.params(RPCMethods.TerminalSubscribe.self) }
        XCTAssertEqual(params.map(\.drive), [nil, nil, nil])
        XCTAssertEqual(params.map(\.resume), [true, true, true])
    }

    /// Open on another device, the terminal is away: its session shows the chat, nothing typed
    /// in its view reaches it (typing would take it), and a relayout takes nothing. What the app
    /// itself writes (the shell's commands) still goes out. Only a take brings it back, at the
    /// view's size.
    func testAwayOnlyATakeBringsItBack() async throws {
        let (provider, _) = try await subscribedProvider()
        let view = try XCTUnwrap(provider.terminalView as? RendererAwareTerminalView)
        var said: [TerminalAway?] = []
        provider.terminals.onAwayChanged = { _, away in said.append(away) }
        provider.take()
        try await waitUntil(2, "terminal.drive") { !sentRPCs(RPCMethods.TerminalDrive.name).isEmpty }
        deliverDriver(Self.ownClientId)
        try await waitUntil(2, "open here") { provider.openOn == .here }
        deliverDriver("ipad", cols: 60, rows: 40)
        try await waitUntil(2, "away") { provider.away != nil }
        XCTAssertEqual(said, [nil, TerminalAway(device: nil)])
        provider.send(source: view, data: ArraySlice(Array("x".utf8)))
        provider.resize(cols: 110, rows: 32)
        try await waitUntil(2, "terminal.resize") { !sentRPCs(RPCMethods.TerminalResize.name).isEmpty }
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(sentInput(slot: "agent"), Data(), "typed while away")
        provider.sendInput("y")
        try await waitUntil(2, "the app's own input") { sentInput(slot: "agent") == Data("y".utf8) }
        XCTAssertEqual(sentRPCs(RPCMethods.TerminalDrive.name).count, 1, "a relayout took it")

        provider.take()
        try await waitUntil(2, "the take") { sentRPCs(RPCMethods.TerminalDrive.name).count == 2 }
        let drive = try XCTUnwrap(sentRPCs(RPCMethods.TerminalDrive.name).last).params(RPCMethods.TerminalDrive.self)
        XCTAssertEqual([drive.cols, drive.rows], [110, 32])
        deliverDriver(Self.ownClientId, cols: 110, rows: 32)
        try await waitUntil(2, "open here again") { provider.openOn == .here }
        XCTAssertNil(provider.away)
    }

    /// The device is named. The terminal stays open on the Mac while
    /// nothing takes it. A name the engine leaves empty is «another device».
    func testAwayNamesTheDevice() async throws {
        let (provider, _) = try await subscribedProvider()
        let mac = ClientInfo(kind: .macApp, deviceName: "MacBook Pro", appVersion: "1")
        deliverDriver(Self.ownClientId, openOn: mac, openOnClientID: Self.ownClientId)
        try await waitUntil(2, "open here") { provider.openOn == .here }
        XCTAssertNil(provider.away)

        let ipad = ClientInfo(kind: .ipad, isTablet: true, deviceName: "iPad de Ana", appVersion: "1")
        deliverDriver("ipad", cols: 60, rows: 40, openOn: ipad, openOnClientID: "ipad")
        try await waitUntil(2, "away on the iPad") {
            provider.away == TerminalAway(device: TerminalDevice(name: "iPad de Ana", kind: .ipad, isTablet: true))
        }
        deliverDriver("ipad", cols: 60, rows: 40, openOn: ClientInfo(kind: .cli, deviceName: "", appVersion: "1"))
        try await waitUntil(2, "away on another device") { provider.away == TerminalAway(device: nil) }
    }

    /// Open on no device (nobody opened it since the engine started), a terminal is not away and
    /// is not taken: taking it whenever another device let it go made the size bounce.
    func testATerminalOpenOnNoDeviceIsNotTaken() async throws {
        let (provider, _) = try await subscribedProvider()
        provider.resize(cols: 100, rows: 30)
        deliverDriver("ipad", cols: 40, rows: 60)
        deliverDriver(nil, cols: 40, rows: 60)
        try await waitUntil(2, "open on no device") { provider.openOn == .nowhere }
        XCTAssertNil(provider.away)
        deliverDriver(nil, cols: 40, rows: 60)
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertTrue(sentRPCs(RPCMethods.TerminalDrive.name).isEmpty, "taken in answer to the engine")
    }

    func testAResizeNeverTakesTheTerminal() async throws {
        subscribeDriver = nil
        let (provider, _) = try await subscribedProvider()
        XCTAssertNil(provider.driverClientId)
        provider.resize(cols: 90, rows: 20)
        try await waitUntil(2, "terminal.resize") { !sentRPCs(RPCMethods.TerminalResize.name).isEmpty }
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertTrue(sentRPCs(RPCMethods.TerminalDrive.name).isEmpty, "a relayout took the terminal")
    }

    /// The view is laid out while the `terminal.subscribe` is out: an agent terminal the engine
    /// starts on demand (OpenCode's) answers only once its session is ready, and the view's
    /// first layout comes meanwhile. The subscribe asked for the size of the view not yet in a
    /// window, so once it drives the Mac sends the size the view has now, with no relayout.
    func testALayoutWhileTheSubscribeIsOutReachesThePTY() async throws {
        engine.rpcResponder = { rpc in
            rpc.method == RPCMethods.TerminalSubscribe.name ? nil : RPCResult(id: rpc.id, result: [:])
        }
        let provider = MacTerminal(client: client, engineSessionId: Self.engineId, slot: .agent)
        let view = try XCTUnwrap(provider.terminalView as? RendererAwareTerminalView)
        provider.attach()
        try await waitUntil(2, "terminal.subscribe") { !sentRPCs(RPCMethods.TerminalSubscribe.name).isEmpty }
        let subscribe = sentRPCs(RPCMethods.TerminalSubscribe.name)[0]
        let asked = try subscribe.params(RPCMethods.TerminalSubscribe.self)

        provider.sizeChanged(source: view, newCols: Int(asked.cols ?? 0) + 43, newRows: Int(asked.rows ?? 0) + 11)
        XCTAssertFalse(provider.isSubscribed)
        engine.current?.deliver(Frame(RPCResult(id: subscribe.id, RPCMethods.TerminalSubscribe.self, result: TerminalSubscribeResult(
            buffer: Data(), cols: asked.cols ?? 0, rows: asked.rows ?? 0, driverClientID: Self.ownClientId,
            openOnDevice: Self.ownDevice))))

        try await waitUntil(2, "terminal.resize") { !sentRPCs(RPCMethods.TerminalResize.name).isEmpty }
        let resize = try sentRPCs(RPCMethods.TerminalResize.name)[0].params(RPCMethods.TerminalResize.self)
        XCTAssertEqual([resize.cols, resize.rows], [(asked.cols ?? 0) + 43, (asked.rows ?? 0) + 11])
        XCTAssertEqual(resize.slot, "agent")
        XCTAssertTrue(sentRPCs(RPCMethods.TerminalDrive.name).isEmpty, "it already drives")
    }

    /// A subscribe answered at the size the view still has sends nothing more.
    func testASubscribeAtTheViewSizeSendsNoResize() async throws {
        engine.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.TerminalSubscribe.name else { return RPCResult(id: rpc.id, result: [:]) }
            let asked = try? rpc.params(RPCMethods.TerminalSubscribe.self)
            return RPCResult(id: rpc.id, RPCMethods.TerminalSubscribe.self, result: TerminalSubscribeResult(
                buffer: Data(), cols: asked?.cols ?? 0, rows: asked?.rows ?? 0, driverClientID: Self.ownClientId,
                openOnDevice: Self.ownDevice))
        }
        let provider = MacTerminal(client: client, engineSessionId: Self.engineId, slot: .agent)
        provider.attach()
        try await waitUntil(2, "terminal.subscribe") { provider.isSubscribed }
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertTrue(sentRPCs(RPCMethods.TerminalResize.name).isEmpty)
        XCTAssertTrue(sentRPCs(RPCMethods.TerminalDrive.name).isEmpty)
    }

    /// Open on this device but driven by another of its connections (one the engine has not let
    /// go yet), the terminal is here, and the Terminal button takes its size: terminal.drive.
    func testATakeDrivesWhenAnotherConnectionOfThisDeviceDrives() async throws {
        let (provider, _) = try await subscribedProvider()
        engine.current?.deliver(Frame(TerminalDriver(sessionID: Self.engineId, slot: "agent",
                                                     driverClientID: "client-old", openOnDevice: Self.ownDevice,
                                                     cols: 80, rows: 24)))
        try await waitUntil(2, "here, driven by the old connection") {
            provider.openOn == .here && provider.driverClientId == "client-old"
        }
        XCTAssertFalse(provider.drives)
        provider.take()
        try await waitUntil(2, "terminal.drive") { sentRPCs(RPCMethods.TerminalDrive.name).count == 1 }
    }

    func testAnotherDriverDoesNotBreakTheView() async throws {
        let (provider, recorder) = try await subscribedProvider()
        engine.current?.deliver(Frame(TerminalDriver(sessionID: Self.engineId, slot: "agent",
                                                     driverClientID: "iphone", openOnDevice: "iphone",
                                                     cols: 40, rows: 60)))
        deliverOut(Array("sigue".utf8))
        try await waitUntil(2, "output after the driver change") { recorder.data == Data("sigue".utf8) }
        XCTAssertEqual(provider.driverClientId, "iphone")
        XCTAssertTrue(provider.isSubscribed)
        XCTAssertTrue(provider.isRunning)
    }

    // MARK: Closed, stop and reconnection

    func testTerminalClosedEndsItAsAProcessExit() async throws {
        let (provider, recorder) = try await subscribedProvider()
        engine.current?.deliver(Frame(TerminalClosed(sessionID: Self.engineId, slot: "shell", reason: .exited)))
        engine.current?.deliver(Frame(TerminalClosed(sessionID: Self.engineId, slot: "agent", reason: .exited)))
        try await waitUntil(2, "terminalDidExit") { recorder.exits == 1 }
        XCTAssertFalse(provider.isRunning)
        XCTAssertFalse(provider.isSubscribed)
    }

    func testStopUnsubscribes() async throws {
        let (provider, _) = try await subscribedProvider()
        provider.stop()
        try await waitUntil(2, "terminal.unsubscribe") { !sentRPCs(RPCMethods.TerminalUnsubscribe.name).isEmpty }
        let params = try sentRPCs(RPCMethods.TerminalUnsubscribe.name)[0].params(RPCMethods.TerminalUnsubscribe.self)
        XCTAssertEqual(params.slot, "agent")
        XCTAssertFalse(provider.isRunning)
        // Output after the unsubscribe is not painted.
        let before = sentRPCs(RPCMethods.TerminalSubscribe.name).count
        engine.current?.cut()
        try await waitUntil(2, "reconnection") { engine.transports.count == 2 }
        try await Task.sleep(for: .milliseconds(100))
        XCTAssertEqual(sentRPCs(RPCMethods.TerminalSubscribe.name).count, before, "a stopped terminal is not subscribed again")
    }

    func testRetainedAgentSubscribesWhenAnotherDeviceStartsItAfterARefusal() async throws {
        let (shell, _) = try await subscribedProvider(slot: .shell)
        let host = shell.terminals
        let agent = MacTerminal(terminals: host, id: Self.appId, slot: .agent)
        host.sessionStarting(Self.appId)
        agent.attach()
        host.sessionStartAnswered(Self.appId, started: false)
        XCTAssertEqual(host.phase(sessionId: Self.appId, slot: .agent), .idle)
        host.sessionsRunning([Self.appId: .running])
        host.sessionsRunning([Self.appId: .running])
        try await waitUntil(2, "retained agent subscribed") { agent.isSubscribed }
        XCTAssertEqual(sentRPCs(RPCMethods.TerminalSubscribe.name).count, 2)
        XCTAssertTrue(shell.isSubscribed)
    }

    func testReattachingTheSameViewReplacesThePreviousProcess() async throws {
        let (terminal, _) = try await subscribedProvider(buffer: Data("old process".utf8))
        XCTAssertTrue(terminal.screenText.contains("old process"))
        XCTAssertNil(terminal.terminals.streams.getBuffer(sessionId: terminal.id, slot: .agent))
        terminal.stop()
        buffers["agent"] = Data("new process".utf8)
        installResponder()
        terminal.attach()
        try await waitUntil(2, "replacement painted") { terminal.screenText.contains("new process") }
        XCTAssertFalse(terminal.screenText.contains("old process"))
    }

    func testResubscribesAfterAReconnectionAndRepaints() async throws {
        let (provider, recorder) = try await subscribedProvider(buffer: Data("uno".utf8))
        buffers["agent"] = Data("uno dos".utf8)
        installResponder()
        engine.current?.cut()
        try await waitUntil(2, "a second terminal.subscribe") { sentRPCs(RPCMethods.TerminalSubscribe.name).count == 2 }
        try await waitUntil(2, "the repaint") { recorder.data.count == 3 + 7 }
        XCTAssertEqual(recorder.data, Data("unouno dos".utf8))
        XCTAssertTrue(provider.screenText.contains("uno dos"))
        XCTAssertFalse(provider.screenText.contains("unouno"))
        XCTAssertTrue(provider.isSubscribed)
        deliverOut(Array(" tres".utf8))
        try await waitUntil(2, "live output again") { recorder.data.suffix(5) == Data(" tres".utf8) }
    }

    /// A subscribe that fails once (the session still starting
    /// after an engine restart) is tried again by itself after a short wait, at the same size,
    /// and the view paints the buffer of the try that worked.
    func testASubscribeThatFailsOnceIsTriedAgain() async throws {
        let failures = FailCounter(remaining: 1)
        engine.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.TerminalSubscribe.name else { return RPCResult(id: rpc.id, result: [:]) }
            if failures.take() {
                return RPCResult(id: rpc.id, error: RPCError(code: .unavailable, message: "session: not running"))
            }
            return RPCResult(id: rpc.id, RPCMethods.TerminalSubscribe.self, result: TerminalSubscribeResult(
                buffer: Data("ya".utf8), cols: 80, rows: 24, driverClientID: nil))
        }
        let provider = MacTerminal(client: client, engineSessionId: Self.engineId, slot: .agent)
        let recorder = OutputRecorder(provider)
        provider.attach()
        let started = Date()
        try await waitUntil(3, "subscribed on the second try") { provider.isSubscribed }
        XCTAssertGreaterThanOrEqual(Date().timeIntervalSince(started),
                                    EngineTerminalRetry.delay(afterFailures: 1).seconds, "after the wait")
        let calls = try sentRPCs(RPCMethods.TerminalSubscribe.name).map { try $0.params(RPCMethods.TerminalSubscribe.self) }
        XCTAssertEqual(calls.count, 2)
        XCTAssertEqual(calls.map(\.cols), [Int64(provider.size.cols), Int64(provider.size.cols)])
        XCTAssertEqual(engine.transports.count, 1, "the same connection, not a reconnection")
        XCTAssertEqual(recorder.data, Data("ya".utf8))
    }

    // MARK: MacPanelResources in the engine

    func testEngineSessionStartsNoProcessAndItsShellIsTheEngineShellSlot() async throws {
        buffers["agent"] = Data()
        buffers["shell"] = Data("$ ".utf8)
        installResponder()
        let terminal = MacTerminal(client: client, engineSessionId: Self.engineId, slot: .agent)
        let config = SessionSnapshot(id: Self.appId, name: "S", workingDirectory: URL(fileURLWithPath: NSTemporaryDirectory()),
                                   type: .agent)
        let session = MacPanelResources(info: config, agent: terminal)
        let agent = HostSessionFeed(client: client)
        agent.start()


        session.agent.attach()
        XCTAssertTrue(terminal.isRunning)
        try await waitUntil(2, "agent subscribed") { terminal.isSubscribed }

        let shell = session.getOrCreateShell()
        let shellTerminal = shell
        XCTAssertTrue(shell.terminals === terminal.terminals)
        XCTAssertTrue(session.getOrCreateShell() === shell)
        XCTAssertEqual(shell.terminals.consumerCount(sessionId: session.id, slot: .shell), 1)
        XCTAssertEqual(shellTerminal.slot, .shell)
        XCTAssertEqual(shellTerminal.engineSessionId, Self.engineId)
        try await waitUntil(2, "shell subscribed") { shellTerminal.isSubscribed }
        let slots = try sentRPCs(RPCMethods.TerminalSubscribe.name).map { try $0.params(RPCMethods.TerminalSubscribe.self).slot }
        XCTAssertEqual(Set(slots), ["agent", "shell"])

        // A prompt is a session.send, never keys.
        _ = agent.sendPrompt("hola", to: session.id, isVoice: false)
        try await waitUntil(2, "session.send") { !sentRPCs(RPCMethods.SessionSend.name).isEmpty }
        XCTAssertEqual(try sentRPCs(RPCMethods.SessionSend.name)[0].params(RPCMethods.SessionSend.self).text, "hola")
        agent.cancel(sessionId: session.id)
        try await waitUntil(2, "session.cancel") { !sentRPCs(RPCMethods.SessionCancel.name).isEmpty }
        XCTAssertTrue(sentInput(slot: "agent").isEmpty, "nothing typed in the agent's terminal")

        // The shell's own typing is the engine shell's terminal.in.
        shell.sendInput("ls\r")
        try await waitUntil(2, "shell input") { sentInput(slot: "shell") == Data("ls\r".utf8) }

        session.detach()
        try await waitUntil(2, "both unsubscribed") { sentRPCs(RPCMethods.TerminalUnsubscribe.name).count == 2 }
        XCTAssertFalse(terminal.isRunning)
        XCTAssertTrue(sentRPCs(RPCMethods.SessionClose.name).isEmpty, "stopping the view does not close the session")
        agent.stop()
    }
}

/// How many answers of the in-memory engine still fail (its responder runs off the main actor).
private final class FailCounter: @unchecked Sendable {
    private let lock = NSLock()
    private var remaining: Int

    init(remaining: Int) { self.remaining = remaining }

    func take() -> Bool {
        lock.withLock {
            guard remaining > 0 else { return false }
            remaining -= 1
            return true
        }
    }
}

private extension Duration {
    var seconds: TimeInterval {
        let parts = components
        return TimeInterval(parts.seconds) + TimeInterval(parts.attoseconds) / 1e18
    }
}

/// Records what a terminal provider hands to its delegate and the terminal stream.
@MainActor
private final class OutputRecorder {
    private let tap: TerminalOutputTap
    var data: Data { tap.bytes }
    init(_ terminal: MacTerminal) { tap = TerminalOutputTap(terminal) }
    var exits = 0
    var userInputs = 0
}
