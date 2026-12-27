// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CoreImage
import CryptoKit
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Mac's side of pairing: «Vincular dispositivo» on `.engine`, over its model
/// (`EnginePairingModel`), against a child engine of the harness that listens TLS on
/// `127.0.0.1:<free port>` with an identity of its own. «The test client» is the engine's own
/// `koecode client pair`, with its configuration, `HOME` and `TMPDIR` inside the harness's
/// folder. Nothing here builds `CertificateService`, nor
/// reads the `com.koecode.identity` keychain item, `trusted_devices.json` or the app's defaults.
@MainActor
extension CutOverScenarios {
    // MARK: The PIN of the engine's window

    /// Opening the sheet sends exactly one `pairing.open`; the sheet shows its 6-digit
    /// PIN and the time left until `expires_at`. Nothing but the engine is asked.
    func testMacSheet_pinShownFromPairingOpen() async throws {
        let rig = try await pairingRig()

        rig.model.begin()
        let window = try await rig.waitForWindow()

        let opens = rig.openRequests
        XCTAssertEqual(opens.count, 1, "exactly one pairing.open")
        let opened = try XCTUnwrap(PairingRig.window(of: opens.first), "pairing.open failed")
        XCTAssertEqual(window, opened, "the sheet shows the window pairing.open gave")
        XCTAssertEqual(window.pin.count, 6)
        XCTAssertTrue(window.pin.allSatisfy(\.isASCIIDigit), window.pin)
        let remaining = try XCTUnwrap(rig.model.remaining())
        XCTAssertGreaterThan(remaining, 60)
        XCTAssertLessThanOrEqual(remaining, window.expiresAt.timeIntervalSinceNow + 1)
        XCTAssertFalse(EnginePairingSheetView.format(remaining).isEmpty)
        // Only the engine: the baseline of devices and the window, nothing else.
        XCTAssertEqual(Set(rig.rpcs.all.map(\.method)), [RPCMethods.DeviceList.name, RPCMethods.PairingOpen.name])
        XCTAssertEqual(rig.rpcs.count(RPCMethods.PairingClose.name), 0)
        rig.model.end()
    }

