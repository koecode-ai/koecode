// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The lock on several engines: which of the paired engines
// an app shows and connects. The one decision; the connections, the engine lists and the session lists
// all read the registry's `visibleMacs`, which is this function over the stored pairings.

import Foundation

enum ProEngines {
    /// Which engine an app keeps without Pro.
    nonisolated enum Home: Equatable, Sendable {
        /// The machine's own engine (`MacEngines.localKey`), which is not in the registry of paired
        /// engines: no paired engine is shown.
        case ownEngine
        /// The earliest-paired of the pairings the app keeps (iPhone, iPad).
        case firstPaired

        static var thisDevice: Home {
            #if os(macOS)
            .ownEngine
            #else
            .firstPaired
            #endif
        }
    }

    /// The paired engines shown and connected. With Pro every one; otherwise, as if only one were
    /// paired: none of the registry on the Mac (its own engine is shown apart), and on a phone the one
    /// with the earliest `addedAt`, ties by the stored order. The pairings left out stay stored.
    static func visibleEngines(_ pairings: [PairedMac], state: ProState,
                               home: Home = .thisDevice) -> [PairedMac] {
        if state == .pro { return pairings }
        switch home {
        case .ownEngine:
            return []
        case .firstPaired:
            // `min(by:)` keeps the first of equal elements, so ties go to the stored order.
            return pairings.min { $0.addedAt < $1.addedAt }.map { [$0] } ?? []
        }
    }

    /// Whether a pairing may begin: always with Pro; otherwise only while no engine is shown (a phone's
    /// first pairing) or to pair the shown one again. The Mac always shows its own engine, so without
    /// Pro it pairs no other.
    static func allowsPairing(_ pairings: [PairedMac], state: ProState, repairing: UUID?,
                              home: Home = .thisDevice) -> Bool {
        guard state != .pro else { return true }
        let shown = visibleEngines(pairings, state: state, home: home)
        if let repairing, shown.contains(where: { $0.id == repairing }) { return true }
        return home == .firstPaired && shown.isEmpty
    }

    /// The pairings out of view: every one `visibleEngines` leaves out, in the stored order. They stay
    /// paired, and the engine lists show them as needing Pro, so that none disappears without a trace.
    static func hiddenEngines(_ pairings: [PairedMac], state: ProState, home: Home = .thisDevice) -> [PairedMac] {
        let shown = Set(visibleEngines(pairings, state: state, home: home).map(\.id))
        return pairings.filter { !shown.contains($0.id) }
    }

    /// The notice of engines out of view: shown whenever an engine is hidden that it has not told of yet
    /// (`told`, the engines it told of while they stayed hidden), whatever hid it: Pro ended, signing out,
    /// or engines paired before the lock existed. An engine that comes back into view leaves `told`, so
    /// hiding it again tells again. The states that say nothing about the subscription (`unreachable`,
    /// `clock_wrong`) hide the engines but change nothing here. The new `told`, and whether to show it.
    static func hiddenNotice(told: Set<UUID>, hidden: Set<UUID>, state: ProState) -> (told: Set<UUID>, notice: Bool) {
        switch state {
        case .unreachable, .clockWrong:
            return (told, false)
        case .pro, .noPro, .signedOut:
            return hidden.isSubset(of: told) ? (told.intersection(hidden), false) : (hidden, true)
        }
    }
}

extension ProEngines {
    /// What a connection sync does to follow the shown engines: it closes only those that left the set
    /// and opens only those that entered it, `first` (the active one) first. An engine shown before and
    /// after is not part of the change, so no transition closes it or drops every connection.
    static func connectionChanges(connected: Set<UUID>, visible: [UUID],
                                  first: UUID? = nil) -> (close: [UUID], open: [UUID]) {
        let shown = Set(visible)
        let close = connected.subtracting(shown).sorted { $0.uuidString < $1.uuidString }
        let entering = visible.filter { !connected.contains($0) }
        let open = entering.filter { $0 == first } + entering.filter { $0 != first }
        return (close, open)
    }

    /// What the push registrar registers with the relay: the proof while the account has Pro, and the
    /// fingerprint of each shown engine, from the certificate pinned at pairing (`certificates`, by
    /// paired entry id). An engine with no pinned certificate gets no permit.
    static func pushAccount(proof: String?, shown: [PairedMac], certificates: [UUID: Data]) -> PushRegistrar.Account {
        var engines: [UUID: String] = [:]
        for mac in shown {
            if let der = certificates[mac.id], let fingerprint = PairingLink.spkiFingerprint(ofCertificateDER: der) {
                engines[mac.id] = fingerprint
            }
        }
        return PushRegistrar.Account(proof: proof, engines: engines)
    }
}
