// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The pairing link reader, against links in the format of
/// `engine/internal/pairlink` (`Link.String`).
final class PairingLinkTests: XCTestCase {
    func testPairingAddress() {
        XCTAssertEqual(PairingAddress.parse(" studio.local ")?.port, PairingLink.defaultPort)
        XCTAssertEqual(PairingAddress.parse("[::1]:9090"), EngineTCPEndpoint(host: "::1", port: 9090))
        XCTAssertNil(PairingAddress.parse("studio:65536"))
        XCTAssertNil(PairingAddress.parse("studio:0"))
        XCTAssertNil(PairingAddress.parse("https://studio"))
    }

    func testCodePastePreservesLeadingZerosAndUsesConfiguredLength() {
        XCTAssertEqual(CodeDigits.normalize("01 23-45 67", length: 6), "012345")
        XCTAssertEqual(CodeDigits.normalize("01 23-45 67", length: 8), "01234567")
        XCTAssertEqual(CodeDigits.normalize("12a", length: 6), "12")
    }

    private let wirePin = "qxKrEqsSqxKrEqsSqxKrEqsSqxKrEqsSqxKrEqsSqxI"
    private let fp = String(repeating: "ab12", count: 16)

    func testReadsHostsInOrderPortFingerprintTokenAndEscapedName() throws {
        // As Link.String writes it: each host query-escaped, commas kept, a space as `+`.
        let text = "koecode://pair?h=192.168.1.20,fe80%3A%3A1,estudio.local,estudio.tail1234.ts.net"
            + "&p=9001&fp=\(wirePin)&t=tok%2Fen%2B1&n=Mac+de+%C3%81ngela%26co"
        let link = try PairingLink(parsing: text)
        XCTAssertEqual(link.hosts, ["192.168.1.20", "fe80::1", "estudio.local", "estudio.tail1234.ts.net"])
        XCTAssertEqual(link.port, 9001)
        XCTAssertEqual(link.fingerprint, fp, "kept in lower case")
        XCTAssertEqual(link.token, "tok/en+1")
        XCTAssertEqual(link.name, "Mac de Ángela&co")
        XCTAssertEqual(link.endpoints.map(\.description),
                       ["192.168.1.20:9001", "fe80::1:9001", "estudio.local:9001", "estudio.tail1234.ts.net:9001"])
    }

    func testPortDefaultsTo8765AndNameIsOptional() throws {
        let link = try PairingLink(parsing: "  koecode://pair?h=10.0.0.2&fp=\(wirePin)&t=abc\n")
        XCTAssertEqual(link.hosts, ["10.0.0.2"])
        XCTAssertEqual(link.port, 8765)
        XCTAssertNil(link.name)
    }

    /// For the connection path, the final dot and
    /// Tailscale's addresses count too.
    func testTailscalePathWithFinalDotOrAddress() throws {
        let dotted = try PairingLink(parsing: "koecode://pair?h=10.0.0.2,studio.tail1234.ts.net.&fp=\(wirePin)&t=abc")
        let address = try PairingLink(parsing: "koecode://pair?h=10.0.0.2,100.101.4.2&fp=\(wirePin)&t=abc")
        for host in [dotted, address].compactMap({ $0.hosts.last }) {
            XCTAssertEqual(EngineConnectionPath.direct(host: host, vpn: true, local: false), .tailscale, host)
        }
    }

