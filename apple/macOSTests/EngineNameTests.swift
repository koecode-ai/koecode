// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The engine's name over the in-memory engine: read from `welcome`, followed live with
/// `engine.changed`, and changed with `engine.rename`. A blank name is refused before it goes; the engine's refusals are shown.
/// Its colour the same way: from `welcome`, followed with `engine.changed`, chosen with
/// `engine.set_color`. And the computer it runs on,
/// from `welcome` and followed with `engine.changed`.
@MainActor
final class EngineNameTests: XCTestCase {
    private var fake: FakeEngine!
    private var client: EngineClient!

    private func connect(refusal: RPCError? = nil,
                         color: EngineColor? = nil, machine: MachineKind? = nil) async {
        fake = FakeEngine()
        fake.welcome.engine.engineColor = color
        fake.welcome.engine.machine = machine
        fake.rpcResponder = { rpc in
            if rpc.method == RPCMethods.EngineSetColor.name,
               let params = try? rpc.params(RPCMethods.EngineSetColor.self) {
                let engine = EngineInfo(engineID: "engine-fake", engineName: "Fake", engineColor: params.color,
                                        kind: .macAppBundled, os: "darwin", arch: "arm64", engineVersion: "9.9.9-fake")
                return RPCResult(id: rpc.id, RPCMethods.EngineSetColor.self, result: EngineSetColorResult(engine: engine))
            }
            guard rpc.method == RPCMethods.EngineRename.name else { return RPCResult(id: rpc.id, result: [:]) }
            if let refusal { return RPCResult(id: rpc.id, error: refusal) }
            guard let params = try? rpc.params(RPCMethods.EngineRename.self) else { return nil }
            let engine = EngineInfo(engineID: "engine-fake", engineName: params.name ?? "Fake", kind: .macAppBundled,
                                    os: "darwin", arch: "arm64", engineVersion: "9.9.9-fake")
            return RPCResult(id: rpc.id, RPCMethods.EngineRename.self, result: EngineRenameResult(engine: engine))
        }
        client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        let client = client!
        addTeardownBlock { await client.disconnect() }
    }

    private func startName() async throws -> EngineName {
        let source = EngineName()
        let client = client!
        source.start(engine: { client })
        addTeardownBlock { @MainActor in source.stop() }
        try await waitUntil(2, "the engine's name") { source.name != nil }
        return source
    }

    private func renames() -> [EngineRenameParams] {
        fake.transports.flatMap(\.sentFrames).compactMap {
            guard case .rpc(let rpc) = $0.message, rpc.method == RPCMethods.EngineRename.name else { return nil }
            return try? rpc.params(RPCMethods.EngineRename.self)
        }
    }

    private static func info(_ name: String) -> EngineInfo {
        EngineInfo(engineID: "engine-fake", engineName: name, kind: .macAppBundled,
                   os: "darwin", arch: "arm64", engineVersion: "9.9.9-fake")
    }

    // MARK: Reading

    func testTheNameComesFromWelcome() async throws {
        await connect()
        let source = try await startName()
        XCTAssertEqual(source.name, "Fake")
    }

    func testARenameElsewhereShowsWithoutReconnecting() async throws {
        await connect()
        let source = try await startName()
        var seen: [String] = []
        source.onRenamed = { seen.append($0) }

        fake.current?.deliver(Frame(EngineChanged(engine: Self.info("Studio")).asMessage, seq: 1))
        try await waitUntil(2, "the event's name") { source.name == "Studio" }
        XCTAssertEqual(seen, ["Studio"])
        XCTAssertEqual(fake.transports.count, 1, "no reconnection")
    }

    // MARK: Renaming

    func testARenameSendsTheTrimmedNameAndShowsTheEnginesAnswer() async throws {
        await connect()
        let source = try await startName()
        var seen: [String] = []
        source.onRenamed = { seen.append($0) }

        let error = await source.rename("  Studio Mac \n")
        XCTAssertNil(error)
        XCTAssertEqual(renames(), [EngineRenameParams(name: "Studio Mac")])
        XCTAssertEqual(source.name, "Studio Mac")
        XCTAssertEqual(seen, ["Studio Mac"])
        XCTAssertNil(source.lastError)
    }

    func testABlankNameIsRefusedBeforeItGoes() async throws {
        await connect()
        let source = try await startName()
        let error = await source.rename("   ")
        XCTAssertEqual(error, L10n.engineNameBlank)
        XCTAssertEqual(source.lastError, L10n.engineNameBlank)
        XCTAssertTrue(renames().isEmpty)
        XCTAssertEqual(source.name, "Fake")
    }

    func testABlankNameGoesBackToTheDefaultWhereThatIsWhatItMeans() async throws {
        await connect()
        let source = try await startName()
        source.blankRestoresDefault = true
        let error = await source.rename("  ")
        XCTAssertNil(error)
        XCTAssertEqual(renames(), [EngineRenameParams(name: "")])
        XCTAssertNil(source.lastError)
    }

