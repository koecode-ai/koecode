// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Darwin
import Foundation

/// Whether a URL's host names the computer it runs on, whatever its textual form. A server
/// "on localhost" of an engine's page is on the engine's computer, never on the device that
/// opens it, so a client with a remote engine sends it through that engine's loopback tunnel
/// (always as `CONNECT localhost:<p>`; the engine decides what it admits) and never loads it
/// directly. This decides "tunnel or direct", not a host to rewrite to. A short list of
/// spellings would let `127.1`, `127.0.0.2`, `localhost.` or `[::ffff:127.0.0.1]` through to
/// the device's own servers.
nonisolated enum LoopbackHost {
    /// `localhost` and its subdomains (browsers resolve them to loopback), any address of
    /// 127.0.0.0/8 in the forms `inet_aton` takes (`127.1`, `0x7f.1`, `2130706433`), the
    /// unspecified addresses `0.0.0.0` and `::`, `::1`, and IPv4-mapped loopback. Brackets, a
    /// trailing dot and case do not matter.
    static func isLoopback(_ host: String) -> Bool {
        var name = host.lowercased()
        if name.hasPrefix("["), name.hasSuffix("]") { name = String(name.dropFirst().dropLast()) }
        while name.hasSuffix(".") { name.removeLast() }
        guard !name.isEmpty else { return false }
        if name == "localhost" || name.hasSuffix(".localhost") { return true }
        if name.contains(":") { return isLoopbackIPv6(name) }
        // `inet_aton` reads a hostname with letters as an error; one that is all digits and
        // dots (or hex parts) is an address, which is how a browser reads it too.
        var address = in_addr()
        guard inet_aton(name, &address) == 1 else { return false }
        return isLoopbackIPv4(UInt32(bigEndian: address.s_addr))
    }

    /// The URL a device with a port mirror loads for an agent's URL of the engine's computer.
    /// `localhost`, its subdomains, `127.0.0.1` and `[::1]` stay as they are: the mirror listens
    /// on `127.0.0.1` and `::1`, and WebKit takes `*.localhost` there. Any other loopback form
    /// (`0.0.0.0`, `[::]`, `127.0.0.2`, `127.1`, `[::ffff:127.0.0.1]`…) would reach nothing the
    /// mirror holds, and WebKit blocks `0.0.0.0`, so it becomes `localhost` with the same port,
    /// path, query and fragment. Any other URL is returned unchanged.
    static func mirrorable(_ url: URL) -> URL {
        guard let scheme = url.scheme?.lowercased(), scheme == "http" || scheme == "https",
              var components = URLComponents(url: url, resolvingAgainstBaseURL: false),
              let host = components.host, isLoopback(host) else { return url }
        let name = bare(host.lowercased())
        if name == "localhost" || name == "127.0.0.1" || name == "::1" || name.hasSuffix(".localhost") {
            return url
        }
        components.host = "localhost"
        return components.url ?? url
    }

    /// The host as it goes into a URL: an IPv6 address in brackets.
    static func urlHost(_ host: String) -> String {
        host.contains(":") && !host.hasPrefix("[") ? "[\(host)]" : host
    }

    /// A host without the brackets of an IPv6 address.
    static func bare(_ host: String) -> String {
        host.hasPrefix("[") && host.hasSuffix("]") ? String(host.dropFirst().dropLast()) : host
    }

    private static func isLoopbackIPv4(_ address: UInt32) -> Bool {
        address >> 24 == 127 || address == 0
    }

    private static func isLoopbackIPv6(_ host: String) -> Bool {
        // A zone (`::1%lo0`) does not change the address.
        let address = host.split(separator: "%", maxSplits: 1).first.map(String.init) ?? host
        var raw = in6_addr()
        guard inet_pton(AF_INET6, address, &raw) == 1 else { return false }
        let bytes = withUnsafeBytes(of: &raw) { Array($0) }
        let firstTen = bytes[0..<10].allSatisfy { $0 == 0 }
        // `::` and `::1`.
        if firstTen, bytes[10] == 0, bytes[11] == 0, bytes[12..<15].allSatisfy({ $0 == 0 }), bytes[15] <= 1 {
            return true
        }
        // `::ffff:a.b.c.d`, IPv4-mapped.
        guard firstTen, bytes[10] == 0xff, bytes[11] == 0xff else { return false }
        let ipv4 = bytes[12..<16].reduce(UInt32(0)) { $0 << 8 | UInt32($1) }
        return isLoopbackIPv4(ipv4)
    }
}