    /// The test client pairs with the sheet's PIN: it exits 0, the sheet turns
    /// «paired» within 3 s (and so closes) and `device.list` has the client's name. A window
    /// the device used is not closed again.
    func testMacSheet_pinPairsAndClosesTheSheet() async throws {
        let rig = try await pairingRig()
        rig.model.begin()
        let window = try await rig.waitForWindow()

        let pairing = try await rig.pair(pin: window.pin, name: "iPhone")
        XCTAssertEqual(pairing.status, 0, pairing.output)
        let finished = Date()
        try await waitUntil(3, "the sheet sees the pairing") { rig.model.isPaired }
        XCTAssertLessThan(Date().timeIntervalSince(finished), 3)
        XCTAssertEqual(rig.model.phase, .paired(deviceName: "iPhone"))

        let names = try await rig.devices().map(\.name)
        XCTAssertTrue(names.contains("iPhone"), "\(names)")
        rig.model.end()
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.PairingClose.name), 0, "pairing.close after pairing")
        XCTAssertEqual(rig.openRequests.count, 1)
    }

    /// Closing the sheet without pairing sends exactly one `pairing.close`; the PIN no
    /// longer pairs and `device.list` does not change.
    func testMacSheet_pinClosingWithoutPairingClosesTheWindow() async throws {
        let rig = try await pairingRig()
        let before = try await rig.devices().map(\.deviceID)
        rig.model.begin()
        let window = try await rig.waitForWindow()

        rig.model.end()

        try await waitUntil(5, "pairing.close") { rig.rpcs.count(RPCMethods.PairingClose.name) >= 1 }
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.PairingClose.name), 1, "exactly one pairing.close")
        XCTAssertEqual(rig.model.phase, .idle)
        let late = try await rig.pair(pin: window.pin, name: "late")
        XCTAssertNotEqual(late.status, 0, "paired with the PIN of a closed window: \(late.output)")
        let after = try await rig.devices().map(\.deviceID)
        XCTAssertEqual(Set(after), Set(before))
    }

    /// Another client opened a window since (`koecode pair`): closing the sheet leaves that
    /// one open, and its PIN pairs.
    func testMacSheet_pinClosingLeavesAnotherClientsWindow() async throws {
        let rig = try await pairingRig()
        rig.model.begin()
        _ = try await rig.waitForWindow()
        let other = try await rig.client.call(RPCMethods.PairingOpen.self, .init(), timeout: .seconds(5))

        rig.model.end()

        try await waitUntil(5, "pairing.close") { rig.rpcs.count(RPCMethods.PairingClose.name) >= 1 }
        let pairing = try await rig.pair(pin: other.pin, name: "iPhone")
        XCTAssertEqual(pairing.status, 0, pairing.output)
    }

    /// «Nuevo código» sends another `pairing.open` and shows its PIN; the old PIN fails
    /// and the new one pairs (the engine replaces its window).
    func testMacSheet_pinNewCodeReplacesTheWindow() async throws {
        let rig = try await pairingRig()
        rig.model.begin()
        let first = try await rig.waitForWindow()
        XCTAssertTrue(rig.model.canRenew)

        rig.model.renew()

        try await waitUntil(10, "the second window") {
            rig.openRequests.count == 2 && rig.model.window != nil
        }
        let second = try XCTUnwrap(rig.model.window)
        let opened = try XCTUnwrap(PairingRig.window(of: rig.openRequests.last))
        XCTAssertEqual(second, opened, "the sheet shows the new window")
        XCTAssertNotEqual(second.pin, first.pin)

        let old = try await rig.pair(pin: first.pin, name: "old")
        XCTAssertNotEqual(old.status, 0, "paired with the replaced PIN: \(old.output)")
        XCTAssertFalse(rig.model.isPaired)
        let new = try await rig.pair(pin: second.pin, name: "new")
        XCTAssertEqual(new.status, 0, new.output)
        try await waitUntil(3, "the sheet sees the pairing") { rig.model.isPaired }
        XCTAssertEqual(rig.model.phase, .paired(deviceName: "new"))
        rig.model.end()
    }

    /// At `expires_at` without a device the sheet says the code expired, shows no PIN
    /// and offers «Nuevo código», without opening another window by itself.
    func testMacSheet_pinExpires() async throws {
        let rig = try await pairingRig()
        rig.model.begin()
        let window = try await rig.waitForWindow()

        rig.clock.offset = window.expiresAt.timeIntervalSinceNow + 1
        await rig.model.tick()

        XCTAssertEqual(rig.model.phase, .expired)
        XCTAssertNil(rig.model.window, "a PIN after expiring")
        XCTAssertNil(rig.model.remaining())
        XCTAssertTrue(rig.model.canRenew, "no «Nuevo código»")
        // The poll goes on (every second) without asking for a window.
        try await Task.sleep(for: .milliseconds(2500))
        XCTAssertEqual(rig.model.phase, .expired)
        XCTAssertEqual(rig.openRequests.count, 1, "a window opened by itself")

        rig.clock.offset = 0
        rig.model.renew()
        _ = try await rig.waitForWindow()
        XCTAssertEqual(rig.openRequests.count, 2)
        rig.model.end()
    }

    // MARK: The QR and the koecode://pair link

    /// The QR the sheet's model makes, read back with CoreImage's QR detector, is
    /// exactly the `link` of `pairing.open`, a `koecode://pair?` link.
    func testMacSheet_linkQRCodesTheLink() async throws {
        let rig = try await pairingRig()
        rig.model.begin()
        let window = try await rig.waitForWindow()

        let opened = try XCTUnwrap(PairingRig.window(of: rig.openRequests.first))
        let qr = try XCTUnwrap(rig.model.qrCode, "no QR with the window open")
        XCTAssertEqual(PairingRig.decodeQR(qr), [opened.link], "the QR is not the link of pairing.open")
        XCTAssertTrue(opened.link.hasPrefix("koecode://pair?"), opened.link)
        XCTAssertEqual(window.link, opened.link)
        rig.model.end()
        XCTAssertNil(rig.model.qrCode, "a QR without a sheet")
    }

    /// The test client pairs with the QR's link (its hosts replaced by 127.0.0.1, `p`,
    /// `fp`, `t` and `n` kept) and the sheet closes by itself within 3 s, as with the PIN.
    func testMacSheet_linkPairsAndClosesTheSheet() async throws {
        let rig = try await pairingRig()
        rig.model.begin()
        _ = try await rig.waitForWindow()
        let link = try XCTUnwrap(PairingRig.decodeQR(try XCTUnwrap(rig.model.qrCode)).first)
        XCTAssertEqual(PairingRig.query(link, "p"), rig.harness.port.map(String.init), "the link's port: \(link)")

        let pairing = try await rig.pair(link: PairingRig.loopback(link), name: "QR iPhone")
        XCTAssertEqual(pairing.status, 0, pairing.output)
        let finished = Date()
        try await waitUntil(3, "the sheet sees the pairing") { rig.model.isPaired }
        XCTAssertLessThan(Date().timeIntervalSince(finished), 3)
        XCTAssertEqual(rig.model.phase, .paired(deviceName: "QR iPhone"))
        let names = try await rig.devices().map(\.name)
        XCTAssertTrue(names.contains("QR iPhone"), "\(names)")
        rig.model.end()
    }

    /// «Copiar enlace» puts the window's `link` in the (injected) pasteboard; without a
    /// window there is nothing to copy.
    func testMacSheet_linkCopy() async throws {
        let rig = try await pairingRig()
        XCTAssertFalse(rig.model.copyLink(), "copied a link without a window")
        rig.model.begin()
        let window = try await rig.waitForWindow()

        XCTAssertTrue(rig.model.copyLink())

        XCTAssertEqual(rig.pasteboard, [window.link])
        rig.model.end()
    }

    /// After «Nuevo código» the QR codes the new window's link, and the old link's
    /// token no longer pairs while the new one does.
    func testMacSheet_linkNewCodeReplacesTheQR() async throws {
        let rig = try await pairingRig()
        rig.model.begin()
        let first = try await rig.waitForWindow()
        XCTAssertEqual(PairingRig.decodeQR(try XCTUnwrap(rig.model.qrCode)), [first.link])

        rig.model.renew()

        try await waitUntil(10, "the second window") {
            rig.openRequests.count == 2 && rig.model.window != nil
        }
        let second = try XCTUnwrap(rig.model.window)
        let opened = try XCTUnwrap(PairingRig.window(of: rig.openRequests.last))
        XCTAssertEqual(second.link, opened.link)
        XCTAssertNotEqual(second.link, first.link)
        XCTAssertNotEqual(PairingRig.query(second.link, "t"), PairingRig.query(first.link, "t"))
        XCTAssertEqual(PairingRig.decodeQR(try XCTUnwrap(rig.model.qrCode)), [second.link], "the QR is still the old link")
        XCTAssertTrue(rig.model.copyLink())
        XCTAssertEqual(rig.pasteboard.last, second.link)

        let old = try await rig.pair(link: PairingRig.loopback(first.link), name: "old link")
        XCTAssertNotEqual(old.status, 0, "paired with the replaced link's token: \(old.output)")
        XCTAssertFalse(rig.model.isPaired)
        let new = try await rig.pair(link: PairingRig.loopback(second.link), name: "new link")
        XCTAssertEqual(new.status, 0, new.output)
        try await waitUntil(3, "the sheet sees the pairing") { rig.model.isPaired }
        XCTAssertEqual(rig.model.phase, .paired(deviceName: "new link"))
        rig.model.end()
    }

    // MARK: Edge cases

    /// With the engine not connected the sheet says so and shows no PIN; once it connects the
    /// open sheet asks for the window by itself.
    func testMacSheet_pinWithoutEngineConnection() async throws {
        let rig = try await pairingRig(engineAvailable: false)

        rig.model.begin()

        try await waitUntil(5, "«Sin conexión con el motor»") { rig.model.phase == .noConnection }
        XCTAssertNil(rig.model.window)
        XCTAssertFalse(rig.model.canRenew)
        XCTAssertEqual(rig.rpcs.all.count, 0, "an rpc without a connection")

        rig.engineAvailable = true
        _ = try await rig.waitForWindow(5)
        XCTAssertEqual(rig.openRequests.count, 1)
        rig.model.end()
    }

    /// `pairing.open` failing (`unavailable`: an engine with no TCP listener nor remote access)
    /// shows the localized title and the engine's text, no PIN, and «Reintentar» asks again.
    func testMacSheet_pinOpenFailing() async throws {
        let rig = try await pairingRig(listenTCP: false)

        rig.model.begin()

        try await waitUntil(10, "the failure") { rig.model.failure != nil }
        let failure = try XCTUnwrap(rig.model.failure)
        XCTAssertEqual(failure.title, L10n.enginePairingFailedTitle)
        XCTAssertFalse((failure.message ?? "").isEmpty, "no text of the engine")
        XCTAssertTrue(RPCRecordCheck.failed(rig.openRequests.first, with: .unavailable))
        XCTAssertNil(rig.model.window)
        XCTAssertTrue(rig.model.canRenew, "no «Reintentar»")

        rig.model.renew()
        try await waitUntil(10, "the second pairing.open") { rig.openRequests.count == 2 }
        try await waitUntil(10, "the failure again") { rig.model.failure != nil }
        rig.model.end()
        try await Task.sleep(for: .milliseconds(200))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.PairingClose.name), 0, "pairing.close of no window")
    }

    /// Two sheets at once (the sidebar's and the settings') show the engine's one window: one
    /// `pairing.open`, and its `pairing.close` only when the last one goes.
    func testMacSheet_pinTwoSheetsShowOneWindow() async throws {
        let rig = try await pairingRig()

        rig.model.begin()
        rig.model.begin()
        _ = try await rig.waitForWindow()
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(rig.openRequests.count, 1, "one window for two sheets")

        rig.model.end()
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.PairingClose.name), 0, "closed with a sheet still open")
        XCTAssertNotNil(rig.model.window)

        rig.model.end()
        try await waitUntil(5, "pairing.close") { rig.rpcs.count(RPCMethods.PairingClose.name) == 1 }
    }

    /// A sheet closed and opened again before the engine answered the first `pairing.open`
    /// shows a window that pairs, and the closed sheet's does not close it.
    func testMacSheet_pinReopenedWhileOpening() async throws {
        let rig = try await pairingRig()

        rig.model.begin()
        rig.model.end()
        rig.model.begin()

        let window = try await rig.waitForWindow()
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(rig.rpcs.count(RPCMethods.PairingClose.name), 0, "the reopened sheet's window was closed")
        let opened = try XCTUnwrap(PairingRig.window(of: rig.openRequests.last))
        XCTAssertEqual(window, opened, "the sheet shows the engine's last window")
        let pairing = try await rig.pair(pin: window.pin, name: "reopened")
        XCTAssertEqual(pairing.status, 0, pairing.output)
        try await waitUntil(3, "the sheet sees the pairing") { rig.model.isPaired }
        rig.model.end()
    }

    // MARK: Rig

    /// A child engine listening TLS on 127.0.0.1 (never 8765) with its own identity, the app's
    /// side on a `mac_app` client whose rpcs are recorded, and the sheet's model on it. The
    /// mode is `.engine` for the test, through the app-wide mode switch, and `.app` again after.
    /// Without `listenTCP` the engine has no way a device could reach it, neither its TCP port
    /// nor remote access, so `pairing.open` fails (`unavailable`): with remote access on, the
    /// tunnel alone would open a window, without a PIN.
    func pairingRig(listenTCP: Bool = true, engineAvailable: Bool = true) async throws -> PairingRig {
        var options = EngineHarness.Options()
        options.listenTCP = listenTCP
        options.remoteAccess = listenTCP
        options.waitForTCP = false
        let harness = try startEngine(options)
        let rpcs = SessionRPCLog()
        let client = cutOverClient(on: harness, name: "sheet")
        await client.setRPCObserver(rpcs.observer)
        let connected = await client.connect()
        guard connected.isConnected else {
            throw TimedOut(what: "connecting to the engine: \(connected)\n\(harness.logSinceStart())")
        }
        if listenTCP { try await ensureTCPListening(harness, importingWith: client) }
        // The client fetches settings asynchronously on connect. Finish the rig's
        // startup calls before measuring every RPC made while the sheet is open.
        try await waitUntil(10, "initial connection settings") {
            rpcs.count(RPCMethods.RemoteStatus.name) > 0 && rpcs.count(RPCMethods.LocalNetworkStatus.name) > 0
        }
        rpcs.reset()

        let rig = PairingRig(harness: harness, client: client, rpcs: rpcs, engineAvailable: engineAvailable)
        addTeardownBlock { @MainActor in
            rig.model.end()
            for watcher in rig.watchers where watcher.isRunning {
                watcher.terminate()
                watcher.waitUntilExit()
            }
        }
        return rig
    }

    /// Waits for the engine's TCP port; an engine that opens it only with the app's identity
    /// gets a throwaway one with `identity.import` first (a `koecode_testapp`
    /// engine accepts it from the test host as `mac_app`).
    private func ensureTCPListening(_ harness: EngineHarness, importingWith client: EngineClient) async throws {
        let port = try XCTUnwrap(harness.port, "the engine has no TCP port")
        if await PairingRig.waitForPort(port, seconds: 1.5) { return }
        let fixture = try IOSTestIdentity.make(commonName: "Fixture Mac", in: harness.root)
        _ = try await client.call(RPCMethods.IdentityImport.self,
                                  .init(privateKey: fixture.privateKey.x963Representation,
                                        certificate: fixture.certificateDER),
                                  timeout: .seconds(10))
        guard await PairingRig.waitForPort(port, seconds: 10) else {
            throw TimedOut(what: "127.0.0.1:\(port) after identity.import\n\(harness.logSinceStart())")
        }
    }
}

