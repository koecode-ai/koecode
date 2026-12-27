// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Service that manages TLS certificates (mTLS)
// Generates self-signed certificates and manages the list of trusted devices

import Foundation
import Security
import CryptoKit
import Combine
import X509
import SwiftASN1
import os

enum CertificateError: Error, LocalizedError {
    case keyGenerationFailed
    case certificateGenerationFailed
    case keychainError(OSStatus)
    case identityNotFound
    /// The identity the paired engines know is not in the keychain.
    case identityLost
    case certificateInvalid
    case encodingFailed

    var errorDescription: String? {
        switch self {
        case .keyGenerationFailed: return L10n.certKeyGenerationFailed
        case .certificateGenerationFailed: return L10n.certGenerationFailed
        case .keychainError(let status): return L10n.certKeychainError(status: Int(status))
        case .identityNotFound: return L10n.certIdentityNotFound
        case .identityLost: return L10n.pairingErrorIdentityLost
        case .certificateInvalid: return L10n.certInvalid
        case .encodingFailed: return L10n.certEncodingFailed
        }
    }
}

/// Manages the TLS certificates of mTLS: makes the self-signed identity, keeps it in the keychain
/// and keeps the list of trusted devices.
@MainActor
@Observable
public class CertificateService {

    // MARK: - Observable Properties

    var hasIdentity: Bool = false
    /// What the file holds; empty while it cannot be read.
    private(set) var trustedDevices: [TrustedDevice] = []

    // MARK: - Constants

    /// The keychain label of this store's identity: `com.koecode.identity` for the app's own (iOS,
    /// and the server identity of the old Mac app), another one for the Mac's client identity.
    private let identityLabel: String
    /// The pins file's name in Application Support/KoeCode.
    private let trustedDevicesFileName: String
    private let trustedCertsLabel = "com.koecode.trusted"
    private let keychainService = "com.koecode.certificates"

    // MARK: - Types

    /// A trusted device with its certificate.
    struct TrustedDevice: Codable, Identifiable, Equatable {
        let id: UUID
        let name: String
        let certificateDER: Data  // DER format
        let addedAt: Date

        static func == (lhs: TrustedDevice, rhs: TrustedDevice) -> Bool {
            lhs.id == rhs.id
        }
    }

    // MARK: - Storage

    /// Where `trusted_devices.json` lives; nil for the app's own (Application Support/KoeCode).
    @ObservationIgnored private let trustedDevicesFileURL: URL?
    @ObservationIgnored private var trustedDevicesFile = TrustedDevicesFile.unread

    private enum TrustedDevicesFile {
        /// The system does not give it now: nothing is written over it.
        case unread
        /// It was read and is no list of devices: a copy stays before the next write.
        case damaged
        /// `trustedDevices` is what it says, also with no file yet.
        case read
    }

    /// False for an isolated store: no keychain item is ever read, written or deleted (the
    /// `com.koecode.identity` item of the Mac's test host is the user's real identity).
    @ObservationIgnored private let usesKeychain: Bool

    // MARK: - Initialization

    /// The app's own store: `com.koecode.identity` and `trusted_devices.json`. The Mac's
    /// client identity for the engines it connects to (`MacEngines`) passes its own label and
    /// pins file, so it never reads nor replaces the Mac's server identity or its iPhones' pins.
    public init(identityLabel: String = "com.koecode.identity", trustedDevicesFileName: String = "trusted_devices.json") {
        self.identityLabel = identityLabel
        self.trustedDevicesFileName = trustedDevicesFileName
        trustedDevicesFileURL = nil
        usesKeychain = true
        loadTrustedDevices()
        migrateIdentityAccessibility()
        hasIdentity = getIdentity() != nil
    }

