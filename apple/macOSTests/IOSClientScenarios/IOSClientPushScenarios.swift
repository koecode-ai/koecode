// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import UserNotifications
import XCTest
@testable import KoeCode

// The push registrar with the real connection, on a `HostConnection` to an engine of the harness.
// The engine is the `koecode-push` test build, a `koecode_testkey` build whose push relay is the
// engine's simulation (engine/tools/pushrelaysim, with -any) on the 127.0.0.1 port stamped into it,
// so nothing reaches KoeCode's relay nor Apple. The simulation keeps each push's ciphertext, and the
// test opens it with the app's own code (`PushMessage`, the extension's path): what the engine
// encrypts in Go opens in Swift with the keys the registrar gave it. The engine never registers with
// the relay: the registrar asks it for the engine's permit, as the app asks KoeCode's relay with the
// account's proof, here through the simulation's `/_sim/permit`, and hands it over in `relay_permit`.

extension IOSClientScenarios {

    /// Each authenticated connection registers the APNs channel once: the token in hex, the build's
    /// environment, this device's public key, the engine's own secret and the alert groups; the
    /// hello announces nothing of push. `koecode alerts test` reaches the relay, and its push opens
    /// with the app's keys into the localized test alert. A reconnection registers again.
    @MainActor
    func testRealConnectionRegistersTheAPNsChannel() async throws {
        let rig = try await pushRig()
        try await rig.connect()

        let hello = try XCTUnwrap(rig.hellos().first, "the phone's hello")
        XCTAssertEqual(Set(hello.deviceCapabilities ?? []), Set(HostDeviceRPCs.deviceCapabilities))
        try await rig.waitForRegisters(1)
        let params = try XCTUnwrap(rig.rpcs.calls(RPCMethods.DeviceRegisterPush.name).first?.params)
        XCTAssertEqual(params["provider"], .string("apns"))
        XCTAssertEqual(params["token"], .string(IOSPushRig.tokenHex))
        XCTAssertEqual(params["environment"], .string("development"))
        let key = try XCTUnwrap(rig.keys.existingPrivateKey())
        let engineID = try XCTUnwrap(rig.connection.info?.engineID)
        let auth = try XCTUnwrap(rig.keys.engines()[engineID]?.auth)
        XCTAssertEqual(params["keys"], .map(["p256dh": .string(key.publicKey.x963Representation.base64URLEncoded),
                                                "auth": .string(auth.base64URLEncoded)]))
        XCTAssertNil(params["alerts"], "the switches live in the engine")
        guard case .string(let permit) = params["relay_permit"] else {
            return XCTFail("the engine's permit from the relay, as JSON text")
        }
        XCTAssertNotNil(try? JSONSerialization.jsonObject(with: Data(permit.utf8)))
        let registered = await rig.registrar.registeredHostIDs
        XCTAssertEqual(registered, [rig.hostID])

        // The test alert, through the simulated relay, opened as the extension opens it.
        let output = try await rig.engine.runCLI(["alerts", "test"])
        XCTAssertTrue(output.contains("Sent to device"), output)
        let pushes = try await rig.sim.pushes()
        let push = try XCTUnwrap(pushes.last, "the relay got no push")
        XCTAssertEqual(push["platform"] as? String, "apns")
        XCTAssertEqual(push["environment"] as? String, "sandbox")
        XCTAssertEqual(push["token"] as? String, IOSPushRig.tokenHex)
        XCTAssertEqual(push["kind"] as? String, "alert")
        let userInfo: [AnyHashable: Any] = ["aps": ["alert": ["loc-key": "push_alert_fallback"], "mutable-content": 1],
                                            "p": try XCTUnwrap(push["p"] as? String)]
        guard case .alert(let payload) = try PushMessage.read(userInfo, keys: rig.keys) else {
            return XCTFail("the test alert opened as something else")
        }
        XCTAssertEqual(payload.engineID, engineID)
        let content = try XCTUnwrap(PushNotifications.content(for: payload, engineName: "Motor",
                                                              original: UNNotificationContent()))
        XCTAssertEqual(content.title, L10n.pushTestAlertTitle)
        XCTAssertFalse(content.body.isEmpty)
        XCTAssertEqual(PushNotifications.identity(of: content)?.alertID, payload.alert.id)

        // A cut and a reconnection: the new connection registers again.
        try XCTUnwrap(rig.log.last, "no transport to cut").close()
        try await waitUntil(15, "connected again on a new transport") {
            rig.log.count >= 2 && rig.connection.isConnected
        }
        try await rig.waitForRegisters(2)
        XCTAssertEqual(rig.rpcs.count(RPCMethods.DeviceRegisterPush.name), 2)
    }

