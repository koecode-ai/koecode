<!--
SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
SPDX-License-Identifier: MIT
-->

# KoeCode push relay contract

The phone registers a destination and passes a permit to each paired engine. Engines send
encrypted alerts and withdrawals. This API is separate from [connection relays](relay.md).

## Account mode

With Pro, register when the token, environment or set of visible engines changes and renew
before permits expire using a fresh [account proof](account.md#entitlement) that grants `push`.
Without a proof, skip registration and omit `relay_permit` from `device.register_push`.
Alerts still arrive over the live connection.

## Requests

Send JSON over HTTPS to the relay URL in [services.json](../assets/pro/services.json).
Use the [signed request format](account.md#signed-requests) and the relay audience.
Limit the body to 96 KiB. Omit unknown fields.

### `POST /v1/register`

Sign with the installation key that owns the proof. For example, an APNs registration sends

```json
{"entitlement":{"kid":"…","payload":"…","sig":"…"},"platform":"apns","environment":"sandbox",
 "token":"a1b2","engines":["<engine fingerprint>"]}
```

- Use `sandbox` or `production` for APNs and a hex token. For `fcm` omit `environment`
  and use the registration token (letters, digits, underscore, colon and hyphen). Tokens take 1–4096 bytes.
- Each fingerprint is the lowercase hex SHA-256 of the SPKI of the engine certificate pinned at pairing.
  Send 1–20 distinct fingerprints per request. Split larger lists, repeating the destination and proof.

HTTP 200 returns an entry for each engine in request order.

```json
{"permits":[{"engine":"<engine fingerprint>","permit":{"kid":"…","payload":"…","sig":"…"},"expires_at":1795000000}]}
```

## Permit

Pass each signed `permit` unchanged as JSON text in that engine's `device.register_push.relay_permit`
(maximum 8192 bytes). Each registration replaces the previous one, including the permit.
Keep the permit opaque. It belongs to one engine, installation and destination. Use `expires_at`
(Unix seconds, no later than proof expiry) to schedule renewal. Only the phone renews it.

### `POST /v1/send`

Sign with the engine identity key. Use `alert` to show and `resolved` to clear.
Send 1–20 items of the same kind, one per destination, without a token or account proof.

```json
{"kind":"alert","items":[{"permit":{"kid":"…","payload":"…","sig":"…"},"payload":"<base64url ciphertext>"}]}
```

HTTP 200 returns one result per item in order, for example `{"results":[{"result":"sent"}]}`.

## Results and what the engine does

| `result` | Action |
|---|---|
| `sent` | Stop. Provider acceptance does not guarantee delivery. |
| `unregistered` | Drop the registration and permit. Wait for a new token from the device. |
| `invalid_permit` | Drop only the permit. Wait for the phone to provide a replacement. |
| `rejected` | Keep the registration and discard this item. |
| `failed` | Retry only with `retryable: true` while the alert matters. Honor `retry_after` in seconds up to one minute, otherwise double the delay from 5 seconds. Make at most three attempts. |

## Request errors

A failed request has no item results. Read the [error envelope](account.md#errors).
Classify registration failures by HTTP status even when the response body is unavailable.

| Status | Error | Action |
|---|---|---|
| 400 | `bad_request` | Correct the fields or encoding. |
| 401 | `unauthorized`, `bad_signature` | Check the key, audience and signature. |
| 401 | `clock_skew`, `replayed` | Sign once more with a new nonce, correcting the clock from `server_time` on skew. |
| 403 | `not_entitled` | Wait for a new proof. Possible reasons are `missing`, `invalid`, `expired`, `not_bound` and `no_feature`. |
| 404, 405 | `not_found`, `method_not_allowed` | Correct the route or method. |
| 413 | `too_large` | Split the batch or reduce the payload. |
| 429, 503 | `rate_limited`, `unavailable` | Wait at least `retry_after` seconds or the delay in `Retry-After`. |
| 500 | `internal` | Back off before retrying. |

For timeouts and other 5xx responses, retry later. Do not repeat an unchanged refusal.
Older engines that try to register without a phone proof receive `403 not_entitled`.
Their connected apps still receive alerts. Upgrade the engine to accept the phone's permits.

## Payload encryption

Each item's `payload` is encrypted by the engine to **that device's keys** with Web Push message encryption
([RFC 8291](https://www.rfc-editor.org/rfc/rfc8291)), content coding `aes128gcm`
([RFC 8188](https://www.rfc-editor.org/rfc/rfc8188)), and written as **unpadded base64url**:

- The app creates, per install, a P-256 key pair and a 16-byte random auth secret, keeps the private key, and gives
  the engine the public key and the secret when it registers its push channel.
- The engine follows RFC 8291 §3.4: a fresh ephemeral P-256 key pair and a fresh 16-byte salt per message, ECDH
  with the device key, HKDF with the auth secret, then one `aes128gcm` record. The header is the salt, `rs` (4096),
  `idlen` = 65 and the ephemeral public key (uncompressed, `0x04` first) as the key id.
- Limit the ciphertext to 2 KiB before base64url encoding. Use the same alert ID for
  delivery over the connection, push and withdrawal.

**KoeWire mapping.** KoeWire already carries these keys: [`PushKeys`](../protocol/schema/koewire/docs/defs/PushKeys.md)
`{p256dh, auth}`, both base64url, are the device's P-256 public key and auth secret, sent with
`device.register_push`. The provider `fcm` takes the FCM registration token as `token` and `keys`, and the engine
announces it with the capability `push_relay`. The plaintext is
[`PushPayload`](../protocol/schema/koewire/docs/defs/PushPayload.md) (and
[`PushResolved`](../protocol/schema/koewire/docs/defs/PushResolved.md) for `resolved`). The iPhone and iPad send
`keys` for `apns` as well, with the APNs environment of the token: `development` maps to the relay's `sandbox`,
`production` to `production`. In account mode the phone also hands each engine its permit, in `relay_permit`
([Account mode](#account-mode)).

## Push shapes

What the device receives. The ciphertext arrives unchanged in `p`; no engine text is ever in clear.

**APNs alert**

```json
{"aps": {"alert": {"loc-key": "push_alert_fallback"}, "mutable-content": 1}, "p": "<ciphertext>"}
```

The app's notification service extension decrypts `p` and replaces the content. If it cannot (a payload it cannot
decrypt, an extension that crashes or runs out of time), iOS shows the app's localized string for the fixed key
`push_alert_fallback`, so the app must ship that key in every language.

Without Apple's notification filtering entitlement, even a duplicate or unreadable alert may show
the fallback. With filtering, suppress duplicates and unreadable alerts.

**APNs withdrawal**

```json
{"aps": {"content-available": 1}, "p": "<ciphertext>"}
```

**FCM**

Read the data fields `k` (`alert` or `resolved`) and `p` (ciphertext).
The app handles display and withdrawal itself.

## Duplicates

The same ciphertext may reach a device more than once: an engine retry after a timeout whose push did go through,
a replay inside the skew window, or the provider's own redelivery. The app
drops a payload whose `id` it already showed or cleared (on iOS, only once it has the filtering entitlement; see
[Push shapes](#push-shapes)). A `resolved` push for an alert the device never got does
nothing.
