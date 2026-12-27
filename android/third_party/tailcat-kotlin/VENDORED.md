# Vendored: tailcat-kotlin

The Tailcat client: a WireGuard tunnel in user space with NAT traversal and DERP relays as fallback. The
app reaches its engine through it from any network, with our own TLS 1.3 and mTLS inside the tunnel. This
is a pinned fork, not a dependency: it builds from this folder and nowhere else.

| | |
|---|---|
| Origin | <https://github.com/slopus/tailcat-kotlin> |
| Commit | `705a8682c5ff954b8758f8fa9d91168e9d4612d1` (2026-11-14) |
| Copied on | 2026-11-19 |
| Upstream reviewed | 2026-12-26: upstream's `main` is still `705a8682`, nothing to adopt; it covers none of our changes |
| License | BSD-3-Clause ([`LICENSE`](LICENSE)): Tailscale Inc & contributors, slopus & contributors |
| Gradle project | `:tailcat-kotlin` (`settings.gradle.kts`), a dependency of `:core:connection` |

## Why a fork

- **No Maven artifact.** Upstream publishes nothing; a local Maven folder (`-PtailcatRepo`) or `mavenLocal`
  would make the build depend on a machine.
- **Young code.** A month old and two authors. Its cryptography, parsers and memory use must be reviewed and
  hardened before the app ships it, and those changes live here.
- **Pinned.** Updating is a deliberate copy of a newer commit, with the local changes below applied again.

## What was copied

Upstream's multiplatform layout is kept, so a diff against the origin stays readable:

- `src/commonMain`, `src/jvmAndAndroidMain`: the library;
- `src/commonTest`, `src/jvmTest`: its tests (they run in the project's `test` step);
- `LICENSE`, `README.md` (with a note of ours at the top, saying that its build steps are upstream's),
  `Documentation/Architecture.md`, `Documentation/Verification.md`.

Left out: the Linux native target (`src/linuxMain`, `src/linuxTest`, `src/nativeInterop`), the Android
instrumented harness (`src/androidMain`, `src/androidInstrumentedTest`), `examples/`, the command-line check
(`src/commonMain/kotlin/io/tailcat/check`), the benchmark (`src/jvmAndAndroidMain/kotlin/io/tailcat/benchmark`,
`Documentation/Benchmark.md`) and upstream's Gradle wrapper and build files.

## Build

`build.gradle.kts` is ours. The Kotlin multiplatform plugin with the JVM target only, Java 17: Android uses
the JVM jar like any other JVM library (`minSdk` 31). No repositories are added; the plugin version comes
from the project's catalog (`gradle/libs.versions.toml`).

The live tests (a local relay, TLS servers) return early unless their variables are set
(`TAILCAT_LOCAL_RELAY_PORT`, `TAILCAT_PLATFORM_*`): the `test` step needs no
network.

## Configuration

The engine chooses the relay. The app supplies only the Tailcat address, device key and timeout.
There is no Gradle relay setting.

## Local changes

Every changed or new file of ours carries a `// Local change` comment or our copyright line.

- **Advertised region only.** `DerpMap.kt` has no default URL. Only an explicitly configured embedded
  server can fetch a map. `Tailcat.kt` validates one embedded region before opening sockets and never
  expands an id, uses a cached map or retries against a refreshed map. Keep this restriction when updating.
  `DerpMapTest` and `RelayFirstSessionTest.advertisedRelayOnly` replace the default-map live test and
  cached-map retry cases with offline configuration checks and counted requests against local fixtures.

1. **Relays without certificate checks only in tests.** Upstream lets an address (CBOR key `x`) or a DERP
   map (`InsecureForTests`) mark a relay whose TLS certificate is not verified, for local test relays. An
   address is shared through a QR code, so a crafted one could have turned the relay's TLS off. Now
   `InsecureRelayTrust.enabledForTests` (internal, off by default, never set by the app) must also be on:
   the flag is dropped when parsing addresses and maps (`Address.kt`, `DerpMap.kt`), and checked again where
   the relay connection is made (`Derp.kt`, `PlatformJvm.kt`). Test: `InsecureRelayTrustTest`.
2. **The platform's cryptography.** Upstream wrote every primitive by hand in one file. Now
   `crypto/TailcatCrypto.kt` calls BouncyCastle's light-weight API (`bcprov`, already in the app for its
   certificates; the catalog's `bouncycastle` version) for everything it has, and keeps only HChaCha20 and
   HSalsa20, audited below. New dependency: `bcprov` in `commonMain` (the only target is the JVM). Tests:
   `CryptoVectorsTest`, next to upstream's `CryptoTest`.

3. **Memory limits and fuzzing.** Every length a relay, a peer or an address declares is checked against a
   limit before anything is allocated for it, the receive queues have byte budgets as well as counts, and the
   IP stack has one budget for all its flows. The limits are named in `Limits.kt` and listed under "Memory
   limits"; the fuzz targets and the corpus are under "Fuzzing". Files: `Limits.kt`, `Cbor.kt`, `Derp.kt`
   (`readDerpFrame`, shared with `DerpHandshake.kt`), `NetworkTransport.kt`, `Tailcat.kt`,
   `wireguard/WireGuard.kt`, `stack/IPStack.kt`. Tests: `HostilePeerTest`, `FuzzTest`.
4. **The common address corpus as fuzz seeds.** KoeCode keeps one corpus of malformed `tc` addresses for
   every client (`protocol/schema/koewire/vectors/tailcat-address.json`). `build.gradle.kts` passes its path to the
   tests as the system property `tailcat.fuzz.sharedAddresses`, and `FuzzTest`'s `address` target adds its
   texts to the seeds, in `regressionCorpus` and in `campaign`. Without the property the fork's own corpus is
   used alone. Files: `build.gradle.kts`, `src/jvmTest/kotlin/io/tailcat/FuzzTest.kt`.
5. **A repeated handshake answer does not restart the session** (`wireguard/WireGuard.kt`). Upstream takes a
   second answer to one initiation when its responder index is new, because wireguard-go can answer two copies
   of it. The index is not authenticated, so a relay could send the same answer under another one and have the
   same keys installed with their counter at zero. The fork asks for a new responder ephemeral instead, which
   every real answer has. Upstream's issue #1, open on 2026-12-26. Test:
   `CryptoTest.aReplayedAnswerUnderAnotherIndexDoesNotRestartTheSession`.

## Memory limits

What a hostile relay or peer can make the client hold. "Before allocating" means the declared length is read
and refused first; nothing of its size is reserved.

| Where | Limit | Past it |
|---|---|---|
| DERP frame header (`readDerpFrame`) | declared length ≤ 1 MiB + 64 (`DERP_FRAME_MAXIMUM`), before allocating | connection dropped, reconnect with backoff |
| DERP packet frame (type 5) | ≤ 32 + 64 KiB (`DERP_PACKET_FRAME`), before allocating | connection dropped |
| DERP server info (handshake type 3) | ≤ 64 KiB (`DERP_SERVER_INFO`), before allocating | handshake fails |
| Other DERP frames read (greeting, pings, health, restarting) | ≤ 8 KiB (`DERP_CONTROL_FRAME`), before allocating | connection dropped |
| DERP frames of a type the client does not read | skipped through a 4 KiB buffer, never stored | — |
| HTTP upgrade response | 16 KiB (upstream) | handshake fails |
| DERP send queue | 256 frames (upstream); filled by our own traffic only | the send fails |
| Received packets waiting for decryption (`NetworkTransport`) | 1,024 packets and 4 MiB (`NETWORK_QUEUE_BYTES`) | packet dropped (counted in `receiveDrops`) |
| Decrypted packets waiting for the IP stack (`TailcatEngine`) | 2,048 events and 4 MiB of received packets (`ENGINE_QUEUE_BYTES`) | packet dropped (counted) |
| WireGuard message | ≤ 64 KiB + 32 (`WIREGUARD_MESSAGE`); handshake messages exact sizes (upstream) | `INVALID_PACKET` |
| Packets held for a peer before its session (`Peer.pending`) | 256 KiB a peer (upstream) | packet dropped |
| Disco message | 128 endpoints, fixed sizes otherwise (upstream); UDP datagrams ≤ 2 KiB | message refused |
| TCP flow, unread and out-of-order bytes | 1 MiB window a flow (upstream), 1,024 out-of-order segments | outside the window: dropped |
| All TCP flows of an IP stack together | 16 MiB (`STACK_BUFFER_BYTES`): a flow's window is what is left of it | the window closes; the peer waits |
| TCP flows (streams) | 1,024 live (upstream), closing ones bounded separately | `RESOURCE_LIMIT` / RST |
| UDP | 128 datagrams a socket or flow, 1,024 flows, 128 pending flows a listener (upstream) | datagram dropped |
| Address (`tc`) | 90,000 characters, CBOR input 64 KiB (`CBOR_INPUT`), depth 24, 1,024 regions, 128 nodes a region; every string and collection length checked against the bytes left before allocating | invalid address |

Together, what a peer can make the client hold is bounded by the two receive queues (8 MiB), the stack's
16 MiB and one frame being read (64 KiB): under the 32 MB the requirements give. `HostilePeerTest` checks it:
lengths up to 2³² − 1 refused after reading the 5-byte header and without allocating, a flood of 100 MB of
full packets and 1 MiB frames of an unknown type read with no frame costing more than a packet, and 40 flows
sent 100 MB with no application reading held within the 16 MiB budget.

## Fuzzing

`src/jvmTest/kotlin/io/tailcat/FuzzTargets.kt` has four targets, each fed arbitrary bytes:

- `address`: `Cbor.decode`, the bytes as a `tc` address, and as the text of a link;
- `derp`: the DERP handshake in both modes (HTTP upgrade, greeting, encrypted server info) and a stream of
  frames with the reader's per-type checks;
- `disco`: disco messages in clear, sealed with a wrong key and sealed correctly (so the decoder runs after
  authentication), and STUN responses;
- `wireguard`: WireGuard messages to a fresh peer and to both ends of an established session.

A refusal (`IllegalArgumentException`, `IllegalStateException`, `TailcatException`, `CryptoException`,
`WireGuardException`, a bad UTF-8 sequence) is the parser doing its job; any other throwable is a finding.
`FuzzTest.campaign` mutates the seeds and the corpus (bit flips, CBOR heads, 16- and 32-bit lengths with edge
values, cuts, insertions, splices) for a time per target, on a 256 MB heap, failing on a finding, an
`OutOfMemoryError` or an input that runs for more than 10 s; the input is saved under the build folder's
`fuzz-findings/<target>/`. Add it to the corpus once fixed.

- Run: `./gradlew :tailcat-kotlin:fuzz -Ptailcat.fuzz.seconds=300 [-Ptailcat.fuzz.targets=address,derp] [-Ptailcat.fuzz.seed=…]`,
  or `scripts/check.sh --only fuzz` (`KOECODE_CHECK_FUZZ_SECONDS`, 300 by default).
- Regression corpus: `src/jvmTest/resources/fuzz/<target>/`, run with the seeds by `FuzzTest.regressionCorpus`
  in every `test`.

## Cryptography

Audit of `src/commonMain/kotlin/io/tailcat/crypto/TailcatCrypto.kt` against the copied commit. Every caller
(`WireGuard.kt`, `Discovery.kt`, `DerpHandshake.kt`, `Keys.kt`) goes through this file; no other file does
cryptography.

| Primitive | Used for | Now |
|---|---|---|
| X25519 | WireGuard (Noise IK), disco, DERP handshake, public keys | `math.ec.rfc7748.X25519` (`scalarMultBase`, `calculateAgreement`) |
| ChaCha20-Poly1305 | WireGuard transport and handshake | `crypto.modes.ChaCha20Poly1305` |
| XChaCha20-Poly1305 | WireGuard cookie reply | our HChaCha20, then `ChaCha20Poly1305` |
| BLAKE2s, HMAC-BLAKE2s | WireGuard hashes, KDF, MAC1/MAC2 | `crypto.digests.Blake2sDigest`, `crypto.macs.HMac` |
| SHA-256, HMAC-SHA-256 | disco key derived from the node key | `crypto.digests.SHA256Digest`, `HMac` |
| NaCl box (XSalsa20, Poly1305) | disco messages, DERP client info | X25519, our HSalsa20, `crypto.engines.XSalsa20Engine`, `crypto.macs.Poly1305` |
| Random bytes | keys, nonces, indices | unchanged: `SecureRandom` (`platform/PlatformJvm.kt`) |

Findings and decisions:

- **Tags compared in constant time.** ChaCha20-Poly1305 and XChaCha20-Poly1305 rely on BouncyCastle, which
  compares the tag with `Arrays.constantTimeAreEqual` and raises before returning plaintext; the partial
  output is zeroed and the caller only sees `CryptoException("Authentication failed")`. NaCl box computes the
  Poly1305 tag first and compares it with `Arrays.constantTimeAreEqual` before decrypting anything.
  `constantTimeEqual` (WireGuard's MAC1/MAC2 and cookie checks) is the same BouncyCastle function. Upstream's
  own comparison was already constant time; its Poly1305 was a hand-written 26-bit-limb version, now gone.
- **Low-order X25519 points rejected.** `sharedSecret` fails when the result is all zeros (RFC 7748 §6.1,
  checked by `calculateAgreement` without a data-dependent branch), so a peer or a crafted address cannot force
  a known secret. `CryptoVectorsTest` tries the seven small-order points, with and without the ignored high bit.
- **HChaCha20 and HSalsa20 kept.** BouncyCastle has no public API for them. Both are 20 rounds of 32-bit add,
  rotation by constants and xor on a fixed schedule, with no feed-forward: every array index is a constant or
  a loop counter, there is no branch, table lookup or early exit on key, nonce or state, and Kotlin's `Int`
  arithmetic wraps without trapping, so the time is the same for every input. The working state is zeroed
  after use. Covered by draft-irtf-cfrg-xchacha §2.2.1 (HChaCha20) and NaCl's `core1` vector (HSalsa20).
- **Inputs checked.** Keys must be 32 bytes and nonces 12 or 24, else `CryptoException`; a ciphertext shorter
  than its tag is an authentication failure.
- **One change.** The WireGuard protocol code above these primitives (handshake state, replay window,
  timers) is upstream's, but for local change 5, and is covered by its tests; the memory limits of the parsers are a separate change.

Known-answer tests (`CryptoVectorsTest`, each vector also checked against Go's `x/crypto` and Python's
`hashlib` when added): RFC 7748 §5.2 (both vectors and 1 and 1,000 iterations) and §6.1; RFC 8439 §2.5.2
(Poly1305) and §2.8.2 (AEAD); draft-irtf-cfrg-xchacha-03 §2.2.1 and §A.3.1; RFC 7693 Appendix C and the
Appendix E self-test (BLAKE2s); NaCl's box test (`box.c`, `core1.c`). Every one-bit change of a tag is
rejected for ChaCha20-Poly1305, XChaCha20-Poly1305 and NaCl box. Upstream's `CryptoTest` adds SHA-256 and
HMAC-SHA-256 (RFC 4231), keyed BLAKE2s, a Go-generated NaCl golden and WireGuard handshakes against an
independently generated Noise packet.

### Client restarts (2026-12-19)

Port of [Tailcat #199](https://github.com/tailscale/tailcat/commit/1fde7741650034bd33085d2856b74188d9edf178).
A client appends eight random bytes per instance to every meow, including retries.
A changed instance invalidates the previous direct path. A missing suffix means eight
zero bytes. The Go engine through v0.8.0 ignores the suffix.
