// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// The pins and the identity of the pairings: what cannot be read is never taken for missing, and
/// what cannot be written is an error.
@MainActor
final class PairingStorageTests: XCTestCase {
    private var folder: URL!
    private var file: URL { folder.appendingPathComponent("trusted.json") }

    override func setUp() async throws {
        folder = FileManager.default.temporaryDirectory.appendingPathComponent("pins-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
    }

    override func tearDown() async throws {
        try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        try FileManager.default.removeItem(at: folder)
    }

    private func certificate(_ name: String) throws -> Data {
        try IOSTestIdentity.make(commonName: name, in: folder).certificateDER
    }

    func testAPinThatCannotBeWrittenIsAnErrorAndIsNotInForce() throws {
        let pins = CertificateService(isolatedTrustedDevicesAt: folder.appendingPathComponent("missing/trusted.json"))
        XCTAssertThrowsError(try pins.addTrustedDevice(id: UUID(), name: "Mac", certificateDER: certificate("Mac")))
        XCTAssertTrue(pins.trustedDevices.isEmpty)
    }

    func testADamagedFileIsKeptBesideTheNewOne() throws {
        let damaged = Data("[{broken".utf8)
        try damaged.write(to: file)
        let pins = CertificateService(isolatedTrustedDevicesAt: file)
        try pins.addTrustedDevice(id: UUID(), name: "Mac", certificateDER: certificate("Mac"))
        XCTAssertEqual(CertificateService(isolatedTrustedDevicesAt: file).trustedDevices.count, 1)
        let copies = try FileManager.default.contentsOfDirectory(at: folder, includingPropertiesForKeys: nil)
            .filter { $0.lastPathComponent.contains("unreadable") }
        XCTAssertEqual(try copies.map { try Data(contentsOf: $0) }, [damaged])
    }

    /// As before the device's first unlock: the pins come back as soon as the file does.
    func testAFileTheSystemDoesNotGiveIsNotWrittenOver() throws {
        let first = UUID(), second = UUID()
        try CertificateService(isolatedTrustedDevicesAt: file).addTrustedDevice(id: first, name: "A", certificateDER: certificate("A"))
        try FileManager.default.setAttributes([.posixPermissions: 0], ofItemAtPath: file.path)
        let pins = CertificateService(isolatedTrustedDevicesAt: file)
        XCTAssertThrowsError(try pins.addTrustedDevice(id: second, name: "B", certificateDER: certificate("B")))

        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        XCTAssertEqual(try pins.readTrustedDevices().map(\.id), [first])
        try pins.addTrustedDevice(id: second, name: "B", certificateDER: certificate("B"))
        XCTAssertEqual(pins.trustedDevices.map(\.id), [first, second])
    }

    func testAPairingIsKnownAsSoonAsTheFileCanBeRead() throws {
        let id = UUID(), pin = try certificate("Mac")
        try CertificateService(isolatedTrustedDevicesAt: file).addTrustedDevice(id: id, name: "Mac", certificateDER: pin)
        try FileManager.default.setAttributes([.posixPermissions: 0], ofItemAtPath: file.path)
        let connecting = CertificateService(isolatedTrustedDevicesAt: file)
        let pairing = CertificateService(isolatedTrustedDevicesAt: file)
        XCTAssertNil(connecting.pinnedCertificate(for: id))
        XCTAssertNil(pairing.verifyTrustedCertificate(pin))

        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
        XCTAssertEqual(connecting.pinnedCertificate(for: id), pin)
        XCTAssertEqual(pairing.verifyTrustedCertificate(pin)?.id, id)
    }

    func testTheIdentityIsMadeOnlyWhenThereIsNone() throws {
        let own = try IOSTestIdentity.make(commonName: "Own", in: folder).device.secIdentity
        let other = try IOSTestIdentity.make(commonName: "Other", in: folder).device.secIdentity
        XCTAssertTrue(try CertificateService.identity(.present(own), hasPairings: true) { other } === own)
        XCTAssertTrue(try CertificateService.identity(.absent, hasPairings: false) { other } === other)
        for (found, hasPairings) in [(CertificateService.IdentityLookup.unreadable(errSecInteractionNotAllowed), false),
                                     (.absent, true)] {
            XCTAssertThrowsError(try CertificateService.identity(found, hasPairings: hasPairings) {
                XCTFail("every engine trusts the one that is not given now")
                return other
            })
        }
    }
}