    /// Forgetting the host from Settings (`HostConnections.forget`, the app's path) sends only
    /// `device.unpair`: the engine drops the device's push channel with it, and `alerts test` then
    /// has no device to push to.
    @MainActor
    func testForgettingTheHostDropsTheChannelOnTheEngine() async throws {
        let rig = try await pushRig(throughActiveHost: true)
        try await rig.connect()
        try await rig.waitForRegisters(1)

        await rig.activeHost?.forget()

        let methods = rig.sentRPCMethods()
        XCTAssertEqual(methods.filter { $0 == RPCMethods.DeviceUnpair.name }.count, 1, "\(methods)")
        XCTAssertFalse(methods.contains(RPCMethods.DeviceUnregisterPush.name), "\(methods)")
        XCTAssertFalse(rig.connection.isConnected)
        XCTAssertEqual(rig.connection.status, .disconnected)
        let output = try await rig.engine.runCLI(["alerts", "test"], allowFailure: true)
        XCTAssertTrue(output.contains("no device is registered"), output)
    }

    /// With notifications not allowed the connection unregisters instead; without an APNs token
    /// (a build without push) nothing is sent; an engine without the relay gets nothing either.
    @MainActor
    func testNoPermissionNoTokenOrNoRelayRegistersNothing() async throws {
        let sim = try PushRelaySimulation.start(for: self)
        let engine = try await startTCPEngine(harness: try pushHarness())

        let denied = try await pushRig(engine: engine, sim: sim, name: "Sin permiso", allowed: false)
        try await denied.connect()
        try await waitUntil(15, "the channel unregistered") {
            denied.rpcs.calls(RPCMethods.DeviceUnregisterPush.name).contains { if case .result = $0.outcome { true } else { false } }
        }
        XCTAssertEqual(denied.rpcs.calls(RPCMethods.DeviceUnregisterPush.name).first?.params["provider"], .string("apns"))
        XCTAssertEqual(denied.rpcs.count(RPCMethods.DeviceRegisterPush.name), 0)

        let tokenless = try await pushRig(engine: engine, sim: sim, name: "Sin token", token: nil)
        try await tokenless.connect()
        await tokenless.registrar.settle()
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(tokenless.rpcs.count(RPCMethods.DeviceRegisterPush.name), 0)

        // The oracle's plain engine: a test build with no relay stamped in announces no push_relay.
        let plain = try await startTCPEngine()
        let bare = try await pushRig(engine: plain, sim: sim, name: "Sin relé")
        try await bare.connect()
        XCTAssertFalse(bare.connection.info?.capabilities.contains(.pushRelay) ?? true)
        await bare.registrar.settle()
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(bare.rpcs.count(RPCMethods.DeviceRegisterPush.name), 0)
        XCTAssertEqual(bare.rpcs.count(RPCMethods.DeviceUnregisterPush.name), 0)
    }

    // MARK: Rig

    /// The harness configuration of these tests: the `koecode-push` test build (a `koecode_testapp`
    /// build, so the fixture identity can be imported as everywhere in this class).
    func pushHarness() throws -> EngineHarness.Configuration {
        var environment = ProcessInfo.processInfo.environment
        guard let binary = PushRelaySimulation.setting("KOE_PUSH_ENGINE_BIN") else {
            throw IOSClientSetupError("no KOE_PUSH_ENGINE_BIN: run under the iOS oracle")
        }
        environment["KOE_ENGINE_BIN"] = binary
        environment["KOE_ENGINE_TESTAPP"] = "1"
        return EngineHarness.Configuration(environment: environment)
    }

    /// An engine with the simulated relay, a paired phone and its `HostConnection` with a registrar
    /// that has an APNs token and may notify (not connected yet).
    @MainActor
    func pushRig(throughActiveHost: Bool = false) async throws -> IOSPushRig {
        let sim = try PushRelaySimulation.start(for: self)
        let engine = try await startTCPEngine(harness: try pushHarness())
        return try await pushRig(engine: engine, sim: sim, name: "Test iPhone", throughActiveHost: throughActiveHost)
    }

