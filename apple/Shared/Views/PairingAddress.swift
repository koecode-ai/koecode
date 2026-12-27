// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

enum PairingAddress {
    static func parse(_ text: String) -> EngineTCPEndpoint? {
        let input = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !input.isEmpty, !input.hasSuffix(":") || input.hasSuffix("::"),
              !input.contains(where: { $0.isWhitespace || "/?#@".contains($0) }) else { return nil }
        let ipv6 = input.filter { $0 == ":" }.count > 1 && !input.hasPrefix("[")
        let authority = ipv6 ? "[\(input)]" : input
        guard let parts = URLComponents(string: "tcp://" + authority),
              let host = parts.host, !host.isEmpty,
              let port = UInt16(exactly: parts.port ?? Int(PairingLink.defaultPort)), port > 0 else { return nil }
        return EngineTCPEndpoint(host: host.trimmingCharacters(in: CharacterSet(charactersIn: "[]")), port: port)
    }
}

/// Only a link tells us which routes the computer offers. A manually entered
/// address failing does not tell us whether the tunnel is enabled.
enum WelcomePairingIssue: Equatable {
    case invalid, expired, localOnly, connection, other(EnginePairingError)

    init(_ error: EnginePairingError, localDenied: Bool, link: PairingLink?) {
        switch error {
        case .invalidLink: self = .invalid
        case .linkUsed, .pairingClosed: self = .expired
        case .unreachable where localDenied && link != nil && link?.tailcat == nil: self = .localOnly
        case .unreachable, .failed: self = .connection
        default: self = .other(error)
        }
    }

    var presentation: (icon: String, title: String, detail: String) {
        switch self {
        case .invalid: ("link", L10n.welcomeErrorLink, L10n.welcomeErrorLinkHint)
        case .expired: ("clock", L10n.welcomeErrorExpired, L10n.welcomeErrorExpiredHint)
        case .localOnly: ("wifi.slash", L10n.welcomeErrorConnect, L10n.welcomeErrorLocal)
        case .connection: ("wifi.slash", L10n.welcomeErrorConnect, L10n.welcomeErrorConnectHint)
        case .other(let error): ("wifi.slash", L10n.welcomeErrorConnect, error.message)
        }
    }
}

#if DEBUG
/// View fixtures only. No transport is opened and no credentials are saved.
struct PairingScene {
    let name: String
    var phase: EnginePairingFlow.Phase {
        switch name {
        case "pin", "wrong": .awaitingPin
        case "connecting": .connecting
        case "failed": .failed(.unreachable)
        case "identity": .failed(.identityLost)
        case "success": .success
        case "limit": .failed(.severalEnginesArePro)
        default: .idle
        }
    }

    var link: PairingLink? {
        guard name == "link" else { return nil }
        return PairingLink(hosts: ["studio.local"], fingerprint: String(repeating: "ab", count: 32),
                           token: "demo", name: "Estudio", tailcat: nil)
    }
}
#endif
