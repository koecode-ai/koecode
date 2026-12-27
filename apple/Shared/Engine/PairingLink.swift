// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation

/// Why a text is not a usable pairing link.
nonisolated enum PairingLinkError: Error, Sendable, Equatable {
    /// Not a `koecode://pair` URL at all (another `koecode://` URL, or not a URL).
    case notPairingLink
    /// No host in `h` and no usable Tailcat address in `tc`.
    case missingHosts
    /// No `fp`.
    case missingFingerprint
    /// An `fp` that is not an unpadded base64url SHA-256.
    case invalidFingerprint
    /// No one-time token `t`.
    case missingToken
    /// A `p` that is not a port number.
    case invalidPort
}

/// The pairing link an engine shows, alone or as a QR code, in the format of
/// `engine/internal/pairlink`: `koecode://pair?h=<hosts>&fp=<base64url SPKI sha256>&t=<token>&n=<name>`,
/// plus `&tc=<Tailcat address>` when the engine can be reached through Tailcat.
/// The client tries the hosts in order pinning `fp`, so there is no blind trust on first use,
/// and sends the one-time token in `pairing.claim`. A scanned QR, a pasted link and a URL the
/// app opens all go through `init(parsing:)`.
///
/// `tc` and the token are secrets: `description` leaves them out, so a link that ends up in a
/// log or an error says nothing a stranger could use.
nonisolated struct PairingLink: Sendable, Equatable, CustomStringConvertible, CustomDebugStringConvertible {
    static let scheme = "koecode"
    static let path = "pair"
    /// The engine's TCP port when the link has no `p`.
    static let defaultPort: UInt16 = 8765

    /// Hosts to try, in the link's order.
    var hosts: [String]
    var port: UInt16
    /// SHA-256 of the engine's SubjectPublicKeyInfo, lower-case hex (64 digits).
    var fingerprint: String
    var token: String
    /// The engine's display name; nil when the link has none.
    var name: String?
    /// The engine's Tailcat address (`tc`): a bearer secret that reaches the engine's TLS port
    /// from any network. Nil when the link has none or an unusable one.
    var tailcat: String?

    init(hosts: [String], port: UInt16 = PairingLink.defaultPort, fingerprint: String, token: String,
         name: String? = nil, tailcat: String? = nil) {
        self.hosts = hosts
        self.port = port
        self.fingerprint = fingerprint
        self.token = token
        self.name = name
        self.tailcat = tailcat
    }

    /// Reads a link as `pairlink.ParseLink` does (each value form-decoded, so `+` is a space),
    /// and also requires `fp` to be an unpadded base64url SHA-256.
    ///
    /// Unlike the engine, an unusable `tc` does not make the whole link invalid: it is dropped
    /// and the link still pairs by its hosts. A link with a usable `tc` needs no host (an
    /// engine that listens on no network); one with neither is `missingHosts`.
    init(parsing text: String) throws(PairingLinkError) {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let query = Self.pairingQuery(trimmed) else { throw .notPairingLink }
        let values = Self.formValues(query)

        let hosts = (values["h"] ?? "").split(separator: ",")
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }
        var port = Self.defaultPort
        if let p = values["p"], !p.isEmpty {
            guard let number = Int(p), (1...65_535).contains(number) else { throw .invalidPort }
            port = UInt16(number)
        }
        let tailcat = values["tc"].flatMap(TailcatAddressText.validated)
        guard !hosts.isEmpty || tailcat != nil else { throw .missingHosts }
        guard let fp = values["fp"], !fp.isEmpty else { throw .missingFingerprint }
        guard fp.utf8.count == 43,
              let bytes = TailcatAddressText.base64URLDecode(Array(fp.utf8)[...]), bytes.count == 32,
              Self.pinText(bytes) == fp else { throw .invalidFingerprint }
        let hex = bytes.map { String(format: "%02x", $0) }.joined()
        guard let token = values["t"], !token.isEmpty else { throw .missingToken }
        let name = values["n"].flatMap { $0.isEmpty ? nil : $0 }
        self.init(hosts: hosts, port: port, fingerprint: hex, token: token, name: name,
                  tailcat: tailcat)
    }

    /// Whether `url` is meant as a pairing link (`koecode://pair…`), usable or not: the app's
    /// other `koecode://` URLs keep going where they went.
    static func isPairingURL(_ url: URL) -> Bool {
        pairingQuery(url.absoluteString) != nil
    }

    /// The link as `pairlink.Link.String()` writes it: each host escaped on its own, the commas
    /// kept, `tc` last and only when there is one.
    var absoluteString: String {
        let hosts = hosts.map(Self.formEncode).joined(separator: ",")
        let tc = tailcat.map { "&tc=\(Self.formEncode($0))" } ?? ""
        let p = port == Self.defaultPort ? "" : "&p=\(port)"
        let n = name.map { "&n=\(Self.formEncode($0))" } ?? ""
        let hex = Array(fingerprint.utf8)
        let bytes = stride(from: 0, to: hex.count, by: 2).compactMap {
            UInt8(String(decoding: hex[$0..<min($0 + 2, hex.count)], as: UTF8.self), radix: 16)
        }
        return "\(Self.scheme)://\(Self.path)?h=\(hosts)\(p)&fp=\(Self.pinText(bytes))"
            + "&t=\(Self.formEncode(token))" + n + tc
    }

    private static func pinText(_ bytes: [UInt8]) -> String {
        Data(bytes).base64EncodedString().replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }

    /// The link without its secrets (token and `tc`), for logs and errors.
    var description: String {
        "PairingLink(hosts: \(hosts), port: \(port), fp: \(fingerprint), name: \(name ?? "-"), "
            + "token: <redacted>, tc: \(tailcat == nil ? "none" : "<redacted>"))"
    }

    var debugDescription: String { description }

    /// Whether `certificateDER` is the engine of this link: the SHA-256 of its
    /// SubjectPublicKeyInfo is `fp`.
    func matches(certificateDER: Data) -> Bool {
        Self.spkiFingerprint(ofCertificateDER: certificateDER) == fingerprint
    }

    /// The first 8 bytes of an SPKI fingerprint in hex, upper case in groups of four
    /// («1A2B 3C4D 5E6F 7A8B»), as the engines and the other apps show it.
    static func shortFingerprint(hex: String) -> String {
        fullFingerprint(hex: String(hex.prefix(16)))
    }

    /// The whole SPKI fingerprint, upper case in groups of four.
    static func fullFingerprint(hex: String) -> String {
        let digits = Array(hex.uppercased())
        return stride(from: 0, to: digits.count, by: 4)
            .map { String(digits[$0..<min($0 + 4, digits.count)]) }
            .joined(separator: " ")
    }

    /// Lower-case hex SHA-256 of a certificate's SubjectPublicKeyInfo, as the engine's
    /// `identity.SPKIFingerprintHex`; nil when the DER is not a certificate.
    static func spkiFingerprint(ofCertificateDER der: Data) -> String? {
        guard let spki = DERCertificate.subjectPublicKeyInfo(der) else { return nil }
        return SHA256.hash(data: spki).map { String(format: "%02x", $0) }.joined()
    }

    /// The hosts as addresses on the link's port, in order.
    var endpoints: [EngineTCPEndpoint] {
        hosts.map { EngineTCPEndpoint(host: $0, port: port) }
    }

    // MARK: Parsing

    /// The raw query of `koecode://pair?…` (or the opaque `koecode:pair?…`), nil for anything else.
    private static func pairingQuery(_ text: String) -> Substring? {
        guard let colon = text.firstIndex(of: ":"),
              text[..<colon].lowercased() == scheme else { return nil }
        var rest = text[text.index(after: colon)...]
        if rest.hasPrefix("//") { rest = rest.dropFirst(2) }
        let end = rest.firstIndex { $0 == "?" || $0 == "#" || $0 == "/" } ?? rest.endIndex
        guard rest[..<end].lowercased() == path else { return nil }
        var tail = rest[end...]
        if tail.hasPrefix("/") { tail = tail.drop { $0 == "/" } }
        if tail.isEmpty { return "" }
        guard tail.hasPrefix("?") else { return tail.hasPrefix("#") ? "" : nil }
        let query = tail.dropFirst()
        return query.split(separator: "#", maxSplits: 1, omittingEmptySubsequences: false).first ?? ""
    }

    /// `application/x-www-form-urlencoded` values; the first of a repeated key wins, as Go's
    /// `Values.Get`.
    private static func formValues(_ query: Substring) -> [String: String] {
        var values: [String: String] = [:]
        for pair in query.split(separator: "&") {
            let parts = pair.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false)
            guard let key = parts.first.map(formDecode), !key.isEmpty else { continue }
            let value = parts.count > 1 ? formDecode(parts[1]) : ""
            if values[key] == nil { values[key] = value }
        }
        return values
    }

    private static func formDecode(_ part: Substring) -> String {
        let spaced = part.replacingOccurrences(of: "+", with: " ")
        return spaced.removingPercentEncoding ?? spaced
    }

    /// Go's `url.QueryEscape`: unreserved characters as they are, a space as `+`.
    private static func formEncode(_ value: String) -> String {
        var allowed = CharacterSet(charactersIn: "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.~")
        allowed.insert(" ")
        let escaped = value.addingPercentEncoding(withAllowedCharacters: allowed) ?? value
        return escaped.replacingOccurrences(of: " ", with: "+")
    }
}

