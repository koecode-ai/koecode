// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import KoeWire
import XCTest
@testable import KoeCode

/// An image pasted in the terminal of a session on another computer goes to its engine, which saves
/// it there and pastes its path (`terminal.paste_images`). Never the real clipboard: each test has
/// a pasteboard of its own.
@MainActor
final class TerminalImagePasteTests: XCTestCase {
    private let session = UUID()
    private var engine: FakeEngine!
    private var client: EngineClient!
    private var terminals: HostTerminals!
    private var problems: [String] = []
    private var board: NSPasteboard!

    override func setUp() async throws {
        try await super.setUp()
        engine = FakeEngine()
        engine.rpcResponder = { rpc in
            rpc.method == RPCMethods.TerminalPasteImages.name ? nil : RPCResult(id: rpc.id, result: [:])
        }
        client = EngineClient(configuration: engine.configuration())
        let state = await client.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
        problems = []
        terminals = HostTerminals(client: client, streams: TerminalStreamService(keepsHistory: false))
        terminals.onPasteFailed = { [weak self] in self?.problems.append($0) }
        board = NSPasteboard(name: .init("koecode-test-\(UUID().uuidString)"))
        board.clearContents()
    }

    override func tearDown() async throws {
        board.releaseGlobally()
        terminals.stop()
        await client.disconnect()
        try await super.tearDown()
    }

    // MARK: To the engine

    func testTheEngineGetsTheImageAndWhatIsTypedMeanwhileGoesAfterIt() async throws {
        terminals.pasteImages(picture, sessionId: session, slot: .agent)
        XCTAssertTrue(terminals.isPastingImages(sessionId: session, slot: .agent))
        type(" look\r")
        type("ls", slot: .shell)
        let rpc = try await pasteCall()
        let params = try TerminalPasteImagesParams(value: .map(XCTUnwrap(rpc.params)))
        XCTAssertEqual(params.sessionID, session.uuidString.lowercased())
        XCTAssertEqual(params.slot, "agent")
        XCTAssertEqual(params.images.map(\.mimeType), ["image/jpeg"])
        XCTAssertNotNil(PromptImageEncoding.decode(params.images[0].data))
        try await eventually("the other terminal's keys do not wait") { self.typed(slot: "shell") == "ls" }
        XCTAssertEqual(typed(), "")

        answer(rpc)
        try await eventually("the keys after the image") { self.typed() == " look\r" }
        XCTAssertFalse(terminals.isPastingImages(sessionId: session, slot: .agent))
        XCTAssertEqual(problems, [])
    }

    func testAnEngineWithoutTheCallSaysWhatToDoAndDropsWhatWasTyped() async throws {
        try await refuse(with: RPCError(code: .unknownMethod, message: "unknown method"))
        XCTAssertEqual(problems, [L10n.engineRemedyUpdateEngine])
        type("again")
        try await eventually("typing goes on") { !self.typed().isEmpty }
        XCTAssertEqual(typed(), "again", "the Return typed during the failed paste must not send the message")
    }

    func testARefusedImageShowsTheEnginesReason() async throws {
        let reason = TextType(code: "terminal_image_refused", text: "refused")
        try await refuse(with: RPCError(code: .invalidParams, message: "refused", detail: reason))
        XCTAssertEqual(problems, [L10n.engineActionFailed(reason: EngineText.display(reason))])
    }

    func testImagesPastedMeanwhileGoAfterTheFirstOnes() async throws {
        terminals.pasteImages(picture, sessionId: session, slot: .agent)
        type("a")
        terminals.pasteImages(picture, sessionId: session, slot: .agent)
        type("b")
        type("\r")
        answer(try await pasteCall())
        try await eventually("the second call") { self.pasteCalls.count == 2 }
        XCTAssertEqual(typed(), "a")
        XCTAssertTrue(terminals.isPastingImages(sessionId: session, slot: .agent))
        answer(try await pasteCall(1))
        try await eventually("the keys after it") { self.typed() == "ab\r" }
        XCTAssertFalse(terminals.isPastingImages(sessionId: session, slot: .agent))
        XCTAssertEqual(problems, [])
    }

    func testAPasteGoesOnWhenTheTerminalsViewGoes() async throws {
        terminals.retain(sessionId: session, slot: .agent, cols: 80, rows: 24)
        terminals.pasteImages(picture, sessionId: session, slot: .agent)
        type("look\r")
        let rpc = try await pasteCall()
        terminals.release(sessionId: session, slot: .agent)
        answer(rpc)
        try await eventually("the keys after the image") { self.typed() == "look\r" }
        XCTAssertEqual(problems, [])
    }