    func testRejectsLinksWithoutTokenOrFingerprintOrWithABadFingerprint() {
        XCTAssertThrowsError(try PairingLink(parsing: "koecode://pair?h=a&fp=\(wirePin)")) {
            XCTAssertEqual($0 as? PairingLinkError, .missingToken)
        }
        XCTAssertThrowsError(try PairingLink(parsing: "koecode://pair?h=a&fp=&t=x")) {
            XCTAssertEqual($0 as? PairingLinkError, .missingFingerprint)
        }
        XCTAssertThrowsError(try PairingLink(parsing: "koecode://pair?h=a&t=x")) {
            XCTAssertEqual($0 as? PairingLinkError, .missingFingerprint)
        }
        for bad in [String(wirePin.dropLast()), wirePin + "0", String(wirePin.dropLast()) + "!",
                    String(wirePin.dropLast()) + "\u{FF41}"] {
            XCTAssertThrowsError(try PairingLink(parsing: "koecode://pair?h=a&fp=\(bad)&t=x"), bad) {
                XCTAssertEqual($0 as? PairingLinkError, .invalidFingerprint)
            }
        }
        XCTAssertThrowsError(try PairingLink(parsing: "koecode://pair?h=,%20,&fp=\(wirePin)&t=x")) {
            XCTAssertEqual($0 as? PairingLinkError, .missingHosts)
        }
        for port in ["0", "65536", "x"] {
            XCTAssertThrowsError(try PairingLink(parsing: "koecode://pair?h=a&p=\(port)&fp=\(wirePin)&t=x"), port) {
                XCTAssertEqual($0 as? PairingLinkError, .invalidPort)
            }
        }
    }

    func testOtherKoecodeURLsAreNotPairingLinks() throws {
        for text in ["koecode://glasses?x=1", "koecode://pairing?h=a&fp=\(wirePin)&t=x",
                     "https://pair?h=a&fp=\(wirePin)&t=x", "koecode://", "pair?h=a"] {
            XCTAssertThrowsError(try PairingLink(parsing: text), text) {
                XCTAssertEqual($0 as? PairingLinkError, .notPairingLink)
            }
        }
        XCTAssertFalse(PairingLink.isPairingURL(try XCTUnwrap(URL(string: "koecode://wearables?action=x"))))
        XCTAssertTrue(PairingLink.isPairingURL(try XCTUnwrap(URL(string: "koecode://pair?h=a&fp=\(wirePin)&t=x"))))
        XCTAssertTrue(PairingLink.isPairingURL(try XCTUnwrap(URL(string: "KOECODE://PAIR/?h=a"))),
                      "a pairing URL even when it cannot be used")
    }

    /// `pairlink.Link.String()`'s format, read back as it was written.
    func testWritesTheLinkAsPairlinkDoes() throws {
        let link = PairingLink(hosts: ["192.168.1.20", "fd7a:115c:a1e0::1", "dev-box.tail1234.ts.net"], port: 9000,
                               fingerprint: fp, token: "a+b/c", name: "Mac de Ana & co")
        XCTAssertEqual(link.absoluteString,
                       "koecode://pair?h=192.168.1.20,fd7a%3A115c%3Aa1e0%3A%3A1,dev-box.tail1234.ts.net&p=9000"
                       + "&fp=\(wirePin)&t=a%2Bb%2Fc&n=Mac+de+Ana+%26+co")
        XCTAssertEqual(try PairingLink(parsing: link.absoluteString), link)
    }

    /// The SHA-256 of the certificate's SubjectPublicKeyInfo, as the engine's
    /// `identity.SPKIFingerprintHex`: CryptoKit's DER of the public key is that SPKI.
    func testFingerprintIsTheSHA256OfTheCertificatesSPKI() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("spki-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let identity = try IOSTestIdentity.make(commonName: "Fingerprint Mac", in: root)
        let expected = SHA256.hash(data: identity.privateKey.publicKey.derRepresentation)
            .map { String(format: "%02x", $0) }.joined()
        XCTAssertEqual(PairingLink.spkiFingerprint(ofCertificateDER: identity.certificateDER), expected)
        let link = PairingLink(hosts: ["a"], fingerprint: expected, token: "t")
        XCTAssertTrue(link.matches(certificateDER: identity.certificateDER))
        let other = try IOSTestIdentity.make(commonName: "Other Mac", in: root)
        XCTAssertFalse(link.matches(certificateDER: other.certificateDER))
        XCTAssertNil(PairingLink.spkiFingerprint(ofCertificateDER: Data([0x30, 0x03, 0x02, 0x01, 0x01])))
    }
}

/// What the iPhone keeps of its pairings, read as-is from stores of the test's own:
/// never the user's `paired_macs.json`, `trusted_devices.json`, `activeMacId` or keychain.
@MainActor
final class PairingStoresTests: XCTestCase {
    private var dir: URL!
    private var defaults: UserDefaults!
    private var suiteName: String!

