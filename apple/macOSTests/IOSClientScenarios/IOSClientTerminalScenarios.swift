// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Combine
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Mac's terminals on the iPhone and the iPad over KoeWire — the
/// agent's PTY, the session's shell and a project process, through `HostConnection.terminals`
/// into its `TerminalStreamService`, as the views and the overlay read them.
extension IOSClientScenarios {
    /// Every agent turn (a prompt sent or typed in the terminal) prints the prompt back.
    static let echoScript = SessionAgentScript(turns: [
        [SessionAgentScript.print("\r\neco<{{prompt}}>\r\n"), SessionAgentScript.say("Received: {{prompt}}"), SessionAgentScript.stop],
    ])

    /// Mounting the agent's terminal is one `terminal.subscribe` of
    /// the `agent` slot at the view's size, whose `buffer` reaches the service before any
    /// `terminal.out`; what is typed goes out as bytes and comes back through the agent; a new
    /// size is `terminal.resize` (no `terminal.drive`); a second view sends nothing more, and
    /// only the last one to go unsubscribes; closing is `terminal.close`.
    @MainActor
    func testTheAgentTerminalSubscribesOnceTypesBytesAndResizes() async throws {
        let rig = try await terminalRig()
        let sessionId = rig.sessionId
        let tap = TerminalTap(rig.connection.terminalStreams, sessionId: sessionId, slot: .agent)

        // One subscribe at C×F; its buffer (the agent's banner) first.
        rig.connection.terminals.retain(sessionId: sessionId, slot: .agent, cols: 97, rows: 31)
        try await waitUntil(10, "the agent's terminal subscribed") {
            rig.connection.terminals.phase(sessionId: sessionId, slot: .agent) == .subscribed
        }
        let subscribe = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalSubscribe.name, count: 1, from: "the phone")[0]
        XCTAssertEqual(subscribe.params["session_id"], .string(EngineID.wire(sessionId)))
        XCTAssertEqual(subscribe.params["slot"], .string("agent"))
        XCTAssertEqual(subscribe.params["cols"], .int(97))
        XCTAssertEqual(subscribe.params["rows"], .int(31))
        XCTAssertNil(subscribe.params["drive"], "a preview's retain does not take the control")
        let buffer = try XCTUnwrap(Self.buffer(of: subscribe))
        XCTAssertTrue(String(decoding: buffer, as: UTF8.self).contains("fakeclaude"), "the agent's banner")
        XCTAssertEqual(tap.chunks.first, buffer, "the buffer is the first thing the service gets")

        // «abc» and Enter, as bytes; the agent prints the prompt back.
        let typed = Data("añc\r".utf8)
        for byte in typed { rig.connection.terminals.send(Data([byte]), sessionId: sessionId, slot: .agent) }
        try await waitUntil(15, "the agent prints the typed prompt back") { tap.contains("eco<añc>") }
        XCTAssertEqual(rig.rpcs.count(RPCMethods.SessionSend.name), 0, "typed, not sent")
        XCTAssertEqual(rig.connection.terminalStreams.getBuffer(sessionId: sessionId, slot: .agent), tap.bytes,
                       "the service's buffer is what it delivered")

