// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation

/// A key and certificate as `identity.import` takes them.
struct CutOverIdentity: Sendable, Equatable {
    /// P-256 private key, X9.63 (`04 || X || Y || D`, 97 bytes).
    let privateKey: Data
    /// Its self-signed certificate, DER.
    let certificateDER: Data

    /// A new identity like `CertificateService`'s, never saved to the keychain.
    static func fresh(commonName: String) throws -> CutOverIdentity {
        let (key, certificate) = try CertificateService.makeIdentity(commonName: commonName)
        return CutOverIdentity(privateKey: key.x963Representation, certificateDER: certificate)
    }
}

/// Where the cut-over gets the app's identity and trusted devices: the keychain and
/// `trusted_devices.json` in the app, a fixture in the tests.
@MainActor
protocol CutOverIdentitySource {
    /// The old app made an identity (it paired an iPhone): read without exporting it.
    var hasIdentity: Bool { get }
    /// The app's identity, or why there is none to hand over.
    func exportIdentity() -> CertificateService.IdentityExport
    /// `trusted_devices.json` byte for byte, nil when the file does not exist.
    func trustedDevicesFile() throws -> Data?
    /// The common name of a new identity, when the app's cannot be exported.
    var freshIdentityCommonName: String { get }
}

/// The app's own identity: the `com.koecode.identity` keychain item and the
/// `trusted_devices.json` of its data folder. Nothing is written or deleted.
@MainActor
struct KeychainCutOverIdentitySource: CutOverIdentitySource {
    let certificates: CertificateService
    /// The app's data folder (`~/Library/Application Support/KoeCode`).
    let appDataFolder: URL

    var hasIdentity: Bool { certificates.hasIdentity }

    func exportIdentity() -> CertificateService.IdentityExport {
        certificates.exportIdentity()
    }

    func trustedDevicesFile() throws -> Data? {
        let url = appDataFolder.appendingPathComponent("trusted_devices.json")
        guard FileManager.default.fileExists(atPath: url.path) else { return nil }
        return try Data(contentsOf: url)
    }

    var freshIdentityCommonName: String { "KoeCode-\(MacComputerName.current)" }
}
