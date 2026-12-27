// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// Voice mode passes from one device to another over `voice.handoff`.
/// Two `HostConnection`s (two test clients paired with the same engine, A an iPhone and B an
/// iPad), each with doubles of the app's voice callbacks: stop for a handoff
/// (`ActionDispatcher.stopVoiceModeForHandoff`), stop (`.stopVoiceMode`) and the response
/// received (`VoiceServicesAdapter.handoffResponseReceived`).
extension IOSClientScenarios {
    /// A asks for the handoff, B stops and answers, and A hears the
    /// answer within 1.5 s; then A turns voice on and B stops. Nobody hears itself.
    @MainActor
    func testTheOtherDeviceReleasesTheAudioAndStopsWhenVoiceTurnsOn() async throws {
        let rig = try await voiceRig()
        let a = rig.a, b = rig.b

        // The request, the other's stop and answer, the response back in time.
        let asked = ContinuousClock.now
        XCTAssertTrue(a.connection.voice.requestHandoff(), "a connected device sends the request")
        try await waitUntil(5, "B stops for the handoff") { b.callbacks.stopsForHandoff == 1 }
        try await waitUntil(5, "A hears the response") { a.callbacks.responses == 1 }
        let answered = ContinuousClock.now - asked
        XCTAssertLessThan(answered, .milliseconds(1500), "the response comes within today's wait")
        try await settle()
        XCTAssertEqual(b.callbacks.stopsForHandoff, 1, "B stops once")
        XCTAssertEqual(a.callbacks.responses, 1, "A hears one response")
        XCTAssertEqual(a.callbacks.stopsForHandoff, 0, "A does not get its own request")
        XCTAssertEqual(b.callbacks.responses, 0, "B does not get its own response")
        XCTAssertEqual(a.callbacks.stops + b.callbacks.stops, 0, "a handoff is not an `active` notice")
        XCTAssertEqual(a.sentHandoffs(), [VoiceHandoff(handoff: .request)])
        XCTAssertEqual(b.sentHandoffs(), [VoiceHandoff(handoff: .response)])

        // A turns voice on; B stops, A does not react to its own notice.
        a.connection.voice.announceActive()
        try await waitUntil(5, "B stops its voice") { b.callbacks.stops == 1 }
        try await settle()
        XCTAssertEqual(b.callbacks.stops, 1, "B stops once")
        XCTAssertEqual(a.callbacks.stops, 0, "A does not react to its own notice")
        XCTAssertEqual(b.callbacks.stopsForHandoff, 1, "`active` is not a handoff request")
        XCTAssertEqual(a.callbacks.responses, 1)
        XCTAssertEqual(a.sentHandoffs(), [VoiceHandoff(handoff: .request), VoiceHandoff(active: true)])
        XCTAssertEqual(b.sentHandoffs(), [VoiceHandoff(handoff: .response)], "B answers only requests")
    }

    /// Without a connection the request is false at once (voice turns on anyway) and
    /// the `active` notice waits until the connection authenticates; a notice still pending
    /// when voice was already turned off is not sent.
    @MainActor
    func testWithoutAConnectionTheRequestIsFalseAndActiveWaitsForTheConnection() async throws {
        let rig = try await voiceRig(connectA: false)
        let a = rig.a, b = rig.b

        let asked = ContinuousClock.now
        XCTAssertFalse(a.connection.voice.requestHandoff(), "no connection: no request")
        XCTAssertLessThan(ContinuousClock.now - asked, .milliseconds(50), "the request does not wait")
        a.connection.voice.announceActive()
        XCTAssertTrue(a.connection.voice.hasPendingActive, "the notice waits for the connection")
        try await settle()
        XCTAssertEqual(b.callbacks.stops, 0, "nothing reached B without a connection")

        try await a.connect()
        try await waitUntil(5, "B stops once A authenticates") { b.callbacks.stops == 1 }
        XCTAssertFalse(a.connection.voice.hasPendingActive)
        XCTAssertEqual(a.sentHandoffs(), [VoiceHandoff(active: true)], "the pending notice, once; no request")

        // Voice turned on while disconnected and off again before the connection came back.
        await a.connection.disconnect()
        try await waitUntil(5, "A's voice sees the connection down") { !a.connection.voice.isAuthenticated }
        a.connection.voice.isVoiceActive = { false }
        a.connection.voice.announceActive()
        XCTAssertTrue(a.connection.voice.hasPendingActive)
        try await a.connect()
        try await waitUntil(5, "the pending notice is dropped") { !a.connection.voice.hasPendingActive }
        try await settle()
        XCTAssertEqual(b.callbacks.stops, 1, "voice was off by then: nothing to announce")
        XCTAssertEqual(a.sentHandoffs(), [VoiceHandoff(active: true)])
        XCTAssertEqual(b.callbacks.stopsForHandoff + b.callbacks.responses, 0)
    }