    /// A pin store of its own in `trustedDevicesURL`, in the same format, that never touches
    /// the keychain and so has no identity (tests).
    init(isolatedTrustedDevicesAt trustedDevicesURL: URL) {
        identityLabel = "com.koecode.isolated"
        trustedDevicesFileName = trustedDevicesURL.lastPathComponent
        trustedDevicesFileURL = trustedDevicesURL
        usesKeychain = false
        loadTrustedDevices()
        hasIdentity = false
    }

    // MARK: - Identity Management (own certificate and private key)

    /// Makes a self-signed certificate and saves it in the keychain.
    /// - Parameter commonName: The certificate's common name (such as "MacBook-Pro").
    /// - Returns: The certificate in DER form, to share while pairing.
    func generateIdentity(commonName: String) throws -> Data {
        guard usesKeychain else { throw CertificateError.identityNotFound }
        let (privateKey, certDER) = try Self.makeIdentity(commonName: commonName)

        try saveIdentityToKeychain(privateKey: privateKey, certificateDER: certDER)

        hasIdentity = true
        Logger.certificate.info("Identity generated: \(commonName, privacy: .public)")

        return certDER
    }

    /// What the keychain says of this store's identity.
    enum IdentityLookup {
        case present(SecIdentity)
        /// No identity was ever made (no engine paired yet).
        case absent
        /// There is no answer: the keychain is locked or the access was denied. Another
        /// identity must not be made in its place.
        case unreadable(OSStatus)
    }

    /// The identity, telling a missing one from one the keychain does not give.
    func lookUpIdentity() -> IdentityLookup {
        guard usesKeychain else { return .absent }
        if let identity = getIdentity() { return .present(identity) }
        return lastIdentityStatus == errSecItemNotFound ? .absent : .unreadable(lastIdentityStatus)
    }

    /// The identity, made the first time (the first pairing). One the keychain does not give
    /// throws instead of being replaced: every engine pinned the old certificate. So does one the
    /// keychain says is not there when there are pairings, which were made with it.
    func identityCreatingIfAbsent(commonName: String, hasPairings: Bool) throws -> SecIdentity {
        try Self.identity(lookUpIdentity(), hasPairings: hasPairings) {
            _ = try generateIdentity(commonName: commonName)
            guard let identity = getIdentity() else { throw CertificateError.identityNotFound }
            return identity
        }
    }

    static func identity(_ found: IdentityLookup, hasPairings: Bool, creating make: () throws -> SecIdentity) throws -> SecIdentity {
        switch found {
        case .present(let identity): return identity
        case .unreadable(let status): throw CertificateError.keychainError(status)
        case .absent:
            guard !hasPairings else { throw CertificateError.identityLost }
            return try make()
        }
    }

    /// The status of the last `getIdentity` lookup.
    @ObservationIgnored private var lastIdentityStatus: OSStatus = errSecItemNotFound

    /// The identity in the keychain, for TLS.
    func getIdentity() -> SecIdentity? {
        guard usesKeychain else { return nil }
        // The identity lives in the Data Protection keychain.
        var query: [String: Any] = [
            kSecClass as String: kSecClassIdentity,
            kSecAttrLabel as String: identityLabel,
            kSecReturnRef as String: true
        ]

        #if os(macOS)
        query[kSecUseDataProtectionKeychain as String] = true
        #endif

        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        lastIdentityStatus = status

        // A CoreFoundation type cannot be cast conditionally, so its type id says what came back.
        if status == errSecSuccess, let result, CFGetTypeID(result) == SecIdentityGetTypeID() {
            return unsafeDowncast(result, to: SecIdentity.self)
        }

        Logger.certificate.error("getIdentity failed with status: \(status, privacy: .public)")
        return nil
    }

    /// The own certificate in DER form, to share while pairing.
    func getOwnCertificateDER() -> Data? {
        guard let identity = getIdentity() else { return nil }

        var certificate: SecCertificate?
        let status = SecIdentityCopyCertificate(identity, &certificate)

        guard status == errSecSuccess, let cert = certificate else { return nil }

        return SecCertificateCopyData(cert) as Data
    }