    func testOpenedOnAnotherDeviceMeanwhileNothingBehindTheImagesGoes() async throws {
        terminals.retain(sessionId: session, slot: .agent, cols: 80, rows: 24)
        terminals.pasteImages(picture, sessionId: session, slot: .agent)
        terminals.pasteImages(picture, sessionId: session, slot: .agent)
        type("look\r")
        let rpc = try await pasteCall()
        opened(on: "ipad")
        XCTAssertNotNil(terminals.away(sessionId: session, slot: .agent))
        // The images on their way bring the terminal back when they arrive.
        opened(on: nil)
        XCTAssertNil(terminals.away(sessionId: session, slot: .agent))
        answer(rpc)
        try await eventually("the end of the paste") { !self.terminals.isPastingImages(sessionId: self.session, slot: .agent) }
        type("again")
        try await eventually("typing goes on") { !self.typed().isEmpty }
        XCTAssertEqual(typed(), "again")
        XCTAssertEqual(pasteCalls.count, 1)
        XCTAssertEqual(problems, [])
    }

    func testOpenedOnAnotherDeviceOnceItsViewWentNothingBehindTheImagesGoes() async throws {
        let list = HostConnection.SessionList(client: client)
        defer { list.stop() }
        terminals = list.terminals
        terminals.pasteImages(picture, sessionId: session, slot: .agent)
        terminals.pasteImages(picture, sessionId: session, slot: .agent)
        type("look\r")
        let rpc = try await pasteCall()
        list.mirror.adopt(KoeWire.Session(id: EngineID.wire(session), rev: 1, name: "demo", kind: .agent, path: "/", fullPath: "/",
                                          sortOrder: 0, isOrchestrator: false, status: .running, activity: .idle,
                                          activeSubagentIDs: [], holdingPeerMessage: false, agentTerminalOpenOn: "ipad"))
        answer(rpc)
        try await eventually("the end of the paste") { !self.terminals.isPastingImages(sessionId: self.session, slot: .agent) }
        XCTAssertEqual(typed(), "")
        XCTAssertEqual(pasteCalls.count, 1)
    }

    func testTheConnectionLostOnTheWaySaysSoOnceAndDropsAllBehindIt() async throws {
        terminals.pasteImages(picture, sessionId: session, slot: .agent)
        type("a")
        terminals.pasteImages(picture, sessionId: session, slot: .agent)
        type("\r")
        _ = try await pasteCall()
        engine.current?.cut()
        try await eventually("the failure") { !self.problems.isEmpty }
        XCTAssertFalse(terminals.isPastingImages(sessionId: session, slot: .agent))
        let state = await client.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
        type("again")
        try await eventually("typing goes on") { !self.typed().isEmpty }
        XCTAssertEqual(typed(), "again")
        XCTAssertEqual(problems.count, 1)
        XCTAssertEqual(pasteCalls.count, 1)
    }

    func testWhatIsNoImageAndTooManyAreRefusedHere() async throws {
        terminals.pasteImages(PastedImages([{ Data("text".utf8) }]), sessionId: session, slot: .shell)
        try await eventually("not an image") { self.problems == [L10n.chatImageRefused] }
        terminals.pasteImages(PastedImages(Array(repeating: { Data() }, count: 17)), sessionId: session, slot: .shell)
        try await eventually("too many") { self.problems == [L10n.chatImageRefused, L10n.chatImageLimit] }
        XCTAssertTrue(pasteCalls.isEmpty)
    }

    func testWithoutConnectionItSaysSo() async throws {
        await client.disconnect()
        terminals.pasteImages(picture, sessionId: session, slot: .agent)
        try await eventually("not connected") { self.problems == [L10n.engineActionNotConnected] }
    }

    // MARK: From the clipboard

    func testTheTerminalTakesAnImageAndLeavesTextAlone() throws {
        let terminal = RendererAwareTerminalView(frame: .zero)
        var pastes = 0
        let png = PromptImageFixture.png(PromptImageFixture.gradient(width: 20, height: 20))
        board.setData(png, forType: .png)
        XCTAssertFalse(terminal.pasteImages(from: board), "this Mac's own terminals paste as ever")

        terminal.onPasteImages = { pastes += $0.reads.count }
        XCTAssertTrue(terminal.pasteImages(from: board))
        XCTAssertEqual(pastes, 1)

        board.clearContents()
        board.setString("text", forType: .string)
        XCTAssertFalse(terminal.pasteImages(from: board))
        board.setData(png, forType: .png)
        XCTAssertFalse(terminal.pasteImages(from: board), "text with its picture (an office copy) is text")
        XCTAssertEqual(pastes, 1)
    }