        // A new size is terminal.resize, never terminal.drive.
        rig.connection.terminals.resize(sessionId: sessionId, slot: .agent, cols: 101, rows: 33)
        let resize = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalResize.name, count: 1, from: "the phone")[0]
        XCTAssertEqual(resize.params["slot"], .string("agent"))
        XCTAssertEqual(resize.params["cols"], .int(101))
        XCTAssertEqual(resize.params["rows"], .int(33))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.TerminalDrive.name), 0)

        // A second view (the overlay's source) sends no subscribe; the first to go
        // sends nothing, the last one unsubscribes once.
        rig.connection.terminals.retain(sessionId: sessionId, slot: .agent, cols: 80, rows: 24)
        rig.connection.terminals.release(sessionId: sessionId, slot: .agent)
        try await Task.sleep(for: .milliseconds(400))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.TerminalSubscribe.name), 1, "the second view subscribes nothing")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.TerminalUnsubscribe.name), 0, "the first to go sends nothing")
        XCTAssertNotNil(rig.connection.terminalStreams.getBuffer(sessionId: sessionId, slot: .agent))
        rig.connection.terminals.release(sessionId: sessionId, slot: .agent)
        let unsubscribe = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalUnsubscribe.name, count: 1, from: "the phone")[0]
        XCTAssertEqual(unsubscribe.params["slot"], .string("agent"))
        XCTAssertNil(rig.connection.terminals.phase(sessionId: sessionId, slot: .agent))
        XCTAssertNil(rig.connection.terminalStreams.getBuffer(sessionId: sessionId, slot: .agent),
                     "the last view to go empties the buffer")

        // Closing the shell from the app is terminal.close.
        rig.connection.terminals.retain(sessionId: sessionId, slot: .shell, cols: 80, rows: 24)
        try await waitUntil(15, "the shell subscribed") {
            rig.connection.terminals.phase(sessionId: sessionId, slot: .shell) == .subscribed
        }
        rig.connection.terminals.close(sessionId: sessionId, slot: .shell)
        rig.connection.terminals.release(sessionId: sessionId, slot: .shell)
        let close = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalClose.name, count: 1, from: "the phone")[0]
        XCTAssertEqual(close.params["slot"], .string("shell"))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.TerminalUnsubscribe.name), 1, "closing ends the subscription itself")
    }

    /// A device that shows a session in its terminal asks for it (`session.open_view`): its own
    /// view is the terminal on the Mac these scenarios run on, so the session nobody had opens on
    /// this device and shows its terminal. After the user's Chat, showing it again asks for
    /// nothing: the engine keeps the view chosen. The same state of the engine shows the same.
    @MainActor
    func testShowingASessionAsksForItsTerminalUntilTheUserChoosesTheChat() async throws {
        let rig = try await terminalRig()
        let sessionId = rig.sessionId
        let observed = rig.appState.observedSession(for: sessionId)
        let terminals = rig.connection.terminals
        try await waitUntil(5, "a new session nobody has") { observed.showsChat }

        rig.connection.showSession(sessionId)
        let open = try await rig.rpcs.waitForRPCs(RPCMethods.SessionOpenView.name, count: 1, from: "the device")[0]
        XCTAssertEqual(open.params["session_id"], .string(EngineID.wire(sessionId)))
        XCTAssertEqual(open.params["view"], .string("terminal"))
        try await waitUntil(5, "the session shows its terminal, this device's") { !observed.showsChat }

        // The Chat button lets it go; the engine says so.
        terminals.letGo(sessionId: sessionId, slot: .agent)
        try await waitUntil(5, "nobody's again") { observed.showsChat }

        // Another session and back: the chat was chosen here, so nothing moves.
        rig.connection.showSession(sessionId)
        _ = try await rig.rpcs.waitForRPCs(RPCMethods.SessionOpenView.name, count: 2, from: "the device")
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertTrue(observed.showsChat, "showing it again after Chat asks for nothing")
    }

    /// `../engine/docs/protocol.md`, «Terminals: open on one device»: a terminal is open on one
    /// device, which sets its size, and only the user's take (the Terminal button) moves it. A view
    /// that appears takes nothing, a preview of the overlay neither, nor sets the size the view
    /// asked for; the device that loses it is told it is away, and keeps out while it relayouts.
    /// The phone leaving its view leaves it the phone's. Each change is one `terminal.driver`: the
    /// size does not bounce.
    @MainActor
    func testTheTerminalIsOpenOnOneDeviceAndOnlyATakeMovesIt() async throws {
        let rig = try await terminalRig()
        let sessionId = rig.sessionId
        let wire = EngineID.wire(sessionId)
        let terminals = rig.connection.terminals

        // The Mac takes the agent's terminal (its provider, over the other client) at its size.
        let mac = MacTerminal(client: rig.other, engineSessionId: wire, slot: .agent)
        mac.attach()
        try await waitUntil(10, "the Mac subscribed") { mac.isSubscribed }
        mac.resize(cols: 160, rows: 48)
        mac.take()
        try await waitUntil(5, "open on the Mac") { mac.openOn == .here }
        let viewer = unixClient(rig.engine, name: "viewer")
        try await connectOrFail(viewer, rig.engine)
        try await waitUntil(5, "the Mac drives") { mac.drives }
        let watcher = try await TerminalWatcher.watch(viewer, sessionId: wire, slot: "agent")
        let macId = try XCTUnwrap(mac.clientId)
        func driver() -> (id: String?, cols: Int64, rows: Int64)? {
            watcher.drivers.last.map { ($0.driverClientID, $0.cols, $0.rows) }
        }
        try await waitUntil(5, "the PTY at the Mac's size") { driver()?.id == macId && driver()?.cols == 160 }

        // A preview of the overlay watches without taking the size; then the phone's view
        // appears (the session remembered its terminal): it takes nothing either, and the
        // terminal is away from the phone, so its session shows the chat.
        terminals.retain(sessionId: sessionId, slot: .agent, cols: 40, rows: 20, preview: true)
        try await waitUntil(10, "the preview subscribed") { terminals.phase(sessionId: sessionId, slot: .agent) == .subscribed }
        let subscribe = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalSubscribe.name, count: 1, from: "the phone")[0]
        XCTAssertNil(subscribe.params["drive"])
        XCTAssertNil(subscribe.params["resume"], "a preview says resume")
        terminals.retain(sessionId: sessionId, slot: .agent, cols: 50, rows: 30)
        // The view comes to the terminal only the preview wanted: it subscribes again, with
        // `resume`, and the engine takes nothing from the Mac.
        let viewSubscribe = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalSubscribe.name, count: 2, from: "the phone")[1]
        XCTAssertNil(viewSubscribe.params["drive"])
        XCTAssertEqual(viewSubscribe.params["resume"], .bool(true))
        try await waitUntil(5, "away from the phone") { terminals.away(sessionId: sessionId, slot: .agent)?.device != nil }
        XCTAssertTrue(rig.appState.observedSession(for: sessionId).showsChat,
                      "the phone's session shows its chat: its terminal is the Mac's")
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(driver()?.id, macId, "a view that appeared took the size")
        XCTAssertTrue(rig.rpcs.calls(RPCMethods.TerminalDrive.name).isEmpty, "a view that appeared took it")

        // The phone's Terminal button takes it, at its view's size (not the preview's).
        terminals.take(sessionId: sessionId, slot: .agent)
        XCTAssertNil(terminals.away(sessionId: sessionId, slot: .agent), "a take is not away")
        let drive = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalDrive.name, count: 1, from: "the phone")[0]
        XCTAssertEqual(drive.params["cols"], .int(50))
        XCTAssertEqual(drive.params["rows"], .int(30))
        try await waitUntil(5, "the PTY at the phone's size") { driver()?.id != macId && driver()?.cols == 50 }
        let phoneId = try XCTUnwrap(driver()?.id)
        try await waitUntil(5, "away from the Mac") { mac.away?.device != nil }
        try await waitUntil(5, "the phone has it open") {
            terminals.openOn(sessionId: sessionId, slot: .agent) == .here
        }
        XCTAssertNil(terminals.away(sessionId: sessionId, slot: .agent))
        let changes = watcher.drivers.count

        // The Mac relayouts: its sizes are kept, the phone keeps the PTY.
        mac.resize(cols: 170, rows: 50)
        mac.resize(cols: 171, rows: 50)
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(driver()?.id, phoneId, "a relayout of the Mac took the size")
        XCTAssertEqual(watcher.drivers.count, changes, "the size bounced: \(watcher.drivers)")

        // The phone's view rotates: its new size applies, the phone still drives.
        terminals.resize(sessionId: sessionId, slot: .agent, cols: 90, rows: 20)
        try await waitUntil(5, "the phone's new size") { driver()?.id == phoneId && driver()?.cols == 90 }

        // The user leaves the terminal on the phone: it stays the phone's, away, at its size; the
        // Mac takes nothing.
        terminals.release(sessionId: sessionId, slot: .agent)
        terminals.release(sessionId: sessionId, slot: .agent)
        try await waitUntil(5, "nobody drives") { driver() != nil && driver()?.id == nil }
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertNil(driver()?.id, "the Mac took the terminal the phone left: \(watcher.drivers)")
        XCTAssertEqual(driver()?.cols, 90)
        XCTAssertNotNil(mac.away?.device, "the Mac shows it open on \(String(describing: mac.openOn)), want the phone")

        // The phone's view comes back (a session switch and back): it says `resume` and the
        // engine, where it is still open on the phone, gives it back, with no drive; it is not away
        // from its own device.
        terminals.retain(sessionId: sessionId, slot: .agent, cols: 90, rows: 20)
        try await waitUntil(10, "open on the phone again") {
            terminals.openOn(sessionId: sessionId, slot: .agent) == .here && driver()?.id != nil
        }
        let back = try XCTUnwrap(rig.rpcs.calls(RPCMethods.TerminalSubscribe.name).last)
        XCTAssertNil(back.params["drive"], "a view that came back took it")
        XCTAssertEqual(back.params["resume"], .bool(true))
        XCTAssertNil(terminals.away(sessionId: sessionId, slot: .agent))
        XCTAssertNotNil(mac.away?.device)
        terminals.release(sessionId: sessionId, slot: .agent)

        // The Mac's Terminal button takes it back; the phone's view, appearing again, takes
        // nothing and finds it away.
        mac.take()
        try await waitUntil(5, "the Mac took it back") { driver()?.id == macId && driver()?.cols == 171 }
        terminals.retain(sessionId: sessionId, slot: .agent, cols: 50, rows: 30)
        try await waitUntil(10, "away from the phone again") { terminals.away(sessionId: sessionId, slot: .agent) != nil }
        let resubscribe = try XCTUnwrap(rig.rpcs.calls(RPCMethods.TerminalSubscribe.name).last)
        XCTAssertNil(resubscribe.params["drive"], "a view that appeared took it")
        XCTAssertEqual(resubscribe.params["resume"], .bool(true), "the engine decides, not the phone")
        XCTAssertEqual(driver()?.id, macId)
        terminals.release(sessionId: sessionId, slot: .agent)
        mac.stop()
    }

    /// The app starts again (iPadOS ended it in the background, or the user did) on the session it
    /// left on its terminal: a new connection of the same device, with nothing remembered. Its view
    /// gets the terminal back from the engine (`resume`), at its size, without taking it from
    /// anyone; once another device took it meanwhile, the view finds it away and takes nothing.
    @MainActor
    func testTheAppStartedAgainGetsItsTerminalBack() async throws {
        let rig = try await terminalRig()
        let sessionId = rig.sessionId
        let wire = EngineID.wire(sessionId)
        let viewer = unixClient(rig.engine, name: "viewer")
        try await connectOrFail(viewer, rig.engine)
        let watcher = try await TerminalWatcher.watch(viewer, sessionId: wire, slot: "agent")
        func driver() -> (id: String?, cols: Int64)? { watcher.drivers.last.map { ($0.driverClientID, $0.cols) } }

        // The phone takes its agent's terminal, then the app ends with its terminal on screen.
        let first = rig.connection.terminals
        first.retain(sessionId: sessionId, slot: .agent, cols: 70, rows: 22)
        try await waitUntil(10, "subscribed") { first.phase(sessionId: sessionId, slot: .agent) == .subscribed }
        first.take(sessionId: sessionId, slot: .agent)
        try await waitUntil(5, "open on the phone") {
            first.openOn(sessionId: sessionId, slot: .agent) == .here && driver()?.cols == 70
        }
        await rig.connection.stop()
        try await waitUntil(5, "the phone is away") { driver() != nil && driver()?.id == nil }

        // The app starts again: its view of the session's terminal gets it back.
        let again = try await restartedApp(rig)
        again.terminals.retain(sessionId: sessionId, slot: .agent, cols: 72, rows: 22)
        try await waitUntil(10, "open on the phone again") {
            again.terminals.openOn(sessionId: sessionId, slot: .agent) == .here && driver()?.id != nil
        }
        XCTAssertNil(again.terminals.away(sessionId: sessionId, slot: .agent))
        try await waitUntil(5, "the session shows its terminal, the phone's") {
            !rig.appState.observedSession(for: sessionId).showsChat
        }
        XCTAssertEqual(driver()?.cols, 72, "at the view's size")
        XCTAssertTrue(again.rpcs.calls(RPCMethods.TerminalDrive.name).isEmpty, "the view took it")
        let back = try XCTUnwrap(again.rpcs.calls(RPCMethods.TerminalSubscribe.name).last)
        XCTAssertNil(back.params["drive"])
        XCTAssertEqual(back.params["resume"], .bool(true))

        // The app ends again, the Mac takes the terminal meanwhile, and the app starts once more:
        // its view finds it away and takes nothing.
        await again.connection.stop()
        let mac = MacTerminal(client: rig.other, engineSessionId: wire, slot: .agent)
        mac.attach()
        try await waitUntil(10, "the Mac subscribed") { mac.isSubscribed }
        mac.resize(cols: 160, rows: 48)
        mac.take()
        try await waitUntil(5, "open on the Mac") { mac.openOn == .here && driver()?.cols == 160 }
        let third = try await restartedApp(rig)
        third.terminals.retain(sessionId: sessionId, slot: .agent, cols: 72, rows: 22)
        try await waitUntil(10, "away from the phone") { third.terminals.away(sessionId: sessionId, slot: .agent) != nil }
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(mac.openOn, .here, "the phone's view took it from the Mac")
        XCTAssertEqual(driver()?.cols, 160)
        mac.stop()
    }

    /// The shell and a project process, byte for byte (bytes that are not
    /// valid UTF-8, and a character cut between two frames), in the same order another client
    /// of the engine gets them; while the Mac has it, nothing typed goes, and a size set
    /// meanwhile applies once this one takes it back. `terminal.closed` is `AppState.forcedTerminalClose`, and the terminal is
    /// not subscribed again after a reconnection.
    @MainActor
    func testTheShellAndAProcessArriveByteForByte() async throws {
        let rig = try await terminalRig()
        let sessionId = rig.sessionId
        let terminals = rig.connection.terminals

        // The shell.
        let shell = TerminalTap(rig.connection.terminalStreams, sessionId: sessionId, slot: .shell)
        terminals.subscribe(sessionId: sessionId, slot: .shell, cols: 80, rows: 24)
        try await waitUntil(15, "the shell's prompt") { shell.contains("shell> ") }
        let watcher = try await TerminalWatcher.watch(rig.other, sessionId: EngineID.wire(sessionId), slot: "shell")
        let command = #"printf 'ini|\xff\xfe|'; printf '\xf0\x9f'; sleep 0.3; printf '\x98\x80|fin\n'"# + "\r"
        terminals.send(Data(command.utf8), sessionId: sessionId, slot: .shell)
        let expected = Data("ini|".utf8) + Data([0xFF, 0xFE]) + Data("|".utf8) + Data([0xF0, 0x9F, 0x98, 0x80])
            + Data("|fin".utf8)
        try await waitUntil(10, "the shell's raw bytes") { shell.bytes.range(of: expected) != nil }
        try await waitUntil(10, "the other client got them") { watcher.bytes.range(of: expected) != nil }
        XCTAssertEqual(shell.bytes.slice(from: "ini|", through: "|fin\r\n"),
                       watcher.bytes.slice(from: "ini|", through: "|fin\r\n"),
                       "the service's bytes are the engine's, in order")

        // The Mac takes it; this one's size is kept, nothing it types goes, and its size applies
        // once its user takes it back («Abrir aquí»).
        _ = try await rig.other.call(RPCMethods.TerminalDrive.self,
                                     .init(sessionID: EngineID.wire(sessionId), slot: "shell", cols: 70, rows: 20),
                                     timeout: .seconds(10))
        try await waitUntil(5, "the shell away on the Mac") { terminals.away(sessionId: sessionId, slot: .shell) != nil }
        terminals.resize(sessionId: sessionId, slot: .shell, cols: 90, rows: 28)
        _ = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalResize.name, count: 1, from: "the phone")
        XCTAssertEqual(terminals.phase(sessionId: sessionId, slot: .shell), .subscribed, "another driver does not break it")
        terminals.send(Data("echo nada-$((6*7))\r".utf8), sessionId: sessionId, slot: .shell)
        terminals.take(sessionId: sessionId, slot: .shell)
        try await waitUntil(5, "the shell open here again") { terminals.away(sessionId: sessionId, slot: .shell) == nil }
        terminals.send(Data("stty size\r".utf8), sessionId: sessionId, slot: .shell)
        try await waitUntil(10, "the shell's PTY is 90×28 once this client takes it") { shell.contains("28 90") }
        XCTAssertFalse(shell.contains("nada-42"), "nothing typed while away")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.TerminalDrive.name), 1)

        // A project process.
        let project = try XCTUnwrap(rig.project)
        let defined = try await rig.other.call(RPCMethods.ProcessDefine.self, .init(
            projectID: project.id, name: "eco",
            command: #"printf 'proc-hola\n'; read line; printf 'proc-eco:%s\n' "$line"; sleep 0.5"#),
            timeout: .seconds(5)).process
        let processId = try XCTUnwrap(EngineID.app(defined.id))
        _ = try await rig.other.call(RPCMethods.ProcessStart.self, .init(projectID: project.id, processID: defined.id),
                                     timeout: .seconds(5))
        let process = TerminalTap(rig.connection.terminalStreams, sessionId: processId, slot: .process)
        terminals.subscribe(sessionId: processId, slot: .process, cols: 100, rows: 30)
        let subscribes = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalSubscribe.name, count: 2, from: "the phone")
        XCTAssertEqual(subscribes[1].params["session_id"], .string(defined.id))
        XCTAssertEqual(subscribes[1].params["slot"], .string("process"))
        XCTAssertEqual(subscribes[1].params["cols"], .int(100))
        try await waitUntil(10, "the process's output") { process.contains("proc-hola") }
        terminals.send(Data("dato\r".utf8), sessionId: processId, slot: .process)
        try await waitUntil(10, "the process got what was typed") { process.contains("proc-eco:dato") }

        // The process ends: terminal.closed is forcedTerminalClose, no new subscribe.
        try await waitUntil(10, "terminal.closed of the process") {
            rig.appState.forcedTerminalClose?.sessionId == processId
        }
        XCTAssertEqual(rig.appState.forcedTerminalClose?.slot, .process)
        XCTAssertNil(terminals.phase(sessionId: processId, slot: .process))
        try rig.cut()
        try await waitUntil(10, "the shell subscribed again") {
            rig.rpcs.count(RPCMethods.TerminalSubscribe.name) >= 3
                && terminals.phase(sessionId: sessionId, slot: .shell) == .subscribed
        }
        try await Task.sleep(for: .milliseconds(300))
        let after = rig.rpcs.calls(RPCMethods.TerminalSubscribe.name).dropFirst(2)
        XCTAssertEqual(after.map { $0.params["slot"] }, [.string("shell")], "only the shell is subscribed again")
    }

    /// After a cut, and after the engine is killed and started again, every
    /// terminal subscribed is subscribed again at its last size; new output reaches it within
    /// 5 s of the port accepting (the session, which the engine brings back stopped, started
    /// again meanwhile by another device), and the service holds the new buffer plus what came after,
    /// never the old output repeated.
    @MainActor
    func testTerminalsComeBackAfterACutAndAnEngineRestart() async throws {
        let rig = try await terminalRig()
        let sessionId = rig.sessionId
        let terminals = rig.connection.terminals
        let streams = rig.connection.terminalStreams
        let agent = TerminalTap(streams, sessionId: sessionId, slot: .agent)
        let shell = TerminalTap(streams, sessionId: sessionId, slot: .shell)
        terminals.subscribe(sessionId: sessionId, slot: .agent, cols: 90, rows: 25)
        terminals.subscribe(sessionId: sessionId, slot: .shell, cols: 80, rows: 24)
        try await waitUntil(15, "both subscribed") {
            terminals.phase(sessionId: sessionId, slot: .agent) == .subscribed
                && terminals.phase(sessionId: sessionId, slot: .shell) == .subscribed
        }
        terminals.resize(sessionId: sessionId, slot: .agent, cols: 95, rows: 27)
        _ = try await rig.rpcs.waitForRPCs(RPCMethods.TerminalResize.name, count: 1, from: "the phone")
        terminals.send(Data("antes\r".utf8), sessionId: sessionId, slot: .agent)
        try await waitUntil(15, "the agent's output before the cut") { agent.contains("eco<antes>") }
        try await waitUntil(15, "the shell's prompt") { shell.contains("shell> ") }

        // A cut: the core reconnects by itself.
        try rig.cut()
        try await waitUntil(10, "both subscribed again after the cut") {
            rig.rpcs.count(RPCMethods.TerminalSubscribe.name) >= 4
                && terminals.phase(sessionId: sessionId, slot: .agent) == .subscribed
                && terminals.phase(sessionId: sessionId, slot: .shell) == .subscribed
        }
        let again = Array(rig.rpcs.calls(RPCMethods.TerminalSubscribe.name).dropFirst(2))
        XCTAssertEqual(again.count, 2)
        let agentAgain = try XCTUnwrap(again.first { $0.params["slot"] == .string("agent") })
        XCTAssertEqual(agentAgain.params["cols"], .int(95), "its last size")
        XCTAssertEqual(agentAgain.params["rows"], .int(27))
        let newBuffer = try XCTUnwrap(Self.buffer(of: agentAgain))
        XCTAssertTrue(newBuffer.range(of: Data("eco<antes>".utf8)) != nil, "the engine's scrollback")
        let kept = try XCTUnwrap(streams.getBuffer(sessionId: sessionId, slot: .agent))
        XCTAssertEqual(kept.prefix(newBuffer.count), newBuffer, "the new buffer, not appended to the old one")
        XCTAssertEqual(kept.occurrences(of: Data("eco<antes>".utf8)), 1, "the old output not repeated")
        terminals.send(Data("despues\r".utf8), sessionId: sessionId, slot: .agent)
        try await waitUntil(15, "new output after the cut") {
            streams.getBuffer(sessionId: sessionId, slot: .agent)?.range(of: Data("eco<despues>".utf8)) != nil
        }

        // The engine killed and started again on the same port.
        try rig.engine.kill()
        try await waitUntil(5, "the connection notices the engine is gone") { !rig.connection.isConnected }
        let before = rig.rpcs.count(RPCMethods.TerminalSubscribe.name)
        try rig.engine.start(reusingPort: true)
        try await ensureTCPListening(rig.engine)
        let portOpen = Date()
        // Another device starts it again; where the engine has reopened it by itself, the start
        // is a conflict.
        let other = unixClient(rig.engine, name: "after the restart")
        try await connectOrFail(other, rig.engine)
        do {
            _ = try await other.call(RPCMethods.SessionStart.self, .init(sessionID: EngineID.wire(sessionId)),
                                     timeout: .seconds(10))
        } catch EngineRPCError.engine(let error) where error.code == .conflict {}
        do {
            try await waitUntil(10, "the shell subscribed again on the new engine") {
                terminals.phase(sessionId: sessionId, slot: .shell) == .subscribed
            }
        } catch {
            let tries = rig.rpcs.calls(RPCMethods.TerminalSubscribe.name).dropFirst(before).map { "\($0.params["slot"] ?? .nil): \($0.outcome)" }
            throw IOSClientSetupError("\(error)\n\(tries.joined(separator: "\n"))\n\(rig.engine.logSinceStart())")
        }
        let shellMark = "vuelta_\(Int.random(in: 100...999))"
        terminals.send(Data("echo \(shellMark)$((1+1))\r".utf8), sessionId: sessionId, slot: .shell)
        try await waitUntil(5, "new output within 5 s of the port accepting") {
            streams.getBuffer(sessionId: sessionId, slot: .shell)?.range(of: Data("\(shellMark)2".utf8)) != nil
        }
        XCTAssertLessThan(Date().timeIntervalSince(portOpen), 5)
        let restarted = rig.rpcs.calls(RPCMethods.TerminalSubscribe.name).dropFirst(before)
        XCTAssertTrue(restarted.contains { $0.params["slot"] == .string("shell") })
        XCTAssertTrue(restarted.contains { $0.params["slot"] == .string("agent") && $0.params["cols"] == .int(95) },
                      "the agent's terminal asked for again at its last size")
        try await waitUntil(10, "the agent's terminal subscribed again on the new engine") {
            terminals.phase(sessionId: sessionId, slot: .agent) == .subscribed
        }
        let agentNow = streams.getBuffer(sessionId: sessionId, slot: .agent) ?? Data()
        XCTAssertNil(agentNow.range(of: Data("eco<despues>".utf8)), "the old agent's output is not kept")
        let lastAgent = try XCTUnwrap(rig.rpcs.calls(RPCMethods.TerminalSubscribe.name)
            .last { $0.params["slot"] == .string("agent") && Self.buffer(of: $0) != nil })
        XCTAssertEqual(agentNow.prefix(Self.buffer(of: lastAgent)?.count ?? 0), Self.buffer(of: lastAgent),
                       "the new engine's buffer")
    }

    /// A new host subscribes nothing of the first one's terminals, and the first one's
    /// buffers are empty. No consumer of the first host is counted anymore,
    /// so the new host's first view of the same key subscribes (the count lives per host).
    @MainActor
    func testANewHostSubscribesNothingOfTheFirst() async throws {
        let rig = try await terminalRig()
        let sessionId = rig.sessionId
        let first = rig.connection
        first.terminals.retain(sessionId: sessionId, slot: .agent, cols: 80, rows: 24)
        XCTAssertEqual(first.terminals.consumerCount(sessionId: sessionId, slot: .agent), 1)
        try await waitUntil(10, "subscribed on the first host") {
            first.terminals.phase(sessionId: sessionId, slot: .agent) == .subscribed
                && first.terminalStreams.getBuffer(sessionId: sessionId, slot: .agent) != nil
        }

        let second = try await HostFixture.make(on: try await startPlanEngine(), name: "Dos", in: self)
        let active = HostConnections(appState: rig.appState)
        addTeardownBlock { await active.connection?.stop() }
        let secondConnection = active.switchTo(try second.configuration(self), connect: false)
        let rpcs = SessionRPCLog()
        await secondConnection.client.setRPCObserver(rpcs.observer)
        first.detach()
        secondConnection.connectIfNeeded()
        try await second.waitShown(in: rig.appState, connection: secondConnection, by: self)
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(rpcs.count(RPCMethods.TerminalSubscribe.name), 0, "\(rpcs.all.map(\.method))")
        XCTAssertTrue(secondConnection.terminals.wanted.isEmpty)
        XCTAssertTrue(first.terminals.wanted.isEmpty)
        XCTAssertNil(first.terminalStreams.getBuffer(sessionId: sessionId, slot: .agent), "the first host's buffers emptied")
        XCTAssertEqual(first.terminals.consumerCount(sessionId: sessionId, slot: .agent), 0, "no count of the first host left")
        XCTAssertEqual(secondConnection.terminals.consumerCount(sessionId: sessionId, slot: .agent), 0)
        secondConnection.terminals.retain(sessionId: sessionId, slot: .agent, cols: 80, rows: 24)
        XCTAssertEqual(secondConnection.terminals.wanted.count, 1, "the new host's first view wants the terminal")
        secondConnection.terminals.release(sessionId: sessionId, slot: .agent)
        XCTAssertTrue(secondConnection.terminals.wanted.isEmpty, "and its last one lets it go")
    }

    // MARK: Helpers

    /// An engine running the fake claude, a project with one running session made by
    /// another client, and the phone connected with its rpcs recorded.
    @MainActor
    func terminalRig() async throws -> IOSTerminalRig {
        let engine = try await startTCPEngine(try agentEngineOptions(Self.echoScript))
        // A login shell without a ~/.zshrc would start zsh's new-user menu.
        try "PROMPT='shell> '\n".write(to: engine.home.appendingPathComponent(".zshrc"), atomically: true, encoding: .utf8)
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "other")
        try await connectOrFail(other, engine)
        let project = try await createProject("Terminales", on: engine, with: other)
        let session = try await createSession("agente", in: project, with: other)
        let sessionId = try XCTUnwrap(EngineID.app(session.id))
        try await waitUntil(20, "the session running and idle") {
            let list = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            return list.contains { $0.id == session.id && $0.status == .running && $0.activity == .idle }
        }
        let appState = AppState()
        let log = IOSTransportLog()
        let connection = try hostConnection(engine, paired, appState: appState, log: log)
        let rig = IOSTerminalRig(engine: engine, other: other, connection: connection, appState: appState,
                                 sessionId: sessionId, project: project, log: log, paired: paired)
        await connection.client.setRPCObserver(rig.rpcs.observer)
        let state = await connection.connect()
        guard state.isConnected else { throw IOSClientSetupError("not connected: \(state)\n\(engine.logSinceStart())") }
        return rig
    }

    /// The phone's app started again: a new connection of the same paired device, with a new
    /// `HostConnection` (nothing of the first one's terminals), its rpcs recorded.
    @MainActor
    func restartedApp(_ rig: IOSTerminalRig) async throws -> (connection: HostConnection, terminals: HostTerminals,
                                                               rpcs: SessionRPCLog) {
        let connection = try hostConnection(rig.engine, rig.paired, appState: rig.appState)
        let rpcs = SessionRPCLog()
        await connection.client.setRPCObserver(rpcs.observer)
        let state = await connection.connect()
        guard state.isConnected else { throw IOSClientSetupError("not connected: \(state)\n\(rig.engine.logSinceStart())") }
        return (connection, connection.terminals, rpcs)
    }

    static func buffer(of record: EngineRPCRecord) -> Data? {
        guard case .result(let result) = record.outcome else { return nil }
        switch result["buffer"] {
        case .binary(let data): return data
        case .nil, .none: return Data()
        default: return nil
        }
    }
}

