<!--
SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
SPDX-License-Identifier: MIT
-->

# KoeCode Pro contract

The client uses the URLs, audiences and trusted keys in [services.json](../assets/pro/services.json).
Times are Unix seconds. A fingerprint is the lowercase hexadecimal SHA-256 of the public key's SPKI DER.
See [signed](../assets/signed/) for the codecs and [the push contract](push.md) for registration and delivery.

## Signed objects

Every object the service signs travels as an **envelope** (JSON):

```json
{"kid":"135547a67a1c85f0","payload":"<standard base64 of the payload bytes>","sig":"<standard base64, 64 bytes>"}
```

The signature is Ed25519 over these exact bytes (`signed.SignedBytes`):

```text
"KoeCode signed object v1" 0x00  type  0x00  kid  0x00  payload
```

- Use `koecode.entitlement.v1` for an account proof. Always verify against the expected type.
  [Push permits](push.md#permit) are opaque to both the app and the engine.
- `payload` is the JSON exactly as issued. There is no canonical JSON: verifiers check the signature over the
  received bytes, then parse those same bytes. Never re-serialize a payload.
- Every payload carries the header fields `v` (always `1`), `typ` (equal to `type`), `iat` and `exp`.

**Verification** (`signed.Verifier.Verify`), in this order; stop at the first failure:

1. The envelope is JSON with a non-empty `kid`, a non-empty `payload` and a 64-byte `sig` → else `ErrMalformed`.
2. `kid` is one of the published keys the consumer trusts → else `ErrUnknownKey`.
3. The signature verifies over `SignedBytes(expected type, kid, payload)` → else `ErrBadSignature`.
4. The payload is a JSON object with `v == 1` → else `ErrMalformed`; `typ` equals the expected type → else
   `ErrWrongType`; `exp > iat` → else `ErrMalformed`.
5. **Skew**: `iat <= now + skew` (default 5 minutes) → else `ErrNotYetValid`.
6. The payload decodes into the object's fields → else `ErrMalformed`.
7. An app requires `now < exp`. Never use an expired proof to unlock features.

## Entitlement

Type `koecode.entitlement.v1`. Payload fields (`signed.Entitlement`):

| Field | Type | Meaning |
|---|---|---|
| `v` | int | Version, `1`. |
| `typ` | string | `koecode.entitlement.v1`. |
| `iat` | int | Issued at. |
| `exp` | int | Expires at. |
| `identity` | string | Fingerprint of the bound identity key (64 lower-case hex). |
| `engine_id` | string | UUID from the first 16 fingerprint bytes with version 8 and RFC 9562 variant, uppercase (`signed.EngineIDOf`). |
| `kind` | string | App proofs require `paid`, including during a subscription trial. |
| `features` | string[] | Check `multi_engine` or `push` for the corresponding feature. Ignore unknown names. |

Check the fingerprint against the installation key and the derived `engine_id` against that fingerprint.
Use the [shared verification cases](../assets/pro/proof-cases.json) to check these decisions.

## Signed requests

Apps sign account requests and push registrations. Engines sign push sends with their identity key. Four
headers carry the signature:

| Header | Value |
|---|---|
| `KoeCode-Identity` | Standard base64 of the identity public key, SPKI DER, canonical encoding (65-byte uncompressed point). |
| `KoeCode-Timestamp` | Unix seconds, decimal, digits only. |
| `KoeCode-Nonce` | 22–64 characters of `[A-Za-z0-9_-]` carrying at least 128 random bits (the engine sends 16 random bytes in base64url without padding). |
| `KoeCode-Signature` | Standard base64 of the ASN.1 DER ECDSA P-256 signature over SHA-256 of the string below. |

The signed string (`signed.RequestString`), lines separated by `\n`, no trailing newline:

```text
KoeCode signed request v1
<audience>
<METHOD, upper case>
<escaped path>[?<raw query>]
<hex SHA-256 of the exact body bytes; of the empty string when there is no body>
<timestamp, as in the header>
<nonce, as in the header>
<fingerprint, 64 lower-case hex>
```

Use the escaped path and unmodified query as sent. Select the audience of the destination service.
Use a fresh nonce and sign again for every retry. Keep the timestamp within five minutes of service time.

## Sign-in, for an app

Each installation generates and protects its own P-256 key. Sign every app call with that key.
Start a login with an email and platform. Finish on the same installation with the six-digit code.
A desktop submits the same email at finish. Only successful verification can create an account.
Phones can only join existing accounts. The start response never reveals whether an account exists.
Keep the key in secure device storage. There is no session cookie or bearer token.

At the five-installation limit a desktop can retry finish with the same code and a listed
`replace_device_id` before expiry. A stale selection returns `not_found` without consuming the code.
Engines never count. An inactive installation may lose its slot after 30 days.
On `not_signed_in`, request a new sign-in. Logout is idempotent. Logout everywhere also ends web sessions.

**The account answer**, from `POST /v1/app/account` and a successful finish:

```json
{"email":"you@example.com","pro":true,"renews_at":1797000000,"ends_at":null,"proof":{"kid":"…","payload":"…","sig":"…"},
 "devices":[{"id":"<fingerprint hex>","platform":"ios","label":"Ana's iPhone","last_active":1795000000,"this":true}],
 "server_time":1795000000}
```

- `email` is the address of the person whose membership added the installation; it goes only to the caller.
- `pro` describes the subscription. Only a verified proof grants features.
- `subscription_state` is for display. It can be `trialing` (with `trial_ends_at`), `active`,
  `canceling` (with `ends_at`, even during a trial), `ended` or `never`. The plan key `plan`
  and previous subscription end `ended_at` are optional. Trial eligibility is separate.
- Computers may receive `next_charge`, an estimate in minor units such as `{"amount":2876,"currency":"usd"}`.
- `renews_at` is the end of the current period when the subscription renews; `ends_at` is the scheduled end when it is set to
  cancel. One of them is set with Pro; both are `null` without.
- `proof`, present only when `pro` is true, is a paid [entitlement](#entitlement) (`koecode.entitlement.v1`)
  bound to the caller's fingerprint (`identity`), with the plan's features (`multi_engine` among them), lasting at
  most 72 hours and carrying no account id. The app verifies it with pinned public keys.
  If the service is unreachable, keep the last verified proof until expiry. The rule, its verdicts and the app's five states (`signed_out`, `pro`, `no_pro`, `unreachable`,
  `clock_wrong`) are the shared tables of [`assets/pro`](../assets/pro/README.md), which every app's tests read.
- `devices` are the account's app installations, never its engines; `this` marks the caller. `last_active` is when
  the installation was last active (Unix seconds).
- `server_time` is the service's clock (Unix seconds), so that an app whose clock runs ahead of a fresh proof can
  tell the person their date is wrong instead of saying they have no Pro.

Only computers receive `trial_available` and may request prices, checkout and portal links.
Prices use minor currency units. A first subscription can include a 14-day trial with a card.
Accept only HTTPS URLs on port 443 without user information, with exact host `checkout.stripe.com`
for checkout or `billing.stripe.com` for the portal. Poll account with increasing delays until Pro
appears or checkout expires.

## Errors

For example, a rejected proof has this shape.

```json
{"error":{"code":"not_entitled","message":"Proof expired.","reason":"expired"}}
```

`message` is English for logs, not for users: clients map `code` (and `reason`) to their own localized text, and
handle a code or reason they do not know as a generic failure.
On `clock_skew` retry once with the offset from `server_time`. On `replayed` sign again.
For `rate_limited` wait `retry_after` seconds (also in `Retry-After`).
On `stripe_unavailable` (502) retry later. An `installation_limit` (409) response includes `limit` and `devices`. A refused proof may include `reason`.

## Consumers

### App

Use a [signed request](#signed-requests) with the account audience for every call.
Common errors are `unauthorized`, `bad_signature`, `clock_skew`, `replayed`, `rate_limited` and `internal`.

| Call | Request | Response | Errors |
|---|---|---|---|
| `POST /v1/app/login/start` | `{"email":"you@example.com","platform":"ios","label":"optional, ≤ 64 chars","locale":"optional"}` (`platform`: `macos`, `ios`, `ipados`, `android`, `linux` or `windows`) | 200 `{"expires_at":…}`, the same for every address | `bad_request` (address malformed, unknown platform, label over 64 characters) |
| `POST /v1/app/login/finish` | `{"code":"123456","email":"the address signed in with (macos, linux, windows)","replace_device_id":"optional installation id"}` | 200 `{"account":<the account answer>}` (signed in, or already in that account; a new address's account opened on a desktop) | `bad_request`, `code_wrong_or_expired` (also a desktop's `email` that is not the attempt's address), `already_attached`, `not_found` (replacement), `installation_limit` (+`limit`, `devices`), `stripe_unavailable` (opening an account) |
| `POST /v1/app/account` | none | 200 the account answer | `not_signed_in` |
| `POST /v1/app/devices/remove` | `{"device_id":"<fingerprint hex>"}` | 204 | `bad_request`, `not_signed_in`, `not_found` (an engine's id, another account's installation, an unknown id) |
| `POST /v1/app/logout` | none | 204, also when already signed out | — |
| `POST /v1/app/logout/all` | none | 204; every installation the person added and every web session of the person ended | `not_signed_in` |
| `POST /v1/app/prices` | none | 200 `{"options":[{"currency":"eur","tax":"inclusive","plans":[{"key":"monthly","interval":"month","amount":399},{"key":"yearly","interval":"year","amount":3499}]}]}` (example, tax can also be `exclusive`) | `not_signed_in`, `not_offered`, `stripe_unavailable` |
| `POST /v1/app/checkout` | `{"plan":"monthly","locale":"optional"}` | 200 `{"url":"https://checkout.stripe.com/…","expires_at":…}` | `bad_request` (no plan), `not_signed_in`, `not_offered`, `unknown_plan`, `already_entitled`, `stripe_unavailable` |
| `POST /v1/app/portal` | none | 200 `{"url":"https://billing.stripe.com/…"}` | `not_signed_in`, `not_offered`, `stripe_unavailable` |

An app verifies every proof with the published keys before it trusts it, as [`assets/pro`](../assets/pro/README.md)
says, and stores its key and nothing else of the session. On `clock_skew` it retries once with the corrected time.
No app holds a secret of the service, and none logs the address, a code or its key.