/// Just enough DER to find a certificate's SubjectPublicKeyInfo (RFC 5280 §4.1): Security has
/// no API for its bytes, and the key's external representation is not the SPKI.
private nonisolated enum DERCertificate {
    static func subjectPublicKeyInfo(_ der: Data) -> Data? {
        let bytes = [UInt8](der)
        guard let certificate = element(bytes, at: 0), certificate.tag == 0x30,
              let tbs = element(bytes, at: certificate.content.lowerBound), tbs.tag == 0x30 else { return nil }
        var offset = tbs.content.lowerBound
        // The optional version ([0]), then serial, signature, issuer, validity and subject.
        if let version = element(bytes, at: offset), version.tag == 0xA0 { offset = version.whole.upperBound }
        for _ in 0..<5 {
            guard let skipped = element(bytes, at: offset), skipped.whole.upperBound <= tbs.content.upperBound else {
                return nil
            }
            offset = skipped.whole.upperBound
        }
        guard let spki = element(bytes, at: offset), spki.tag == 0x30,
              spki.whole.upperBound <= tbs.content.upperBound else { return nil }
        return Data(bytes[spki.whole])
    }

    private static func element(_ bytes: [UInt8], at start: Int) -> (tag: UInt8, content: Range<Int>, whole: Range<Int>)? {
        guard start + 2 <= bytes.count else { return nil }
        let tag = bytes[start]
        var offset = start + 1
        var length = Int(bytes[offset])
        offset += 1
        if length & 0x80 != 0 {
            let count = length & 0x7F
            guard (1...4).contains(count), offset + count <= bytes.count else { return nil }
            length = bytes[offset..<offset + count].reduce(0) { $0 << 8 | Int($1) }
            offset += count
        }
        guard offset + length <= bytes.count else { return nil }
        return (tag, offset..<offset + length, start..<offset + length)
    }
}
