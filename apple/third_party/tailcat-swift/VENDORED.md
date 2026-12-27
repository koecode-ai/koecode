# Fork: tailcat-swift

The Swift port of [Tailcat](https://github.com/tailscale/tailcat) that the iPhone and iPad use to reach the
engine from any network. It is a fork kept in this repository, not a dependency fetched at build time: the
Xcode project references it as a local Swift package (like `KoeWire`).

| | |
|---|---|
| Origin | <https://github.com/slopus/tailcat-swift> |
| Branch | `main` |
| Commit | `98ab07701e7d420b9ee3e0bc452100b830dfb0ae` («Include Tailscale software and fingerprint in STUN requests», 2026-11-16) |
| Copied on | 2026-11-19 |
| Upstream reviewed | 2026-12-26: upstream's `main` is still `98ab0770`, nothing to adopt; it covers none of our changes |
| License | BSD-3-Clause ([`LICENSE`](LICENSE): Tailscale Inc & contributors, and slopus & contributors for the port) |
| Product | `Tailcat` (library), linked by the iOS app and the macOS test bundle |

## What was copied

`Sources/Tailcat`, `Tests/TailcatTests`, `Documentation/Protocol.md`, `README.md` and `LICENSE`, unchanged
except for the changes listed below. Left out: the benchmark targets (`Sources/TailcatBench`,
`Sources/TailcatBenchmark`, `Documentation/Benchmark.md`), the example apps (`Examples/`) and upstream's
`Scripts/check.sh`.

Upstream files keep their own headers (BSD-3-Clause). Files we add carry a BSD-3-Clause header with our
copyright, so the fork stays under one license. KoeCode's header and reference checks
(`scripts/check.sh`) skip the upstream code; they still check this file, `Package.swift` and `Scripts/`.

## Our changes

Each change is listed so that an update can re-apply it or drop it when upstream covers it.

1. **`Package.swift`**: only the `Tailcat` library and its tests (no benchmark products). Defines
   `TAILCAT_INSECURE_TEST_RELAY` for the Debug configuration only, for both targets.
2. **The insecure-relay flag only works in test builds** (`Sources/Tailcat/Address.swift`,
   `Sources/Tailcat/DERP.swift`). Upstream lets a DERP node marked `InsecureForTests` (key `x` in an
   address) switch off the relay's TLS certificate checks on Apple platforms. That flag arrives inside a
   `tc` address, which the other peer writes, so a crafted address could turn the checks off in a shipped
   app. The fork adds `DERPNode.insecureRelayAllowed` (true only when compiled with
   `TAILCAT_INSECURE_TEST_RELAY`) and `DERPNode.skipsTLSVerification` (the flag, that build condition and a
   loopback relay: `127.0.0.1`, `::1` or `localhost`). The DERP connection uses `skipsTLSVerification`
   instead of the raw flag. The address codec still reads and writes `x`, so addresses round-trip.
   Release builds therefore always check the relay's certificate. The engine's `--tailcat-derp-insecure`
   relay in the scenario tests listens on loopback and works in Debug builds.
3. **`Tests/TailcatTests/InsecureRelayGateTests.swift`** (new): pins down change 2, in Debug and in
   Release.
4. **`Scripts/test.sh`** and **`Scripts/check-release-gate.sh`** (new): run the tests on macOS, then the
   gate tests built with `-c release`, which proves a release build ignores the flag.
5. **A total receive budget for all TCP flows** (`Sources/Tailcat/IPStack.swift`): `totalReceiveCapacity`
   (8 MiB by default) and `receiveBuffered`. Upstream bounded each flow (1 MiB) but not the sum, so a peer
   holding 1024 flows could make the app keep about 1 GiB. A flow's receive window is now the smaller of
   what is left of its own budget and of the shared one.
6. **Relay packets capped at 4 KiB** (`Sources/Tailcat/DERP.swift`): `DERPFrame.maximumPacketPayload` and
   `DERPFrame.inbound(type:payload:)`, the frame checks that used to sit inside the receive loop, now a pure
   function the tests can feed. A larger packet is counted as a drop and the relay connection stays up.
   Upstream queued packets of up to 64 KiB, 64 MiB for a full queue.
7. **Crypto** (`Sources/Tailcat/Crypto.swift`, `Sources/Tailcat/Discovery.swift`): HMAC-SHA256 uses
   CryptoKit on Apple; the NaCl box compares its Poly1305 tag with the shared
   `TailcatCrypto.constantTimeEqual`, now `@inline(never)`; `NaClBox.poly1305` is internal (was private) so
   a known-answer test can reach it.
8. **New tests**: `MemoryLimitTests.swift`, `MalformedInputTests.swift`, `CryptoAuditTests.swift`.
   `MalformedInputTests` also has a WireGuard target and a timed campaign mode: `TAILCAT_FUZZ_SECONDS=<n>`
   runs each target for n seconds instead of a fixed count, `TAILCAT_FUZZ_SEED` changes the inputs.
9. **Client shutdown**: take the TCP resets from the IP stack before tearing down the tunnel.
   Send them over the established direct or relay path without starting a new connection.
   The Apple engine scenario `testTailcat_mobileClose` checks that the old flow ends on handoff.
10. **A repeated handshake answer does not restart the session** (`Sources/Tailcat/WireGuard.swift`).
   Upstream takes a second answer to one initiation when its responder index is new, because wireguard-go can
   answer two copies of it. The index is not authenticated, so a relay could send the same answer under
   another one and have the same keys installed with their counter at zero. The fork asks for a new responder
   ephemeral instead, which every real answer has. Reported upstream as tailcat-kotlin #1, open on 2026-12-26.
   Test: `WireGuardTests.testAReplayedAnswerUnderAnotherIndexDoesNotRestartTheSession`.

## Memory limits against a hostile peer

Every buffer or queue that the other peer or the relay can grow has a fixed limit. Past it, data is
dropped (TCP retransmits it once the application reads) or the request is refused; nothing grows with
what the peer sends. The KoeCode client opens a handful of TCP flows to one engine and binds no UDP port.

| What | Per flow or item | In total | Where | Test |
|---|---|---|---|---|
| TCP bytes held for the application, in order or not | 1 MiB (`receiveCapacity`) | 8 MiB (`totalReceiveCapacity`, fork) | `IPStack` | `MemoryLimitTests.testHostilePeerFloodStaysWithinPerFlowAndTotalBudgets` |
| TCP out-of-order segments | 1024 per flow, their bytes inside the budget above | the total above | `IPStack.ingest` | same test |
| Open TCP flows | 256 per listener | 1024 (`TailcatFlowStatistics.openLimit`) | `IPStack` | `IPStackTests.testActiveConnectionBudgetsStillApply` |
| Closing flows kept for late FINs | none buffered (the buffer is dropped on close) | 1024 (`closingLimit`), then the oldest is reset | `IPStack` | `IPStackTests.testFlowStatisticsCountOpenAndClosingFlows` |
| Pending accepts | 128 per listener | | `IPStack` | upstream |
| Packets waiting to go out | ≤ 1312 B each | 1024 packets | `IPStack.output` | upstream |
| UDP datagrams for a socket or flow | 128 datagrams (socket); 256 datagrams and 256 KiB (flow) | 1024 flows; the client binds none | `IPStack`, `UDPConnection` | upstream |
| One DERP frame being read | 1 MiB + 64 B (`DERPFrame.maximumLength`), checked before reading | one per relay connection | `DERPTransport.read` | `MemoryLimitTests.testRelayPacketsLargerThanTheTunnelNeedsAreDroppedNotQueued` |
| Packets from the relay | 4 KiB (`DERPFrame.maximumPacketPayload`, fork) | 1024 packets, 4 MiB | `DERPTransport.packets` | same test |
| Datagrams on the direct UDP path | 2048 B (`UDPIngress.maximumDatagramSize`) | 1024 datagrams, 2 MiB | `UDPIngress` | `MemoryLimitTests.testDirectDatagramsAreBoundedInSizeAndCount` |
| Packets into the WireGuard engine | as above | 1024 packets | `NetworkTransport.packets` | upstream |
| Disco: endpoints per peer, `CallMeMaybe` entries, candidates | 128 each | | `NetworkTransport`, `Discovery` | upstream |
| Disco shared keys cached | | 1024, then the cache is cleared | `DiscoveryKeyCache` | upstream |
| Outbound packets waiting for a handshake | 256 KiB per peer | 1024 peers (server side); one peer on the client | `Tailcat.swift` | upstream |
| Relay pings awaiting a pong | | 8 | `DERPTransport` | upstream |
| Address (`tc`) | 90 000 characters, CBOR 64 KiB, nesting 24, 65 536 items | | `TailcatAddress`, `CBOR` | `MalformedInputTests`, `AddressTests` |

On the client the worst case is therefore about 8 MiB of TCP buffers plus about 10 MiB of packet queues,
whatever the peer or the relay sends. The parsers for the address, DERP frames and disco/STUN messages
take 10 000 random or mutated inputs each in `MalformedInputTests`, which runs with the normal tests.

## Running the tests

```sh
third_party/tailcat-swift/Scripts/test.sh "$TMPDIR/tailcat-swift"   # from apple/
```

They need no Internet and take about a minute. Nine tests skip unless their fixtures are set through environment variables (an
upstream Go echo server, a plaintext DERP fixture, a real relay host); upstream's in-process relay
(`LocalRelay.swift`) is Linux-only.

## Updating from upstream

1. Clone upstream into a scratch folder and list what changed since the commit above:
   `git log --oneline 98ab0770..main` and `git diff 98ab0770..main -- Sources Tests`.
2. Read each diff, paying attention to the parsers (address CBOR, DERP frames, disco), the crypto and
   any buffer or queue that a peer can grow. Upstream has two authors and no releases; take nothing
   unreviewed.
3. Copy the reviewed files over the fork, re-apply the changes listed above, and update the commit and
   date in the table.
4. Run `Scripts/test.sh`, `scripts/check.sh` and the engine scenarios over Tailcat, then document the changes here.

### Client restarts (2026-12-19)

Port of [Tailcat #199](https://github.com/tailscale/tailcat/commit/1fde7741650034bd33085d2856b74188d9edf178).
A client appends eight random bytes per instance to every meow, including retries.
A changed instance invalidates the previous direct path. A missing suffix means eight
zero bytes. The Go engine through v0.8.0 ignores the suffix.