/// The clock of the sheet's model in a test: the real one plus `offset`.
@MainActor
final class PairingTestClock {
    var offset: TimeInterval = 0
    func now() -> Date { Date().addingTimeInterval(offset) }
}

/// The engine, the app's side and the sheet's model of one pairing scenario.
@MainActor
final class PairingRig {
    let harness: EngineHarness
    let client: EngineClient
    let rpcs: SessionRPCLog

    /// A relay refresh reads the existing window without opening a new one.
    var openRequests: [EngineRPCRecord] {
        rpcs.calls(RPCMethods.PairingOpen.name).filter { $0.params["refresh_link"] == nil }
    }
    let clock = PairingTestClock()
    /// While false the model's engine is «not connected» (`EngineRPCError.notConnected`).
    var engineAvailable: Bool
    /// What «Copiar enlace» copied, instead of the Mac's pasteboard.
    var pasteboard: [String] = []
    /// The `koecode client attach --watch` processes of the test, terminated at its end.
    var watchers: [Process] = []
    private(set) var model: EnginePairingModel!

    init(harness: EngineHarness, client: EngineClient, rpcs: SessionRPCLog, engineAvailable: Bool) {
        self.harness = harness
        self.client = client
        self.rpcs = rpcs
        self.engineAvailable = engineAvailable
        let clock = clock
        model = EnginePairingModel(engine: { [weak self] in
            guard let self, self.engineAvailable else { throw EngineRPCError.notConnected }
            return self.client
        }, now: { clock.now() }, copyToPasteboard: { [weak self] in self?.pasteboard.append($0) })
    }