    /// What the keychain gives for the app's identity, as `identity.import` takes it.
    enum IdentityExport {
        /// The app never made an identity (no iPhone was ever paired).
        case none
        /// The private key in X9.63 form (`04 || X || Y || D`) and the certificate's DER.
        case exported(privateKey: Data, certificateDER: Data)
        /// The identity is there but its key or certificate cannot be read out; why, in English.
        case notExportable(String)
    }

    /// The app's key and certificate, read out of the keychain to hand them to the engine.
    /// The key was saved from CryptoKit bytes with `SecKeyCreateWithData` and never marked
    /// non-extractable, so `SecKeyCopyExternalRepresentation` is expected to give it back;
    /// nothing is changed or deleted.
    func exportIdentity() -> IdentityExport {
        guard let identity = getIdentity() else { return .none }
        var key: SecKey?
        let keyStatus = SecIdentityCopyPrivateKey(identity, &key)
        guard keyStatus == errSecSuccess, let key else {
            return .notExportable("SecIdentityCopyPrivateKey failed with status \(keyStatus)")
        }
        var error: Unmanaged<CFError>?
        guard let keyData = SecKeyCopyExternalRepresentation(key, &error) as Data? else {
            let reason = error.map { String(describing: $0.takeRetainedValue()) } ?? "no error"
            return .notExportable("SecKeyCopyExternalRepresentation failed: \(reason)")
        }
        guard let certificateDER = getOwnCertificateDER() else {
            return .notExportable("the identity's certificate cannot be read")
        }
        return .exported(privateKey: keyData, certificateDER: certificateDER)
    }

    /// Deletes the identity, so that another can be made.
    func deleteIdentity() throws {
        guard usesKeychain else { return }
        #if os(macOS)
        var identityQuery: [String: Any] = [
            kSecClass as String: kSecClassIdentity,
            kSecAttrLabel as String: identityLabel,
            kSecUseDataProtectionKeychain as String: true
        ]
        SecItemDelete(identityQuery as CFDictionary)

        var keyQuery: [String: Any] = [
            kSecClass as String: kSecClassKey,
            kSecAttrLabel as String: identityLabel,
            kSecUseDataProtectionKeychain as String: true
        ]
        SecItemDelete(keyQuery as CFDictionary)

        var certQuery: [String: Any] = [
            kSecClass as String: kSecClassCertificate,
            kSecAttrLabel as String: identityLabel,
            kSecUseDataProtectionKeychain as String: true
        ]
        SecItemDelete(certQuery as CFDictionary)

        // Items may also be left in the file-based keychain.
        identityQuery.removeValue(forKey: kSecUseDataProtectionKeychain as String)
        SecItemDelete(identityQuery as CFDictionary)
        keyQuery.removeValue(forKey: kSecUseDataProtectionKeychain as String)
        SecItemDelete(keyQuery as CFDictionary)
        certQuery.removeValue(forKey: kSecUseDataProtectionKeychain as String)
        SecItemDelete(certQuery as CFDictionary)
        #else
        // iOS has a single keychain.
        let identityQuery: [String: Any] = [
            kSecClass as String: kSecClassIdentity,
            kSecAttrLabel as String: identityLabel
        ]
        SecItemDelete(identityQuery as CFDictionary)

        let keyQuery: [String: Any] = [
            kSecClass as String: kSecClassKey,
            kSecAttrLabel as String: identityLabel
        ]
        SecItemDelete(keyQuery as CFDictionary)

        let certQuery: [String: Any] = [
            kSecClass as String: kSecClassCertificate,
            kSecAttrLabel as String: identityLabel
        ]
        SecItemDelete(certQuery as CFDictionary)
        #endif

        hasIdentity = false
        Logger.certificate.info("Identity deleted")
    }

    // MARK: - Keychain accessibility