    @MainActor
    func pushRig(engine: EngineHarness, sim: PushRelaySimulation, name: String, allowed: Bool = true,
                 token: Data? = IOSPushRig.token, throughActiveHost: Bool = false) async throws -> IOSPushRig {
        let paired = try await pairTestClient(engine, name: name)
        let hostID = UUID()
        let log = IOSTransportLog()
        let keys = InMemoryPushKeyStore()
        let settings = PushRegistrar.Settings(allowed: allowed)
        let registrar = PushRegistrar(keys: keys, environment: .development, settings: { settings },
                                      relayRegister: { ask in try await sim.permits(for: ask) })
        let fingerprint = try XCTUnwrap(PairingLink.spkiFingerprint(ofCertificateDER: paired.engineCertificate))
        await registrar.account(PushRegistrar.Account(proof: "simulated", engines: [hostID: fingerprint]))
        if let token { await registrar.tokenArrived(token) }
        var configuration = HostConnection.Configuration(primary: try endpoint(engine), identity: paired.device,
                                                         trust: .pinned(paired.engineCertificate),
                                                         client: Self.phoneInfo(name: name))
        configuration.push = HostPushRegistration(registrar: registrar, hostID: hostID)
        configuration.wrapTransport = { inner in
            let transport = RecordingTransport(inner)
            log.append(transport)
            return transport
        }
        let appState = AppState()
        let connection: HostConnection
        var activeHost: HostConnections?
        if throughActiveHost {
            let active = HostConnections(appState: appState)
            connection = active.switchTo(configuration, connect: false)
            activeHost = active
        } else {
            connection = HostConnection(configuration: configuration, appState: appState)
        }
        addTeardownBlock { await connection.stop() }
        let rig = IOSPushRig(engine: engine, sim: sim, connection: connection, activeHost: activeHost,
                             registrar: registrar, keys: keys, hostID: hostID, log: log)
        await connection.client.setRPCObserver(rig.rpcs.observer)
        return rig
    }
}

/// The phone's side of a push scenario.
@MainActor
final class IOSPushRig {
    let engine: EngineHarness
    let sim: PushRelaySimulation
    let connection: HostConnection
    let activeHost: HostConnections?
    let registrar: PushRegistrar
    let keys: InMemoryPushKeyStore
    let hostID: UUID
    let log: IOSTransportLog
    /// Every rpc the phone sent.
    let rpcs = SessionRPCLog()

    /// The made-up APNs device token of the tests, and its hex as the registrar sends it.
    nonisolated static let token = Data((0..<32).map { UInt8($0 * 7 & 0xff) })
    nonisolated static var tokenHex: String { token.map { String(format: "%02x", $0) }.joined() }

    init(engine: EngineHarness, sim: PushRelaySimulation, connection: HostConnection, activeHost: HostConnections?,
         registrar: PushRegistrar, keys: InMemoryPushKeyStore, hostID: UUID, log: IOSTransportLog) {
        self.engine = engine
        self.sim = sim
        self.connection = connection
        self.activeHost = activeHost
        self.registrar = registrar
        self.keys = keys
        self.hostID = hostID
        self.log = log
    }

    func connect() async throws {
        let state = await connection.connect()
        guard state.isConnected else { throw IOSClientSetupError("not connected: \(state)\n\(engine.logSinceStart())") }
    }

    /// Waits for `count` `device.register_push` calls the engine took.
    func waitForRegisters(_ count: Int) async throws {
        try await waitUntil(20, "\(count) device.register_push that the engine took") {
            self.rpcs.calls(RPCMethods.DeviceRegisterPush.name).filter { record in
                if case .result = record.outcome { return true }
                return false
            }.count >= count
        }
    }

    private var frames: [KoeWire.Message] {
        log.sent.compactMap { message in
            guard case .binary(let data) = message, let frame = try? Frame.decode(data) else { return nil }
            return frame.message
        }
    }

    /// The `hello` of each connection, in order.
    func hellos() -> [Hello] {
        frames.compactMap { if case .hello(let hello) = $0 { hello } else { nil } }
    }

    /// Every `rpc_result` the phone sent: its answers to the engine's device rpcs.
    func results() -> [RPCResult] {
        frames.compactMap { if case .rpcResult(let result) = $0 { result } else { nil } }
    }

    /// The methods of the phone's own `rpc` frames, in the order they went out.
    func sentRPCMethods() -> [String] {
        frames.compactMap { if case .rpc(let rpc) = $0 { rpc.method } else { nil } }
    }
}

/// The engine repo's simulated push relay (tools/pushrelaysim -any, built by the oracle) on the
/// 127.0.0.1 port stamped into `koecode-push`, for one test. The teardown stops it.
final class PushRelaySimulation: @unchecked Sendable {
    let port: Int
    private let process: Process
    private let folder: URL

    /// `KOE_<NAME>`, from the oracle (`TEST_RUNNER_<NAME>`).
    static func setting(_ name: String) -> String? {
        let env = ProcessInfo.processInfo.environment
        let value = env[name] ?? env["TEST_RUNNER_" + name]
        return (value?.isEmpty ?? true) ? nil : value
    }