    /// `active: false`, a notice without fields and a `handoff` this version does not
    /// know stop nothing and are not answered; a last `active: true` shows the others got there.
    @MainActor
    func testOtherNoticesStopNothingAndAreNotAnswered() async throws {
        let rig = try await voiceRig()
        let b = rig.b, other = rig.other

        try await other.sendStream(VoiceHandoff(active: false))
        try await other.sendStream(VoiceHandoff())
        try await other.sendStream(VoiceHandoff(handoff: .unknown("later"), active: false))
        try await other.sendStream(VoiceHandoff(handoff: .unknown("later")))
        try await other.sendStream(VoiceHandoff(active: true))
        try await waitUntil(5, "the last notice reaches B") { b.callbacks.stops == 1 }
        try await settle()
        for device in [rig.a, b] {
            XCTAssertEqual(device.callbacks.stops, 1, "\(device.name): only `active: true` stops the voice")
            XCTAssertEqual(device.callbacks.stopsForHandoff, 0, "\(device.name): no handoff request")
            XCTAssertEqual(device.callbacks.responses, 0, "\(device.name): no response")
            XCTAssertEqual(device.sentHandoffs(), [], "\(device.name): nothing answered")
        }

        // The same notices handed straight to the receiver (whatever the engine relays).
        let direct = VoiceCallbacksDouble()
        let voice = HostVoiceHandoff(client: other)
        defer { voice.stop() }
        direct.wire(voice)
        for notice in [VoiceHandoff(active: false), VoiceHandoff(), VoiceHandoff(handoff: .unknown("later")),
                       VoiceHandoff(handoff: .unknown("later"), active: true)] {
            voice.receive(.voiceHandoff(notice))
        }
        XCTAssertEqual(direct.stops + direct.stopsForHandoff + direct.responses, 0)
    }

    /// The Mac's own connection to its engine takes part in the handoff (`MacVoiceHandoff`,
    /// installed by `EngineService` when it makes the connection): an iPhone that turns voice on
    /// takes it from the Mac, and the Mac takes it back the same way. Voice turned on in the Mac
    /// before its engine was up is announced once the connection authenticates.
    @MainActor
    func testTheMacsOwnEngineConnectionHandsVoiceToTheIPhoneAndBack() async throws {
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine, name: "Test iPhone")
        let phone = IOSVoiceDevice(name: "iPhone", engine: engine)
        phone.connection = try hostConnection(engine, paired, log: phone.log, info: Self.phoneInfo())
        phone.callbacks.wire(phone.connection.voice)
        try await phone.connect()

        let mac = VoiceCallbacksDouble()
        var macVoiceOn = true
        let macVoice = MacVoiceHandoff(voice: .init(
            stopForHandoff: { mac.stopForHandoff() }, stop: { mac.stop() },
            responseReceived: { mac.responseReceived() }, isActive: { macVoiceOn }))
        defer { macVoice.stop() }
        // Voice on in the Mac before its engine connection exists.
        XCTAssertFalse(macVoice.requestHandoff(), "no connection yet: voice turns on without waiting")
        macVoice.voiceActivated()

        let service = EngineService(configuration: EngineServiceConfiguration(
            binary: engine.binary, dataDirOverride: engine.dataDir, socketOverride: engine.socketPath,
            environment: engine.environment, agent: EngineAgentDouble(),
            client: ClientInfo(kind: .macApp, deviceName: "Test Mac", appVersion: "test",
                               osVersion: ProcessInfo.processInfo.operatingSystemVersionString)))
        addTeardownBlock { @MainActor in service.shutDown() }
        service.voiceHandoff = macVoice
        _ = try await service.engine()
        let macHandoff = try XCTUnwrap(macVoice.handoff, "the service gave the handoff its connection")
        try await waitUntil(5, "the Mac's handoff sees the connection") { macHandoff.isAuthenticated }
        try await waitUntil(5, "the pending notice stops the iPhone") { phone.callbacks.stops == 1 }

        // The iPhone turns voice on: it asks the Mac for the audio, the Mac stops and answers.
        XCTAssertTrue(phone.connection.voice.requestHandoff())
        try await waitUntil(5, "the Mac stops for the handoff") { mac.stopsForHandoff == 1 }
        try await waitUntil(5, "the iPhone hears the Mac's response") { phone.callbacks.responses == 1 }
        macVoiceOn = false
        phone.connection.voice.announceActive()
        try await waitUntil(5, "the iPhone's `active` reaches the Mac") { mac.stops == 1 }