    func waitForWindow(_ seconds: Double = 10) async throws -> EnginePairingWindow {
        try await waitUntil(seconds, "the sheet's window") { self.model.window != nil }
        return try XCTUnwrap(model.window)
    }

    func devices() async throws -> [PairedDevice] {
        try await client.call(RPCMethods.DeviceList.self, .init(), timeout: .seconds(5)).devices
    }

    /// The window of a `pairing.open` record, when it succeeded.
    static func window(of record: EngineRPCRecord?) -> EnginePairingWindow? {
        guard case .result(let map)? = record?.outcome,
              let result = try? PairingOpenResult(value: .map(map)) else { return nil }
        return EnginePairingWindow(result)
    }

    // MARK: The test client

    /// `koecode client pair --host 127.0.0.1:<port> --pin <pin>` as a device named `name`,
    /// with a configuration folder of its own inside the harness's (HOME and TMPDIR too).
    func pair(pin: String, name: String) async throws -> (status: Int32, output: String) {
        let port = try XCTUnwrap(harness.port, "the engine has no TCP port")
        return try await client(["pair", "--host", "127.0.0.1:\(port)", "--pin", pin, "--device-name", name],
                                configFor: name)
    }

    /// `koecode client pair <link>` as a device named `name`.
    func pair(link: String, name: String) async throws -> (status: Int32, output: String) {
        try await client(["pair", link, "--device-name", name], configFor: name)
    }