    /// An identity saved with `kSecAttrAccessibleAfterFirstUnlock` goes into encrypted backups:
    /// restored on another device, that device would be paired without the PIN. Moves the key and
    /// the certificate to `…ThisDeviceOnly` in place; when the keychain refuses the change, the
    /// identity is written again with the new attribute (and, if that fails, with the old one), so
    /// it is never lost.
    func migrateIdentityAccessibility() {
        guard usesKeychain else { return }
        var failed = false
        for itemClass in [kSecClassKey, kSecClassCertificate] {
            var query: [String: Any] = [
                kSecClass as String: itemClass,
                kSecAttrLabel as String: identityLabel,
                kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlock
            ]
            #if os(macOS)
            query[kSecUseDataProtectionKeychain as String] = true
            #endif
            let update = [kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly]
            let status = SecItemUpdate(query as CFDictionary, update as CFDictionary)
            switch status {
            case errSecSuccess:
                Logger.certificate.info("Identity item moved to this-device-only accessibility")
            case errSecItemNotFound:
                break
            default:
                Logger.certificate.error("Updating the identity's accessibility failed: \(status, privacy: .public)")
                failed = true
            }
        }
        if failed { rewriteIdentityThisDeviceOnly() }
    }

    private func rewriteIdentityThisDeviceOnly() {
        guard case .exported(let keyData, let certificateDER) = exportIdentity(),
              let privateKey = try? P256.Signing.PrivateKey(x963Representation: keyData) else {
            Logger.certificate.error("The identity cannot be read out to move it to this-device-only accessibility")
            return
        }
        do {
            try saveIdentityToKeychain(privateKey: privateKey, certificateDER: certificateDER)
        } catch {
            Logger.certificate.error("Rewriting the identity failed: \(error, privacy: .public); restoring it as it was")
            try? saveIdentityToKeychain(privateKey: privateKey, certificateDER: certificateDER,
                                        accessible: kSecAttrAccessibleAfterFirstUnlock)
        }
    }

