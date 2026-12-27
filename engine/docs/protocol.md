# Writing a KoeWire client

Use the [schema README](../../protocol/schema/koewire/README.md) for
[transport](../../protocol/schema/koewire/README.md#transport),
[connection and initialization](../../protocol/schema/koewire/README.md#connection),
[encoding](../../protocol/schema/koewire/README.md#encoding) and
[resynchronization](../../protocol/schema/koewire/README.md#resync).
The [reference](../../protocol/schema/koewire/docs/index.md) lists wire
fields and authorized roles. The rules below cover operations across frames.

## Pairing

Retain the private key for the device certificate presented during TLS.
Complete the normal handshake through `welcome` even if `auth_status`
reports `pairing_required`. For window management see [Pairing](../../protocol/schema/koewire/README.md#pairing).

**During pairing, `authenticated: true` says only that the peer claims to
recognize the client. It proves nothing about the engine.** Even a previously
trusted device must finish the selected pairing method. Never save a
certificate on the strength of this flag.

### Pairing link

A QR code carries the same secret URL as a pasted link. Keep it out of logs.

```text
koecode://pair?h=<hosts>&p=<port>&fp=<fingerprint>&t=<token>&n=<name>&tc=<address>
```

Use URL query encoding (including `+` for space). Escape hosts individually,
leaving commas as separators. Emit `tc` last. Ignore unknown parameters.

| Parameter | Meaning |
|---|---|
| `h` | Direct hosts in dial order on port `p` only. Split on commas, trim spaces and discard empty entries. Empty without a TCP listener. |
| `p` | Decimal TLS port for `h`, 1–65535. Default 8765 when omitted. |
| `fp` | SHA-256 of the engine leaf certificate's DER SubjectPublicKeyInfo, all 32 bytes as 43 canonical unpadded base64url characters. |
| `t` | Nonempty, single-use token for this pairing window. |
| `n` | Optional engine display name. Show it before the user confirms the pairing. |
| `tc` | Optional secret Tailcat address, supplied while remote access is running. Independent of `p`. |

Require a valid `fp`, `t` and at least one host or a valid `tc`. Reject
an invalid port. A malformed `tc` invalidates the entire link, even when
direct hosts are available. A client without tunnel support can use the
direct hosts of a valid link. See the [link vectors](../../protocol/schema/koewire/vectors/pairing-link.json).

Validate `tc` after query decoding. It must be 1–1024 bytes and parse as
a Tailcat address (`tc` followed by unpadded base64url of definite-length
CBOR), with a nonzero server public key and no hybrid handshake.
Use the [address vectors](../../protocol/schema/koewire/vectors/tailcat-address.json).
Resolve numeric region IDs offline against the immutable
[region table](../internal/tailcatnet/link-regions-v1.json), independently
of the working relay map. Only an exact match of the entire region may use
its number. Custom, added or changed regions carry their full description.
Explicit regions take precedence over a number.

Verify `fp` during TLS on every candidate, including the first connection
and resumed handshakes. On mismatch send no client certificate, WebSocket
upgrade, token or application data. Try another candidate. Send
[`pairing.claim`](../../protocol/schema/koewire/docs/rpc/pairing.claim.md)
with `token: t`, `device_name` and `client` only on the
[winning connection](#which-way-first).

### Pairing by PIN

Use the six digits on the LAN. Keep the unverified TLS peer certificate
provisional. Use the same connection for both calls. The client is A and
the engine B in CPACE-X25519-SHA512 (draft-irtf-cfrg-cpace-21).
Binding the exchange to the actual TLS certificates makes confirmation
fail if a proxy substitutes a certificate on either leg.

Quoted values below are ASCII bytes without terminators. `||` concatenates
bytes. `lv_cat` concatenates each argument prefixed by its byte length as
unsigned LEB128. Thus an empty argument contributes one zero byte.
Use MessagePack binary fields or standard base64 in JSON.

```text
PRS = six ASCII digits, including leading zeros
CI  = lv_cat("koecode-p4-pin/1", SHA-256(server DER), SHA-256(client DER))
sid = 16 fresh random bytes chosen by A
ADa = ADb = empty byte string
seed = lv_cat("CPace255", PRS, 111 zero bytes, CI, sid)
```

Each side hashes the complete DER leaf certificates from its own handshake,
server first. B uses the certificate actually served. To derive the common
generator, take the first 32 bytes of SHA-512(seed), clear the top bit of
the last byte and decode little-endian as r modulo 2^255−19. In this field
set v = −486662 / (1 + 2r²), with inverse of zero defined as zero.
Use v if v³ + 486662v² + v is square, otherwise −v − 486662.
Encode this Elligator2 result as g in 32 little-endian bytes.

Each side independently draws a fresh 32-byte random scalar (ya or yb).
Use RFC 7748 X25519 including clamping. Require 32-byte shares and abort
on a low-order share or all-zero product. Keep A before B in the transcript
on both sides.

```text
Ya = X25519(ya, g)
Yb = X25519(yb, g)
K  = X25519(ya, Yb) = X25519(yb, Ya)
ISK = SHA-512(lv_cat("CPace255_ISK", sid, K) || lv_cat(Ya, ADa) || lv_cat(Yb, ADb))
mac_key = SHA-512("CPaceMac" || sid || ISK)
Ta = HMAC-SHA-512(mac_key, lv_cat(Ya, ADa))
Tb = HMAC-SHA-512(mac_key, lv_cat(Yb, ADb))
```

1. A calls [`pairing.pin_exchange`](../../protocol/schema/koewire/docs/rpc/pairing.pin_exchange.md)
   with `sid`, `share: Ya`, `device_name` and `client`. B validates the
   request and returns `share: Yb`. A validates Yb before sending Ta.
2. A calls [`pairing.pin_confirm`](../../protocol/schema/koewire/docs/rpc/pairing.pin_confirm.md)
   with `confirmation: Ta`. B verifies Ta before pairing the TLS client
   certificate and returning `confirmation: Tb`, `device_id`, `engine`
   and `engine_certificate`.
3. A verifies Tb and byte-for-byte equality of `engine_certificate` with
   the server leaf DER seen in TLS. Save nothing if either check fails.

Compare both 64-byte confirmations in constant time. Never transmit or log
the PIN, private scalars, K, ISK or mac_key. Discard exchange secrets after
one attempt. Check intermediate values with the [PIN vectors](../../protocol/schema/koewire/vectors/pairing-pin.json)
(hex in the vector file).

### Completion and errors

After either method succeeds and all checks pass, store the engine pin,
certificate and `device_id` under the verified engine identity. Reconnect
with the same device certificate after the engine closes the connection.

- One connection supports one pending exchange, consumed by one confirmation.
  A second exchange abandons the first and returns `invalid_params`.
  Confirmation without a pending exchange also returns `invalid_params`.
- Invalid sid or share length and low-order Ya return `invalid_params`
  without consuming an attempt. A valid start counts **before** using the
  PIN. Disconnecting, abandoning the exchange or failing confirmation
  leaves the attempt spent.
- The window allows five failures total and three per source IP, including
  pending attempts. Exhausted capacity returns `rate_limited`. Honor
  `retry_after_ms` when supplied. A closed, expired or replaced window,
  including between calls, returns `pairing_closed`.
- Missing TLS certificates, a wrong token or a mismatched Ta give
  `invalid_credentials`. Missing claim token gives `invalid_params`.
  PIN calls through Tailcat give `unauthorized`. A storage failure gives
  `unavailable`. Never downgrade to accepting an unverified peer.

## Connection settings

Follow the schema for [direct settings](../../protocol/schema/koewire/README.md#connections-from-the-local-network)
and [remote settings](../../protocol/schema/koewire/README.md#remote-access).
Read `local_network.status` on connection. Apply the same snapshot rule
to its result, the setter result and `local_network.changed`. If
`addresses` is absent, retain saved routes. Never overwrite the tunnel
address from the direct list. Deduplicate by host and effective port.
For `additional_address` send one host or IP, optionally with a port.
Bracket IPv6 when specifying a port. Treat DNS-SD `_koecode._tcp` results
as candidates only. Apply the [pin check](#pairing-link) to every route.

Treat each patch as atomic. Keep default-on distinct from explicit on.
Remote access can be enabled but `off` with `remote_waiting_for_device`
until pairing starts. Explicit on removes that wait. A rejected relay
change leaves the previous route intact. If a custom relay subsequently
fails, expect retries of that source alone. See [relay sources](../../docs/relay.md).

## Through Tailcat

Keep the engine's address and a stable Curve25519 node key pair. Protect
the private key like the device certificate key. The [remote methods](../../protocol/schema/koewire/README.md#remote-access)
define key encoding, registration, conflicts, address refresh and forwarding.

- Pairing over the tunnel binds its node key to the device. When the window
  closes, unclaimed tunnels are cut. After direct pairing register the key
  over the trusted connection before relying on remote access. Registering
  a replacement retires the device's previous key.
- On rotation or relay replacement reconnect with the saved replacement
  address and unchanged engine pin. Keep the device key. If the old tunnel
  was the only route and the change was missed, pair again or refresh
  over a direct connection.
- For a local `remote.forward`, register the local engine's
  `forward_node_key` on the remote engine after direct pairing. Connect
  to the returned loopback port using the remote engine's pin and the
  app's own device certificate. Request another forward if the listener
  closes.

### Which way first

Start with direct hosts. Start Tailcat immediately if none are available
or all fail, otherwise after 400 ms without a completed `welcome`.
Use the first connection to complete `welcome`, preferring a direct
connection within 150 ms of a tunnel win. Close the other connections.

## Terminals: open on one device

The [stream rules](../../protocol/schema/koewire/README.md#terminals)
apply to every subscription. Distinguish ownership
by device from size control by connection.

- Compare `Session.agent_terminal_open_on` and the subscription or
  `terminal.driver` field `open_on_device` with `welcome.terminal_device`.
  Use `open_on` for display. An absent `open_on_client_id` can mean the
  owner is away. Ownership survives device disconnection and agent restarts.
  Revocation or loss of a CLI connection releases its terminals.
- On selecting a different session send `session.open_view` with the
  device's default `view` (chat on phones, terminal on wide displays).
  The engine applies the last explicit choice for that device and session
  first. Wait for the result or disconnection. Use the returned `view`
  immediately, even before the session patch. A chat selection releases only this device’s
  ownership without saving a new choice.
  Never repeat this call for a returning subview, app restart or reconnect.
- Show agent chat unless this device holds the terminal. Terminal or
  Open here takes it via `terminal.subscribe` with `drive: true` or
  `terminal.drive` at the current size. User typing also takes it.
  Chat sends `terminal.release`, effective only for the owning device,
  even with the agent stopped. Show an explicit choice optimistically
  until acknowledged or disconnected. Never queue a take for reconnect.
- A normal view subscribes with `resume: true` unless taking ownership.
  The newest view connection on the owning device drives. Another view
  there can resume control if it disconnects. With no owner or driver a
  subscriber may drive without taking ownership. With an absent owner
  another device cannot silently take over. Use `driver_client_id`,
  `cols` and `rows` for the current driver and size.
- An image pasted in the terminal of another computer's session goes with
  `terminal.paste_images`: its programs cannot read this device's
  clipboard. Hold what is typed until the answer. When it fails say why
  and drop it, as an Enter would send the message without the image. For
  `unknown_method` say that the engine needs an update.
- Send `terminal.resize` for layout changes. A nondriver's size is kept
  for later. Never take in response to `terminal.driver`. For shell or
  process terminals owned elsewhere, suppress input until Open here.
  Previews omit both `drive` and `resume`, scale the output and send no input.

## The chat's work thread

Use the [chat item and revision rules](../../protocol/schema/koewire/README.md#chat)
for live events and history. Render only supplied data. See [shared cases](../../assets/chat-thread/).

- Treat missing or unknown tool kinds as `other`. Relative locations use
  slash-separated paths under the session folder without `..` segments.
  Outside paths are absolute. Mark partial diffs and truncated output.
  Output is a possibly empty UTF-8 tail of at most 40 lines and 16 KiB.
  Exit code, signal and duration may be absent.
- Replace plan entries as a unit at the original position in that turn.
  Keep separate turns separate. A thought opens without duration and
  closes with duration. Show it folded even when the text is empty.
- Preserve every offered permission option, including unfamiliar kinds.
  Prefer its supplied name, otherwise label it by kind. For questions
  use `question.answer`. Show the selected option and outcome on closure.
- Name the request in every answer with `pending_permission.request_id`. The
  engine makes it and never uses it again. A late answer, or one to another
  request, gives `conflict` and does not reach the agent.
- `option_id` selects
  the exact option and takes precedence over `decision`. Send the matching
  decision too (`allow_once` → `allow`, `allow_always` → `allow_always`,
  either rejection → `deny`). Never infer a broader grant. A decision alone
  selects a matching kind. An unlisted ID or an option on a question gives
  `invalid_params` and leaves the request pending.

## Connection notices and agent failures

Use the [notice table](../../assets/connection-notice/) for close codes,
authentication refusals and silent reconnects. A session block or plan
hold with cause `network` means the agent received no response. A service
error response is `service`. Treat unfamiliar causes as unknown and keep
the engine connection.
