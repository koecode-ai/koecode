// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Mac's side of pairing devices with the engine: Ajustes → Dispositivos and the sidebar's
/// indicator on `.engine`, over their model (`EngineDevicesModel`), against the harness's
/// engine of `pairingRig()` with two test clients (`koecode client pair`) paired with it.
/// Whether a client still may connect is checked with `koecode client info`, and a connected
/// device is a `koecode client attach --watch` left open with its configuration. Nothing here
/// builds `CertificateService`.
@MainActor
extension CutOverScenarios {
    /// The list has both devices with the `name`, `paired_at` and `connected` of
    /// `device.list`, and asks the engine nothing else.
    func testMacSheet_devicesListFromTheEngine() async throws {
        let rig = try await pairingRig()
        try await rig.pairDevices(["phone A", "phone B"])
        let listed = try await rig.devices()
        let model = rig.devicesModel()
        rig.rpcs.reset()

        model.begin()
        try await waitUntil(5, "the list") { model.load == .loaded }

        XCTAssertEqual(model.devices.map(\.name).sorted(), ["phone A", "phone B"])
        XCTAssertEqual(model.devices, listed.map(EngineDevice.init))
        for device in model.devices {
            let engine = try XCTUnwrap(listed.first { $0.deviceID == device.id })
            XCTAssertEqual(device.pairedAt.timeIntervalSince1970 * 1000, Double(engine.pairedAt), accuracy: 1)
            XCTAssertFalse(device.connected)
        }
        XCTAssertTrue(model.isPaired)
        XCTAssertEqual(Set(rig.rpcs.all.map(\.method)), [RPCMethods.DeviceList.name], "only device.list")
        model.end()
    }

    /// Unpairing one sends exactly one `device.revoke` with its `device_id`; the list
    /// reloads without it, and its client can no longer connect while the other one can.
    func testMacSheet_devicesRevokeOne() async throws {
        let rig = try await pairingRig()
        try await rig.pairDevices(["phone A", "phone B"])
        let before = try await rig.info(as: "phone A")
        XCTAssertEqual(before.status, 0, before.output)
        let model = rig.devicesModel()
        await model.refresh()
        let revoked = try XCTUnwrap(model.devices.first { $0.name == "phone A" })
        rig.rpcs.reset()

        await model.revoke(revoked.id)

        let revokes = rig.rpcs.calls(RPCMethods.DeviceRevoke.name)
        XCTAssertEqual(revokes.count, 1, "exactly one device.revoke")
        XCTAssertEqual(revokes.first?.params["device_id"], .string(revoked.id))
        XCTAssertNil(model.failure)
        XCTAssertGreaterThanOrEqual(rig.rpcs.count(RPCMethods.DeviceList.name), 1, "the list was not reloaded")
        XCTAssertEqual(model.devices.map(\.name), ["phone B"])
        let gone = try await rig.info(as: "phone A")
        XCTAssertNotEqual(gone.status, 0, "the revoked device still connects: \(gone.output)")
        let kept = try await rig.info(as: "phone B")
        XCTAssertEqual(kept.status, 0, kept.output)
    }

    /// «Desvincular todos» sends one `device.revoke` per device and leaves
    /// `device.list` empty.
    func testMacSheet_devicesRevokeAll() async throws {
        let rig = try await pairingRig()
        try await rig.pairDevices(["phone A", "phone B"])
        let ids = Set(try await rig.devices().map(\.deviceID))
        let model = rig.devicesModel()
        await model.refresh()
        rig.rpcs.reset()

        let unpaired = await model.revokeAll()

        XCTAssertTrue(unpaired, "revokeAll reports that every device was unpaired")
        let revokes = rig.rpcs.calls(RPCMethods.DeviceRevoke.name)
        XCTAssertEqual(revokes.count, 2, "one device.revoke per device")
        XCTAssertEqual(Set(revokes.compactMap { record -> String? in
            if case .string(let id)? = record.params["device_id"] { return id }
            return nil
        }), ids)
        XCTAssertNil(model.failure)
        XCTAssertEqual(model.devices, [])
        XCTAssertFalse(model.isPaired)
        let left = try await rig.devices()
        XCTAssertEqual(left, [])
        for name in ["phone A", "phone B"] {
            let info = try await rig.info(as: name)
            XCTAssertNotEqual(info.status, 0, "\(name) still connects: \(info.output)")
        }
    }

