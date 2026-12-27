// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// A push of KoeCode's relay, opened and read: an
/// APNs alert carries an engine's `PushPayload`, a background push its `PushResolved`, both
/// encrypted in `p`. Android's twin is `PushMessage.kt`.
nonisolated enum PushMessage: Equatable, Sendable {
    case alert(PushPayload)
    case resolved(PushResolved)

    static let version: Int64 = 2
    /// Where the relay puts the ciphertext, next to `aps`.
    static let payloadField = "p"

    /// Why a push is dropped; never its content.
    enum Dropped: String, Error, Equatable, Sendable {
        case noPayload = "no_payload"
        case notBase64 = "not_base64"
        case noKeys = "no_keys"
        case undecryptable
        case notJSON = "not_json"
        case unknownVersion = "unknown_version"
        case noID = "no_id"
        case wrongEngine = "wrong_engine"
    }

    var id: String {
        switch self {
        case .alert(let payload): payload.alert.id
        case .resolved(let resolved): resolved.id
        }
    }

    var engineID: String {
        switch self {
        case .alert(let payload): payload.engineID
        case .resolved(let resolved): resolved.engineID
        }
    }

    /// The push `userInfo`, read with `keys`. An alert push (`aps.alert`) carries a payload, a background
    /// one a resolution. The engine it names must be the one whose secret opened it: an engine cannot
    /// write as another, nor one this device is not paired with.
    static func read(_ userInfo: [AnyHashable: Any], keys: any PushKeyStore) throws(Dropped) -> PushMessage {
        guard let text = userInfo[payloadField] as? String else { throw .noPayload }
        guard let body = Data(base64URL: text) else { throw .notBase64 }
        guard let key = keys.existingPrivateKey() else { throw .noKeys }
        let opened: WebPushDecrypter.Opened
        do {
            opened = try WebPushDecrypter.decrypt(body, privateKey: key, auths: keys.auths())
        } catch {
            throw .undecryptable
        }
        let isAlert = (userInfo["aps"] as? [String: Any])?["alert"] != nil
        return try read(opened, alert: isAlert)
    }

    static func read(_ opened: WebPushDecrypter.Opened, alert: Bool) throws(Dropped) -> PushMessage {
        guard let value = try? KoeJSON.read(opened.plaintext) else { throw .notJSON }
        // The version first, so a later one with another shape is told apart from one that is not JSON.
        guard case .int(let version)? = value.mapValue?["v"] else { throw .notJSON }
        guard version == Self.version else { throw .unknownVersion }
        let message: PushMessage
        do {
            message = alert ? .alert(try PushPayload(value: value)) : .resolved(try PushResolved(value: value))
        } catch {
            throw .notJSON
        }
        guard !message.id.isEmpty, !message.engineID.isEmpty else { throw .noID }
        guard message.engineID == opened.engineID else { throw .wrongEngine }
        return message
    }
}
