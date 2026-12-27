// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
@testable import KoeCode

/// The engine's side of RFC 8291 for the push tests, as `engine/internal/webpush` writes it: one
/// `aes128gcm` record to the device's key and one engine's secret.
enum WebPushTestEncrypter {
    static func encrypt(_ plaintext: Data, to receiver: P256.KeyAgreement.PublicKey, auth: Data,
                        sender: P256.KeyAgreement.PrivateKey = P256.KeyAgreement.PrivateKey(),
                        salt: Data = Data((0..<16).map { _ in .random(in: 0...255) }),
                        padding: Data = Data([0x02])) -> Data {
        let shared = try! sender.sharedSecretFromKeyAgreement(with: receiver)
        let ecdh = shared.withUnsafeBytes { Data($0) }
        let senderKey = sender.publicKey.x963Representation
        let (key, nonce) = WebPushDecrypter.keys(ecdh: ecdh, auth: auth, salt: salt,
                                                 receiverKey: receiver.x963Representation, senderKey: senderKey)
        let sealed = try! AES.GCM.seal(plaintext + padding, using: key, nonce: AES.GCM.Nonce(data: nonce))
        let record = sealed.ciphertext + sealed.tag
        var header = salt
        header.append(contentsOf: [0, 0, 0x10, 0])
        header.append(UInt8(senderKey.count))
        return header + senderKey + record
    }
}

/// A device's keys with paired engines, and the pushes an engine would send it.
struct PushTestDevice {
    let keys = InMemoryPushKeyStore()

    init(engines: [String: String] = ["engine-a": "Estudio"]) {
        _ = keys.privateKey()
        for (id, name) in engines { _ = keys.auth(for: id, name: name) }
    }

    /// `json` encrypted by `engineID` with its secret on this device.
    func payload(_ json: String, from engineID: String) -> String {
        let secret = keys.engines()[engineID]!.auth
        return WebPushTestEncrypter.encrypt(Data(json.utf8), to: keys.existingPrivateKey()!.publicKey, auth: secret)
            .base64URLEncoded
    }

    /// An alert push as APNs hands it to the extension.
    func alert(_ json: String, from engineID: String = "engine-a") -> [AnyHashable: Any] {
        ["aps": ["alert": ["loc-key": "push_alert_fallback"], "mutable-content": 1],
         "p": payload(json, from: engineID)]
    }

    /// A `resolved` background push as APNs hands it to the app.
    func resolved(_ json: String, from engineID: String = "engine-a") -> [AnyHashable: Any] {
        ["aps": ["content-available": 1], "p": payload(json, from: engineID)]
    }
}

/// The `PushPayload` JSON an engine writes.
func pushPayloadJSON(id: String = "al-1", engine: String = "engine-a", reason: String = "question",
                     body: String = #"{"code":"alert_question","args":{"question":"Which port?"},"text":"Asks: Which port?"}"#,
                     session: String? = nil, version: Int = 2) -> String {
    var alert = [#""id":"\#(id)""#, #""family":"needs_you""#, #""reason":"\#(reason)""#,
                 #""title":{"code":"push_title","args":{"title":"Build"},"text":"Build"}"#,
                 #""body":\#(body)"#, #""since":1764400000000"#]
    if let session { alert.append(#""session_id":"\#(session)""#) }
    return #"{"v":\#(version),"engine_id":"\#(engine)","alert":{"# + alert.joined(separator: ",") + "}}"
}

/// An engine's alert as `alert.upsert` and a push carry it.
func testAlert(id: String = "al-1", reason: AlertReason = .question, family: AlertFamily = .needsYou,
               title: String = "Build",
               body: TextType = TextType(code: "alert_question", args: ["question": .string("Which port?")],
                                         text: "Asks: Which port?"),
               session: String? = "s-1") -> Alert {
    Alert(id: id, family: family, reason: reason,
          title: TextType(code: "push_title", args: ["title": .string(title)], text: title),
          body: body, since: 0, sessionID: session)
}