    static func start(for testCase: XCTestCase) throws -> PushRelaySimulation {
        guard let binary = setting("KOE_PUSHRELAYSIM_BIN"), let portText = setting("KOE_PUSHRELAYSIM_PORT"),
              let port = Int(portText) else {
            throw IOSClientSetupError("no KOE_PUSHRELAYSIM_BIN/KOE_PUSHRELAYSIM_PORT: run under the iOS oracle")
        }
        let sim = try PushRelaySimulation(binary: URL(fileURLWithPath: binary), port: port)
        testCase.addTeardownBlock { sim.stop() }
        return sim
    }

    private init(binary: URL, port: Int) throws {
        self.port = port
        var template = Array("/tmp/koepr-XXXXXX".utf8CString)
        guard let made = mkdtemp(&template) else { throw IOSClientSetupError("mkdtemp failed") }
        folder = URL(fileURLWithPath: String(cString: made), isDirectory: true)
        let secrets = folder.appendingPathComponent("push.json")
        let logURL = folder.appendingPathComponent("pushrelaysim.log")
        FileManager.default.createFile(atPath: logURL.path, contents: nil)
        let logHandle = try FileHandle(forWritingTo: logURL)
        process = Process()
        process.executableURL = binary
        process.arguments = ["-addr", "127.0.0.1:\(port)", "-secrets", secrets.path, "-any"]
        process.environment = ["PATH": "/usr/bin:/bin", "HOME": folder.path, "TMPDIR": folder.path + "/"]
        process.standardOutput = logHandle
        process.standardError = logHandle
        try process.run()
        let deadline = Date().addingTimeInterval(10)
        while !(try String(contentsOf: logURL, encoding: .utf8)).contains("serving on http://127.0.0.1:\(port)") {
            guard process.isRunning, Date() < deadline else {
                let log = (try? String(contentsOf: logURL, encoding: .utf8)) ?? ""
                if process.isRunning { process.terminate() }
                try? FileManager.default.removeItem(at: folder)
                throw IOSClientSetupError("pushrelaysim did not listen on 127.0.0.1:\(port): \(log)")
            }
            Thread.sleep(forTimeInterval: 0.02)
        }
    }

    /// What KoeCode's relay answers a phone with Pro: each engine's permit, from `/_sim/permit`, valid
    /// for a day.
    func permits(for ask: PushRegistrar.RelayAsk) async throws -> [String: ProServiceClient.RelayPermit] {
        let url = try XCTUnwrap(URL(string: "http://127.0.0.1:\(port)/_sim/permit"))
        let expiresAt = Int64(Date().timeIntervalSince1970) + 86_400
        var permits: [String: ProServiceClient.RelayPermit] = [:]
        for engine in ask.engines {
            var request = URLRequest(url: url)
            request.httpMethod = "POST"
            request.httpBody = try JSONSerialization.data(withJSONObject: [
                "engine": engine, "platform": "apns", "environment": ask.environment, "token": ask.token,
            ])
            let (data, _) = try await URLSession(configuration: .ephemeral).data(for: request)
            let object = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
            permits[engine] = ProServiceClient.RelayPermit(
                permit: try XCTUnwrap(object["relay_permit"] as? String, "pushrelaysim gave no permit"),
                expiresAt: expiresAt)
        }
        return permits
    }

    /// The pushes the simulation delivered, in order (`/_sim/pushes`).
    func pushes() async throws -> [[String: Any]] {
        let url = try XCTUnwrap(URL(string: "http://127.0.0.1:\(port)/_sim/pushes"))
        let (data, _) = try await URLSession(configuration: .ephemeral).data(from: url)
        return (try JSONSerialization.jsonObject(with: data) as? [[String: Any]]) ?? []
    }

    func stop() {
        if process.isRunning {
            process.terminate()
            process.waitUntilExit()
        }
        try? FileManager.default.removeItem(at: folder)
    }
}

extension EngineHarness {
    /// `koecode <arguments>` on the engine's Unix socket, as `cli` (the engine binary is not the test
    /// host): its standard output and error. A non-zero exit throws unless `allowFailure`.
    func runCLI(_ arguments: [String], allowFailure: Bool = false) async throws -> String {
        let process = Process()
        process.executableURL = binary
        process.arguments = arguments + ["--data-dir", dataDir.path, "--socket", socketPath]
        process.environment = environment
        let output = Pipe()
        process.standardInput = FileHandle.nullDevice
        process.standardOutput = output
        process.standardError = output
        try process.run()
        let text = await Task.detached {
            String(decoding: output.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
        }.value
        process.waitUntilExit()
        guard allowFailure || process.terminationStatus == 0 else {
            throw IOSClientSetupError("koecode \(arguments.joined(separator: " ")) failed (\(process.terminationStatus)): \(text)\n"
                                      + logSinceStart())
        }
        return text
    }
}