    override func setUpWithError() throws {
        try super.setUpWithError()
        dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("pairing-stores-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        suiteName = "ai.koecode.macos.testhost.pairing-\(UUID().uuidString)"
        defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
    }

    override func tearDownWithError() throws {
        defaults.removePersistentDomain(forName: suiteName)
        try? FileManager.default.removeItem(at: dir)
        try super.tearDownWithError()
    }

    private var macsURL: URL { dir.appendingPathComponent("paired_macs.json") }
    private var pinsURL: URL { dir.appendingPathComponent("trusted_devices.json") }

    func testTodaysFilesAreReadAsTheyAre() throws {
        let macId = UUID()
        let deviceId = UUID()
        let der = Data((0..<64).map { UInt8($0) })
        // Exactly what the current version writes (JSONEncoder's defaults), with no `engineId`.
        let macs = """
        [{"id":"\(macId.uuidString)","name":"Estudio","localHost":"estudio.local",\
        "remoteHost":"estudio.tail.ts.net","port":8765,"deviceId":"\(deviceId.uuidString)",\
        "addedAt":752000000,"lastConnectedAt":752000100}]
        """
        let pins = """
        [{"id":"\(macId.uuidString)","name":"Estudio","certificateDER":"\(der.base64EncodedString())",\
        "addedAt":752000000}]
        """
        try Data(macs.utf8).write(to: macsURL)
        try Data(pins.utf8).write(to: pinsURL)
        defaults.set(macId.uuidString, forKey: "activeMacId")

        let certificates = CertificateService(isolatedTrustedDevicesAt: pinsURL)
        let registry = MacRegistry(certificateService: certificates, pushRegistrar: nil, proState: .pro,
                                   storage: .isolated(storeURL: macsURL, defaults: defaults))
        XCTAssertFalse(certificates.hasIdentity, "an isolated store has no keychain identity")
        XCTAssertNil(certificates.getIdentity())
        XCTAssertEqual(registry.macs.count, 1)
        let mac = try XCTUnwrap(registry.macs.first)
        XCTAssertEqual(mac.id, macId)
        XCTAssertEqual(mac.name, "Estudio")
        XCTAssertEqual(mac.localHost, "estudio.local")
        XCTAssertEqual(mac.remoteHost, "estudio.tail.ts.net")
        XCTAssertEqual(mac.port, 8765)
        XCTAssertEqual(mac.deviceId, deviceId)
        XCTAssertNil(mac.engineId)
        XCTAssertEqual(registry.activeMacId, macId)
        XCTAssertEqual(certificates.pinnedCertificate(for: macId), der)
        XCTAssertNil(certificates.pinnedCertificate(for: UUID()), "an entry has only its own pin")
    }

    func testEngineIdIsSavedAndTheRegistryKeepsToItsOwnStorage() throws {
        let certificates = CertificateService(isolatedTrustedDevicesAt: pinsURL)
        let registry = MacRegistry(certificateService: certificates, pushRegistrar: nil, proState: .pro,
                                   storage: .isolated(storeURL: macsURL, defaults: defaults))
        XCTAssertTrue(registry.macs.isEmpty)
        var mac = PairedMac(id: UUID(), name: "Motor", localHost: "127.0.0.1", remoteHost: nil, port: 40001,
                            deviceId: UUID(), addedAt: Date(), lastConnectedAt: nil)
        registry.add(mac)
        registry.activeMacId = mac.id
        mac.engineId = "eng_123"
        registry.update(mac)

        XCTAssertEqual(defaults.string(forKey: "activeMacId"), mac.id.uuidString)
        let reread = MacRegistry(certificateService: certificates, pushRegistrar: nil, proState: .pro,
                                 storage: .isolated(storeURL: macsURL, defaults: defaults))
        XCTAssertEqual(reread.macs, [mac])
        XCTAssertEqual(reread.activeMac?.engineId, "eng_123")
        XCTAssertFalse(FileManager.default.fileExists(atPath: pinsURL.path), "no pin was written")
    }

    func testTheEnginesNameFromWelcomeReplacesTheSavedOne() throws {
        let certificates = CertificateService(isolatedTrustedDevicesAt: pinsURL)
        let registry = MacRegistry(certificateService: certificates, pushRegistrar: nil, proState: .pro,
                                   storage: .isolated(storeURL: macsURL, defaults: defaults))
        let mac = PairedMac(id: UUID(), name: "Motor", localHost: "127.0.0.1", remoteHost: nil, port: 40001,
                            deviceId: UUID(), addedAt: Date(), lastConnectedAt: nil)
        registry.add(mac)

        registry.recordWelcome(engineId: "eng_1", engineName: "  Estudio  ", deviceId: nil, for: mac.id)
        XCTAssertEqual(registry.macs.first?.name, "Estudio")
        registry.recordWelcome(engineId: "eng_1", engineName: "   ", deviceId: nil, for: mac.id)
        XCTAssertEqual(registry.macs.first?.name, "Estudio", "a blank name keeps the one saved")

        let reread = MacRegistry(certificateService: certificates, pushRegistrar: nil, proState: .pro,
                                 storage: .isolated(storeURL: macsURL, defaults: defaults))
        XCTAssertEqual(reread.macs.first?.name, "Estudio")
    }

    func testTheEnginesColourIsKeptAsItLastSaidIt() throws {
        let certificates = CertificateService(isolatedTrustedDevicesAt: pinsURL)
        let registry = MacRegistry(certificateService: certificates, pushRegistrar: nil, proState: .pro,
                                   storage: .isolated(storeURL: macsURL, defaults: defaults))
        let mac = PairedMac(id: UUID(), name: "Motor", localHost: "127.0.0.1", remoteHost: nil, port: 40001,
                            deviceId: UUID(), addedAt: Date(), lastConnectedAt: nil)
        registry.add(mac)
        XCTAssertNil(registry.macs.first?.engineColor)
        registry.recordWelcome(engineId: "eng_1", engineName: "Motor", engineColor: .teal, deviceId: nil, for: mac.id)
        XCTAssertEqual(registry.macs.first?.engineColor, .teal)
        registry.recordEngineColor(.orange, for: mac.id)
        let reread = MacRegistry(certificateService: certificates, pushRegistrar: nil, proState: .pro,
                                 storage: .isolated(storeURL: macsURL, defaults: defaults))
        XCTAssertEqual(reread.macs.first?.engineColor, .orange, "kept for while the engine is offline")
        registry.recordWelcome(engineId: "eng_1", engineName: "Motor", deviceId: nil, for: mac.id)
        XCTAssertNil(registry.macs.first?.engineColor, "an engine that says none has none")
    }

    func testDeviceIdComparesAsAUUID() {
        let id = UUID()
        let mac = PairedMac(id: UUID(), name: "M", localHost: "", remoteHost: nil, port: 8765, deviceId: id,
                            addedAt: Date(), lastConnectedAt: nil)
        XCTAssertTrue(mac.hasDeviceId(id.uuidString.lowercased()))
        XCTAssertTrue(mac.hasDeviceId(id.uuidString))
        XCTAssertFalse(mac.hasDeviceId(UUID().uuidString.lowercased()))
        XCTAssertFalse(mac.hasDeviceId("not-a-uuid"))
    }

    func testPinsGoToTheIsolatedFileInTodaysFormat() throws {
        let certificates = CertificateService(isolatedTrustedDevicesAt: pinsURL)
        // A real certificate, for addTrustedDevice's check: openssl in the test's folder.
        let identity = try IOSTestIdentity.make(commonName: "Pairing store test", in: dir).certificateDER
        let id = UUID()
        try certificates.addTrustedDevice(id: id, name: "Motor", certificateDER: identity)
        let saved = try JSONDecoder().decode([CertificateService.TrustedDevice].self,
                                             from: Data(contentsOf: pinsURL))
        XCTAssertEqual(saved.map(\.id), [id])
        XCTAssertEqual(saved.first?.certificateDER, identity)
        XCTAssertEqual(CertificateService(isolatedTrustedDevicesAt: pinsURL).pinnedCertificate(for: id), identity)
        XCTAssertThrowsError(try certificates.generateIdentity(commonName: "never"),
                             "an isolated store never writes the keychain")
    }
}