    /// The texts of the QR codes CoreImage's detector finds in `image`.
    static func decodeQR(_ image: CGImage) -> [String] {
        let detector = CIDetector(ofType: CIDetectorTypeQRCode, context: nil,
                                  options: [CIDetectorAccuracy: CIDetectorAccuracyHigh])
        return (detector?.features(in: CIImage(cgImage: image)) ?? [])
            .compactMap { ($0 as? CIQRCodeFeature)?.messageString }
    }

    /// `link` with its hosts (`h`) replaced by 127.0.0.1, the only address the harness's
    /// engine listens on; the rest of the link is kept as the engine wrote it.
    static func loopback(_ link: String) -> String {
        guard let mark = link.firstIndex(of: "?") else { return link }
        let items = link[link.index(after: mark)...].split(separator: "&", omittingEmptySubsequences: false)
            .map { $0.hasPrefix("h=") ? "h=127.0.0.1" : String($0) }
        return String(link[...mark]) + items.joined(separator: "&")
    }

    /// The value of `name` in the link's query.
    static func query(_ link: String, _ name: String) -> String? {
        URLComponents(string: link)?.queryItems?.first { $0.name == name }?.value
    }

    /// `koecode client <args> --config-dir <the device's> --json`.
    func client(_ args: [String], configFor device: String) async throws -> (status: Int32, output: String) {
        let config = configDir(device)
        try FileManager.default.createDirectory(at: config, withIntermediateDirectories: true)
        let binary = harness.binary.path
        let environment = harness.environment
        let arguments = ["client"] + args + ["--config-dir", config.path, "--json", "--timeout", "20s"]
        return try await Task.detached {
            try Self.run(binary, arguments, environment: environment)
        }.value
    }

