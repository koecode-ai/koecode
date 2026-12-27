// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The TLS setup of `EngineTCPTransport`: the device identity it presents and
// the check of the engine's certificate (mutual TLS).

import Foundation
import Network

enum WebSocketTLSHelper {

    /// The peer's certificate, from the TLS trust
    /// - Parameter trust: The TLS protocol's trust (sec_trust_t)
    /// - Returns: The peer's certificate, if there is one
    nonisolated static func extractPeerCertificate(from trust: sec_trust_t) -> SecCertificate? {
        let secTrust = sec_trust_copy_ref(trust).takeRetainedValue()

        guard let certs = SecTrustCopyCertificateChain(secTrust) as? [SecCertificate],
              let peerCert = certs.first else {
            return nil
        }
        return peerCert
    }

    /// The DER data of a certificate
    /// - Parameter certificate: A SecCertificate
    /// - Returns: The certificate's data in DER format
    nonisolated static func getCertificateData(_ certificate: SecCertificate) -> Data {
        SecCertificateCopyData(certificate) as Data
    }

    /// Sets the local identity (certificate + private key) in the TLS options
    /// - Parameters:
    ///   - identity: A SecIdentity
    ///   - options: The TLS protocol options
    nonisolated static func setLocalIdentity(_ identity: SecIdentity, on options: NWProtocolTLS.Options) {
        let secOptions = options.securityProtocolOptions
        sec_protocol_options_set_local_identity(
            secOptions,
            sec_identity_create(identity)!
        )
    }

    /// Sets the custom TLS verification block
    /// - Parameters:
    ///   - options: The TLS protocol options
    ///   - queue: The queue the block runs on
    ///   - verify: The verification block, given metadata, trust and completion
    nonisolated static func setVerifyBlock(
        on options: NWProtocolTLS.Options,
        queue: DispatchQueue,
        verify: @escaping @Sendable (sec_protocol_metadata_t, sec_trust_t, @escaping (Bool) -> Void) -> Void
    ) {
        let secOptions = options.securityProtocolOptions
        sec_protocol_options_set_verify_block(secOptions, verify, queue)
    }
}