        // The Mac takes voice back.
        macVoiceOn = true
        XCTAssertTrue(macVoice.requestHandoff(), "a connected Mac sends the request")
        try await waitUntil(5, "the iPhone stops for the handoff") { phone.callbacks.stopsForHandoff == 1 }
        try await waitUntil(5, "the Mac hears the iPhone's response") { mac.responses == 1 }
        macVoice.voiceActivated()
        try await waitUntil(5, "the Mac's `active` stops the iPhone") { phone.callbacks.stops == 2 }

        try await settle()
        XCTAssertEqual(mac.stops, 1, "the Mac does not react to its own notices")
        XCTAssertEqual(mac.stopsForHandoff, 1)
        XCTAssertEqual(mac.responses, 1)
        XCTAssertEqual(phone.sentHandoffs(), [VoiceHandoff(handoff: .request), VoiceHandoff(active: true),
                                              VoiceHandoff(handoff: .response)])
    }

    // MARK: Helpers

    /// Waits long enough for a frame relayed by the engine to have arrived, so a count that
    /// stays put means nothing more came.
    func settle() async throws {
        try await Task.sleep(for: .milliseconds(400))
    }

    /// An engine with two paired devices, A (an iPhone, connected unless `connectA` is false)
    /// and B (an iPad, connected), each with its callback doubles, and another client over the
    /// Unix socket that can send any `voice.handoff`.
    @MainActor
    func voiceRig(connectA: Bool = true) async throws -> IOSVoiceRig {
        let engine = try await startTCPEngine()
        let pairedA = try await pairTestClient(engine, name: "Test iPhone")
        let pairedB = try await pairTestClient(engine, name: "Test iPad", tablet: true)
        let other = unixClient(engine, name: "other")
        try await connectOrFail(other, engine)
        let a = IOSVoiceDevice(name: "A", engine: engine)
        a.connection = try hostConnection(engine, pairedA, log: a.log, info: Self.phoneInfo(name: "Test iPhone"))
        let b = IOSVoiceDevice(name: "B", engine: engine)
        b.connection = try hostConnection(engine, pairedB, log: b.log, info: Self.phoneInfo(tablet: true, name: "Test iPad"))
        a.callbacks.wire(a.connection.voice)
        b.callbacks.wire(b.connection.voice)
        try await b.connect()
        if connectA { try await a.connect() }
        return IOSVoiceRig(engine: engine, a: a, b: b, other: other)
    }
}

@MainActor
struct IOSVoiceRig {
    let engine: EngineHarness
    let a: IOSVoiceDevice
    let b: IOSVoiceDevice
    let other: EngineClient
}

/// One device of the voice handoff scenarios: its connection, what it sent and its voice callbacks.
@MainActor
final class IOSVoiceDevice {
    let name: String
    let engine: EngineHarness
    let log = IOSTransportLog()
    let callbacks = VoiceCallbacksDouble()
    var connection: HostConnection!

    init(name: String, engine: EngineHarness) {
        self.name = name
        self.engine = engine
    }

    /// Connects and waits until the voice side knows the connection is trusted.
    func connect() async throws {
        let state = await connection.connect()
        guard state.isConnected else { throw IOSClientSetupError("\(name) not connected: \(state)\n\(engine.logSinceStart())") }
        let deadline = Date().addingTimeInterval(5)
        while !connection.voice.isAuthenticated {
            if Date() >= deadline { throw IOSClientSetupError("\(name): the voice side never saw the connection") }
            try await Task.sleep(for: .milliseconds(20))
        }
    }

    /// Every `voice.handoff` this device sent, in order.
    func sentHandoffs() -> [VoiceHandoff] {
        log.sent.compactMap { message in
            guard case .binary(let data) = message, let frame = try? Frame.decode(data),
                  case .voiceHandoff(let notice) = frame.message else { return nil }
            return notice
        }
    }
}

/// The voice callbacks of `iOSServices` and `MacVoiceHandoff`, counting instead of touching the voice.
@MainActor
final class VoiceCallbacksDouble {
    private(set) var stopsForHandoff = 0
    private(set) var stops = 0
    private(set) var responses = 0

    func wire(_ voice: HostVoiceHandoff) {
        voice.onStopForHandoff = { [weak self] in self?.stopForHandoff() }
        voice.onStopVoice = { [weak self] in self?.stop() }
        voice.onResponse = { [weak self] in self?.responseReceived() }
    }

    func stopForHandoff() { stopsForHandoff += 1 }
    func stop() { stops += 1 }
    func responseReceived() { responses += 1 }
}