    /// The indicator (and «Estado de conexión», which reads the same model)
    /// while it is shown: without devices «sin vincular», whose tap opens the sheet; with
    /// devices and none connected «desconectado»; with one `attach --watch` open «conectado»
    /// with its name, with two «conectados» with their number; each change within 5 s, and a
    /// device that pairs appears within 5 s too.
    func testMacSheet_devicesIndicatorFollowsTheEngine() async throws {
        let rig = try await pairingRig()
        let model = rig.devicesModel()
        model.begin()
        try await waitUntil(5, "the list") { model.load == .loaded }
        XCTAssertEqual(model.connectionState, .notPaired)
        XCTAssertTrue(model.indicatorOpensPairing, "without devices the tap does not open the sheet")

        try await rig.pairDevices(["phone A"])
        try await waitUntil(5, "the new device") { model.devices.map(\.name) == ["phone A"] }
        try await rig.pairDevices(["phone B"])
        try await waitUntil(5, "the second device") { model.devices.count == 2 }
        XCTAssertEqual(model.connectionState, .disconnected)
        XCTAssertFalse(model.indicatorOpensPairing)

        let watchA = try rig.watch(as: "phone A")
        try await waitUntil(5, "«conectado» with its name") { model.connectionState == .connected(name: "phone A") }
        let watchB = try rig.watch(as: "phone B")
        try await waitUntil(5, "«conectados» with their number") { model.connectionState == .connectedMultiple(count: 2) }
        XCTAssertEqual(model.connectedDevices.count, 2)

        watchA.terminate()
        watchA.waitUntilExit()
        try await waitUntil(5, "back to one") { model.connectionState == .connected(name: "phone B") }
        watchB.terminate()
        watchB.waitUntilExit()
        try await waitUntil(5, "«desconectado»") { model.connectionState == .disconnected }
        model.end()
    }

    /// `device.revoke` fails. `not_found` (another client revoked it first) shows
    /// the localized title and the engine's text, and the list reloads; with the engine not
    /// connected the list says so and shows no device.
    func testMacSheet_devicesRevokeFailing() async throws {
        let rig = try await pairingRig()
        try await rig.pairDevices(["phone A"])
        let model = rig.devicesModel()
        await model.refresh()
        let device = try XCTUnwrap(model.devices.first)
        _ = try await rig.client.call(RPCMethods.DeviceRevoke.self, .init(deviceID: device.id), timeout: .seconds(5))
        rig.rpcs.reset()

        await model.revoke(device.id)

        XCTAssertTrue(RPCRecordCheck.failed(rig.rpcs.calls(RPCMethods.DeviceRevoke.name).first, with: .notFound))
        let failure = try XCTUnwrap(model.failure, "no error shown")
        XCTAssertEqual(failure.title, L10n.engineDeviceRevokeFailedTitle)
        XCTAssertFalse((failure.message ?? "").isEmpty, "no text of the engine")
        XCTAssertEqual(rig.rpcs.count(RPCMethods.DeviceList.name), 1, "the list was not reloaded")
        XCTAssertEqual(model.devices, [])

        rig.engineAvailable = false
        await model.revoke(device.id)
        XCTAssertEqual(model.failure?.title, L10n.engineDeviceRevokeFailedTitle)
        XCTAssertEqual(model.load, .noConnection)
        XCTAssertEqual(model.devices, [])
        XCTAssertEqual(model.connectionState, .disconnected, "«sin vincular» without the engine's list")
    }
}

extension PairingRig {
    /// The devices model on the rig's engine (unavailable while `engineAvailable` is false).
    func devicesModel() -> EngineDevicesModel {
        EngineDevicesModel(engine: { [weak self] in
            guard let self, self.engineAvailable else { throw EngineRPCError.notConnected }
            return self.client
        })
    }

    /// Pairs one test client per name, each through a window the rig's client opens.
    func pairDevices(_ names: [String]) async throws {
        for name in names {
            let window = try await client.call(RPCMethods.PairingOpen.self, .init(), timeout: .seconds(5))
            let pairing = try await pair(pin: window.pin, name: name)
            XCTAssertEqual(pairing.status, 0, "pairing \(name): \(pairing.output)")
        }
    }

    /// `koecode client info` over TCP+mTLS with `device`'s configuration.
    func info(as device: String) async throws -> (status: Int32, output: String) {
        let port = try XCTUnwrap(harness.port, "the engine has no TCP port")
        return try await client(["info", "--engine", "127.0.0.1:\(port)"], configFor: device)
    }

    /// `koecode client attach --watch` with `device`'s configuration, left running: the
    /// device is connected until it is terminated (the test's teardown terminates it too).
    func watch(as device: String) throws -> Process {
        let port = try XCTUnwrap(harness.port, "the engine has no TCP port")
        let process = Process()
        process.executableURL = URL(fileURLWithPath: harness.binary.path)
        process.arguments = ["client", "attach", "--watch", "--engine", "127.0.0.1:\(port)",
                             "--config-dir", configDir(device).path, "--json"]
        process.environment = harness.environment
        let log = harness.root.appendingPathComponent("watch-\(configDir(device).lastPathComponent).log")
        FileManager.default.createFile(atPath: log.path, contents: nil)
        let out = try FileHandle(forWritingTo: log)
        process.standardOutput = out
        process.standardError = out
        process.standardInput = FileHandle.nullDevice
        try process.run()
        watchers.append(process)
        return process
    }
}