    func configDir(_ device: String) -> URL {
        let safe = device.map { $0.isLetter || $0.isNumber ? $0 : "-" }
        return harness.root.appendingPathComponent("client-" + String(safe), isDirectory: true)
    }

    nonisolated static func run(_ executable: String, _ args: [String], environment: [String: String],
                                timeout: TimeInterval = 30) throws -> (status: Int32, output: String) {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: executable)
        process.arguments = args
        process.environment = environment
        let out = Pipe()
        process.standardOutput = out
        process.standardError = out
        process.standardInput = FileHandle.nullDevice
        try process.run()
        let data = out.fileHandleForReading.readDataToEndOfFile()
        let deadline = Date().addingTimeInterval(timeout)
        while process.isRunning && Date() < deadline { usleep(10_000) }
        if process.isRunning {
            process.terminate()
            throw TimedOut(what: "\(executable) \(args.joined(separator: " "))")
        }
        return (process.terminationStatus, String(decoding: data, as: UTF8.self))
    }

    nonisolated static func waitForPort(_ port: Int, seconds: TimeInterval) async -> Bool {
        let deadline = Date().addingTimeInterval(seconds)
        while Date() < deadline {
            if EngineHarness.connects(loopbackPort: port) { return true }
            try? await Task.sleep(for: .milliseconds(20))
        }
        return EngineHarness.connects(loopbackPort: port)
    }
}

enum RPCRecordCheck {
    static func failed(_ record: EngineRPCRecord?, with code: RPCErrorCode) -> Bool {
        guard let record else { return false }
        return SessionRPCLog.failed(record, with: code)
    }
}

extension EnginePairingModel {
    var isPaired: Bool {
        if case .paired = phase { return true }
        return false
    }

    var failure: EnginePairingFailure? {
        if case .failed(let failure) = phase { return failure }
        return nil
    }
}

private extension Character {
    var isASCIIDigit: Bool { isASCII && isNumber }
}