    func testTheSameNameSendsNothing() async throws {
        await connect()
        let source = try await startName()
        let error = await source.rename(" Fake ")
        XCTAssertNil(error)
        XCTAssertTrue(renames().isEmpty)
    }

    func testTheEnginesRefusalIsShownAndTheNameStays() async throws {
        await connect(refusal: RPCError(code: .invalidParams, message: "The engine's name must have 1 to 64 characters"))
        let source = try await startName()
        let error = await source.rename(String(repeating: "x", count: 80))
        XCTAssertEqual(error, "The engine's name must have 1 to 64 characters")
        XCTAssertEqual(source.lastError, error)
        XCTAssertEqual(source.name, "Fake")
        source.clearError()
        XCTAssertNil(source.lastError)
    }

    // MARK: Pure rules

    func testTheEditRules() {
        XCTAssertEqual(EngineNameEdit("", current: "Fake"), .blank)
        XCTAssertEqual(EngineNameEdit(" \t\n", current: "Fake"), .blank)
        XCTAssertEqual(EngineNameEdit("Fake", current: "Fake"), .unchanged)
        XCTAssertEqual(EngineNameEdit(" New ", current: "Fake"), .rename("New"))
        XCTAssertEqual(EngineNameEdit("New", current: nil), .rename("New"))
        XCTAssertEqual(EngineNameEdit(" ", current: "Fake", blankRestoresDefault: true), .restoreDefault)
    }

    func testTheStateFollowsOnlyRenames() {
        var state = EngineNameState(name: "Fake")
        XCTAssertEqual(state.apply(EngineEvent(seq: 1, message: .engineChanged(EngineChanged(engine: Self.info("Fake"))))),
                       .unchanged)
        XCTAssertEqual(state.apply(EngineEvent(seq: 2, message: .engineChanged(EngineChanged(engine: Self.info("B"))))),
                       .changed)
        XCTAssertEqual(state.name, "B")
    }

    // MARK: Colour

    func testTheColourComesFromWelcomeAndIsChosen() async throws {
        await connect(color: .teal)
        let source = try await startName()
        XCTAssertEqual(source.color, .teal)
        var told: [EngineColor] = []
        source.onColorChanged = { told.append($0) }
        let error = await source.setColor(.mint)
        XCTAssertNil(error)
        XCTAssertEqual(source.color, .mint)
        XCTAssertEqual(told, [.mint])
        await source.setColor(.mint)
        let sent = fake.transports.flatMap(\.sentFrames).compactMap { frame -> EngineSetColorParams? in
            guard case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.EngineSetColor.name else { return nil }
            return try? rpc.params(RPCMethods.EngineSetColor.self)
        }
        XCTAssertEqual(sent.map(\.color), [.mint], "the same colour again sends nothing")
    }

    func testTheStateFollowsAColourChangedElsewhere() {
        var state = EngineNameState(name: "Fake", color: .blue)
        var recoloured = Self.info("Fake")
        recoloured.engineColor = .brown
        XCTAssertEqual(state.apply(EngineEvent(seq: 1, message: .engineChanged(EngineChanged(engine: recoloured)))),
                       .changed)
        XCTAssertEqual(state.color, .brown)
        XCTAssertEqual(state.name, "Fake")
    }

    // MARK: Computer

    func testTheComputerComesFromWelcomeAndFollowsTheEngine() async throws {
        await connect(machine: .laptop)
        let source = try await startName()
        XCTAssertEqual(source.machine, .laptop)

        var state = EngineNameState(name: "Fake", machine: .laptop)
        var moved = Self.info("Fake")
        moved.machine = .desktop
        XCTAssertEqual(state.apply(EngineEvent(seq: 1, message: .engineChanged(EngineChanged(engine: moved)))),
                       .changed)
        XCTAssertEqual(state.machine, .desktop)
        XCTAssertEqual(state.name, "Fake")
    }

    func testAnEngineThatDoesNotSayItsComputerHasNone() async throws {
        await connect()
        let source = try await startName()
        XCTAssertNil(source.machine)
    }

    // MARK: The iPhone's list of paired engines

    func testTheRegistryTakesARenameWithoutTouchingTheRest() throws {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("engine-name-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let suiteName = "ai.koecode.macos.testhost.engine-name-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        defer {
            defaults.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: dir)
        }
        let registry = MacRegistry(
            certificateService: CertificateService(isolatedTrustedDevicesAt: dir.appendingPathComponent("pins.json")),
            pushRegistrar: nil, proState: .pro,
            storage: .isolated(storeURL: dir.appendingPathComponent("macs.json"), defaults: defaults))
        let id = UUID()
        registry.add(PairedMac(id: id, name: "Old", localHost: "10.0.0.2", remoteHost: nil, port: 9000,
                               deviceId: UUID(), addedAt: Date(), lastConnectedAt: nil))
        registry.recordEngineName("  New  ", for: id)
        XCTAssertEqual(registry.macs.first?.name, "New")
        registry.recordEngineName("   ", for: id)
        XCTAssertEqual(registry.macs.first?.name, "New")
    }
}