    func testAnImageFileIsReadWhenPasted() async throws {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("\(UUID().uuidString).png")
        let png = PromptImageFixture.png(PromptImageFixture.gradient(width: 20, height: 20))
        try png.write(to: url)
        defer { try? FileManager.default.removeItem(at: url) }
        board.writeObjects([url as NSURL])
        let images = try XCTUnwrap(PastedImages(board))
        let read = await images.reads[0]()
        XCTAssertEqual(read, png)
    }

    func testControlVIsThePasteOnlyInAnAgentsTerminalWithTheKeyboard() throws {
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 400, height: 300),
                              styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        let terminal = RendererAwareTerminalView(frame: window.contentView!.bounds)
        terminal.keepsMetalOffWindow = false
        terminal.controlVPastesImages = true
        window.contentView!.addSubview(terminal)
        defer { terminal.removeFromSuperview() }
        func press(_ flags: NSEvent.ModifierFlags) throws -> NSEvent {
            try XCTUnwrap(NSEvent.keyEvent(with: .keyDown, location: .zero, modifierFlags: flags, timestamp: 0,
                                           windowNumber: window.windowNumber, context: nil, characters: "\u{16}",
                                           charactersIgnoringModifiers: "v", isARepeat: false, keyCode: 9))
        }
        XCTAssertFalse(terminal.isControlV(try press(.control)), "the keyboard is elsewhere")
        XCTAssertTrue(window.makeFirstResponder(terminal))
        XCTAssertTrue(terminal.isControlV(try press(.control)))
        XCTAssertFalse(terminal.isControlV(try press([.control, .shift])))
        XCTAssertFalse(terminal.isControlV(try press(.command)))
        terminal.controlVPastesImages = false
        XCTAssertFalse(terminal.isControlV(try press(.control)), "a shell's Ctrl+V is a key")
    }

    // MARK: Helpers

    private var picture: PastedImages {
        let png = PromptImageFixture.png(PromptImageFixture.gradient(width: 40, height: 30))
        return PastedImages([{ png }])
    }

    private func refuse(with error: RPCError) async throws {
        terminals.pasteImages(picture, sessionId: session, slot: .agent)
        type("look\r")
        let rpc = try await pasteCall()
        engine.current?.deliver(Frame(RPCResult(id: rpc.id, error: error)))
        try await eventually("the failure") { !self.problems.isEmpty }
        XCTAssertFalse(terminals.isPastingImages(sessionId: session, slot: .agent))
    }

    private func type(_ text: String, slot: TerminalSlot = .agent) {
        terminals.send(Data(text.utf8), sessionId: session, slot: slot)
    }

    private func typed(slot: String = "agent") -> String {
        let bytes = engine.transports.flatMap(\.sentFrames).reduce(into: Data()) { data, frame in
            if case .terminalIn(let input) = frame.message, input.slot == slot { data.append(input.data) }
        }
        return String(decoding: bytes, as: UTF8.self)
    }

    private var pasteCalls: [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.TerminalPasteImages.name { return rpc }
            return nil
        }
    }

    private func pasteCall(_ index: Int = 0) async throws -> RPC {
        try await eventually("the call") { self.pasteCalls.count > index }
        return try XCTUnwrap(pasteCalls.dropFirst(index).first)
    }

    /// The engine says the agent's terminal is open on `device`, or on none.
    private func opened(on device: String?) {
        terminals.receive(Frame(TerminalDriver(sessionID: EngineID.wire(session), slot: "agent", driverClientID: device,
                                               openOnDevice: device, cols: 80, rows: 24)).message)
    }

    private func answer(_ rpc: RPC) {
        engine.current?.deliver(Frame(RPCResult(id: rpc.id, result: [:])))
    }

    private func eventually(_ what: String, _ condition: () -> Bool) async throws {
        let deadline = ContinuousClock.now + .seconds(5)
        while !condition() {
            guard ContinuousClock.now < deadline else { return XCTFail("timed out: \(what)") }
            try await Task.sleep(for: .milliseconds(10))
        }
    }
}