/// The phone's side of a terminal scenario.
@MainActor
final class IOSTerminalRig {
    let engine: EngineHarness
    let other: EngineClient
    let connection: HostConnection
    let appState: AppState
    let sessionId: UUID
    let project: KoeWire.Project?
    let log: IOSTransportLog
    /// The phone's pairing, for its app started again (`restartedApp`).
    let paired: IOSTestClient
    /// Every rpc the phone sent.
    let rpcs = SessionRPCLog()

    init(engine: EngineHarness, other: EngineClient, connection: HostConnection, appState: AppState,
         sessionId: UUID, project: KoeWire.Project?, log: IOSTransportLog, paired: IOSTestClient) {
        self.engine = engine
        self.other = other
        self.connection = connection
        self.appState = appState
        self.sessionId = sessionId
        self.project = project
        self.log = log
        self.paired = paired
    }

    /// Cuts the connection under the core (its transport closes), which reconnects by itself.
    func cut() throws {
        let transport = try XCTUnwrap(log.last, "no transport to cut")
        transport.close()
    }

}

/// What one terminal's views get from the service, chunk by chunk, in order.
@MainActor
final class TerminalTap {
    private(set) var chunks: [Data] = []
    private var subscription: AnyCancellable?

    init(_ service: TerminalStreamService, sessionId: UUID, slot: TerminalSlot) {
        subscription = service.outputPublisher
            .filter { $0.sessionId == sessionId && $0.slot == slot }
            .sink { [weak self] output in
                MainActor.assumeIsolated { self?.chunks.append(output.data) }
            }
    }

    var bytes: Data { chunks.reduce(into: Data()) { $0.append($1) } }

    func contains(_ text: String) -> Bool {
        bytes.range(of: Data(text.utf8)) != nil
    }
}

extension Data {
    func occurrences(of needle: Data) -> Int {
        var count = 0
        var start = startIndex
        while let found = range(of: needle, in: start..<endIndex) {
            count += 1
            start = found.upperBound
        }
        return count
    }
}