    /// The accessibility of the identity's key item, or nil when there is none (tests).
    func identityKeyAccessibility() -> String? {
        guard usesKeychain else { return nil }
        var query: [String: Any] = [
            kSecClass as String: kSecClassKey,
            kSecAttrLabel as String: identityLabel,
            kSecReturnAttributes as String: true
        ]
        #if os(macOS)
        query[kSecUseDataProtectionKeychain as String] = true
        #endif
        var result: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &result) == errSecSuccess,
              let attributes = result as? [String: Any] else { return nil }
        return attributes[kSecAttrAccessible as String] as? String
    }

    // MARK: - Trusted Devices Management

    /// Trusts a device, by its certificate.
    func addTrustedDevice(id: UUID, name: String, certificateDER: Data) throws {
        guard SecCertificateCreateWithData(nil, certificateDER as CFData) != nil else {
            throw CertificateError.certificateInvalid
        }

        let device = TrustedDevice(
            id: id,
            name: name,
            certificateDER: certificateDER,
            addedAt: Date()
        )

        // One entry per id and per certificate.
        var devices = try readTrustedDevices()
        let index = devices.firstIndex { $0.id == id || $0.certificateDER == certificateDER } ?? devices.endIndex
        devices.removeAll { $0.id == id || $0.certificateDER == certificateDER }
        devices.insert(device, at: index)
        try setTrustedDevices(devices)

        Logger.certificate.info("Trusted device added: \(name, privacy: .public)")
    }

    func removeTrustedDevice(id: UUID) throws {
        try setTrustedDevices(readTrustedDevices().filter { $0.id != id })
        Logger.certificate.info("Trusted device removed")
    }

    /// The trusted device with this certificate; nil when there is none.
    func verifyTrustedCertificate(_ certificateDER: Data) -> TrustedDevice? {
        (try? readTrustedDevices())?.first { $0.certificateDER == certificateDER }
    }

    /// The pin of one paired host: the certificate saved under that host's id, and no other
    /// (an entry accepts only its own Mac's certificate).
    func pinnedCertificate(for id: UUID) -> Data? {
        (try? readTrustedDevices())?.first { $0.id == id }?.certificateDER
    }

    // MARK: - Private Methods

    /// A P-256 key and its self-signed certificate (DER), as `generateIdentity` makes them,
    /// without saving anything: for the engine's own identity when the app has none to hand over.
    nonisolated static func makeIdentity(commonName: String) throws -> (P256.Signing.PrivateKey, Data) {
        let privateKey = P256.Signing.PrivateKey()
        let certificate = try createSelfSignedCertificate(commonName: commonName, privateKey: privateKey)
        var serializer = DER.Serializer()
        try certificate.serialize(into: &serializer)
        return (privateKey, Data(serializer.serializedBytes))
    }

    private nonisolated static func createSelfSignedCertificate(
        commonName: String,
        privateKey: P256.Signing.PrivateKey
    ) throws -> X509.Certificate {

        let now = Date()
        let tenYears: TimeInterval = 60 * 60 * 24 * 365 * 10

        do {
            let certificate = try X509.Certificate(
                version: .v3,
                serialNumber: X509.Certificate.SerialNumber(),
                publicKey: .init(privateKey.publicKey),
                notValidBefore: now,
                notValidAfter: now.addingTimeInterval(tenYears),
                issuer: try DistinguishedName { CommonName(commonName) },
                subject: try DistinguishedName { CommonName(commonName) },
                signatureAlgorithm: .ecdsaWithSHA256,
                extensions: X509.Certificate.Extensions {},
                issuerPrivateKey: .init(privateKey)
            )
            return certificate
        } catch {
            Logger.certificate.error("Error creating certificate: \(error, privacy: .public)")
            throw CertificateError.certificateGenerationFailed
        }
    }

    /// Saves the key and the certificate in the Data Protection keychain. The key goes in as a
    /// `SecKey` (`kSecValueRef`), so the system computes the public key's hash that ties it to the
    /// certificate and makes a SecIdentity of both.
    private func saveIdentityToKeychain(privateKey: P256.Signing.PrivateKey, certificateDER: Data,
                                        accessible: CFString = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly) throws {
        try? deleteIdentity()

        // The system computes kSecAttrApplicationLabel (SHA-1 of the public key) from the SecKey.
        let keyData = privateKey.x963Representation

        let keyCreateAttributes: [String: Any] = [
            kSecAttrKeyType as String: kSecAttrKeyTypeECSECPrimeRandom,
            kSecAttrKeyClass as String: kSecAttrKeyClassPrivate,
            kSecAttrKeySizeInBits as String: 256
        ]

        var error: Unmanaged<CFError>?
        guard let secKey = SecKeyCreateWithData(keyData as CFData, keyCreateAttributes as CFDictionary, &error) else {
            let errorDesc = error?.takeRetainedValue().localizedDescription ?? "unknown"
            Logger.certificate.error("Error creating SecKey: \(errorDesc, privacy: .public)")
            throw CertificateError.keyGenerationFailed
        }

        // kSecValueRef keeps every attribute that matching the identity needs.
        var keyAddAttributes: [String: Any] = [
            kSecClass as String: kSecClassKey,
            kSecValueRef as String: secKey,
            kSecAttrLabel as String: identityLabel,
            kSecAttrIsPermanent as String: true,
            kSecAttrAccessible as String: accessible
        ]

        // On macOS the Data Protection keychain asks for no password.
        #if os(macOS)
        keyAddAttributes[kSecUseDataProtectionKeychain as String] = true
        #endif

        var keyStatus = SecItemAdd(keyAddAttributes as CFDictionary, nil)
        if keyStatus == errSecDuplicateItem {
            var deleteQuery: [String: Any] = [
                kSecClass as String: kSecClassKey,
                kSecAttrLabel as String: identityLabel
            ]
            #if os(macOS)
            deleteQuery[kSecUseDataProtectionKeychain as String] = true
            #endif
            SecItemDelete(deleteQuery as CFDictionary)
            keyStatus = SecItemAdd(keyAddAttributes as CFDictionary, nil)
        }

        guard keyStatus == errSecSuccess else {
            Logger.certificate.error("Error saving key: \(keyStatus, privacy: .public)")
            throw CertificateError.keychainError(keyStatus)
        }

        // In the same keychain, the system ties the certificate to the key by the public key's hash.
        guard let secCert = SecCertificateCreateWithData(nil, certificateDER as CFData) else {
            throw CertificateError.certificateInvalid
        }

        var certAttributes: [String: Any] = [
            kSecClass as String: kSecClassCertificate,
            kSecValueRef as String: secCert,
            kSecAttrLabel as String: identityLabel,
            kSecAttrAccessible as String: accessible
        ]

        #if os(macOS)
        certAttributes[kSecUseDataProtectionKeychain as String] = true
        #endif

        var certStatus = SecItemAdd(certAttributes as CFDictionary, nil)
        if certStatus == errSecDuplicateItem {
            var deleteCertQuery: [String: Any] = [
                kSecClass as String: kSecClassCertificate,
                kSecAttrLabel as String: identityLabel
            ]
            #if os(macOS)
            deleteCertQuery[kSecUseDataProtectionKeychain as String] = true
            #endif
            SecItemDelete(deleteCertQuery as CFDictionary)
            certStatus = SecItemAdd(certAttributes as CFDictionary, nil)
        }

        guard certStatus == errSecSuccess else {
            Logger.certificate.error("Error saving certificate: \(certStatus, privacy: .public)")
            throw CertificateError.keychainError(certStatus)
        }

        Logger.certificate.info("Identity saved in Data Protection Keychain")
    }

    // MARK: - Persistence (Trusted Devices)

    private var trustedDevicesURL: URL {
        if let trustedDevicesFileURL { return trustedDevicesFileURL }
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        let appDir = appSupport.appendingPathComponent("KoeCode", isDirectory: true)
        try? FileManager.default.createDirectory(at: appDir, withIntermediateDirectories: true)
        return appDir.appendingPathComponent(trustedDevicesFileName)
    }

    private func loadTrustedDevices() {
        do { try readTrustedDevices() } catch {
            Logger.certificate.error("Error loading devices: \(error, privacy: .public)")
        }
    }

    /// The devices in the file, read now when it could not be before. Throws when the system still does not
    /// give it: `trustedDevices` is empty then, and says nothing of who is known.
    @discardableResult
    func readTrustedDevices() throws -> [TrustedDevice] {
        guard trustedDevicesFile == .unread else { return trustedDevices }
        let data: Data
        do { data = try Data(contentsOf: trustedDevicesURL) } catch CocoaError.fileReadNoSuchFile {
            trustedDevicesFile = .read
            return []
        }
        do {
            trustedDevices = try JSONDecoder().decode([TrustedDevice].self, from: data)
            trustedDevicesFile = .read
            Logger.certificate.info("Loaded \(self.trustedDevices.count, privacy: .public) trusted devices")
        } catch {
            trustedDevicesFile = .damaged
            Logger.certificate.error("The devices file is damaged: \(error, privacy: .public)")
        }
        return trustedDevices
    }

    /// Writes the whole list, and only then is it the one in force.
    func setTrustedDevices(_ devices: [TrustedDevice]) throws {
        try readTrustedDevices()
        let url = trustedDevicesURL
        let data = try JSONEncoder().encode(devices)
        if trustedDevicesFile == .damaged {
            try FileManager.default.copyItem(at: url, to: url.appendingPathExtension("unreadable-\(UUID().uuidString)"))
        }
        try data.write(to: url, options: .atomic)
        trustedDevicesFile = .read
        trustedDevices = devices
    }
}
