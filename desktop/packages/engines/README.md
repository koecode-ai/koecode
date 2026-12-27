# `@koe/engines`

The engines and devices of the desktop app: the client identity in the system's secret store (crate
[`koe-engines`](../../crates/koe-engines)), pairing remote engines, the list of engines, linking phones to the own engine
and its paired devices, each engine's settings, and the welcome's steps. Everything about an engine goes over KoeWire; only
discovery, the identity and the certificate read before a PIN pairing ask the system, through the crate.

## What it adds to the window

| Where | What | Source |
|---|---|---|
| Sidebar footer, order 10 | the devices indicator: opens Link device with no device paired, Settings › Devices otherwise | `src/devices/DevicesSection.tsx` |
| Sidebar footer, order 20 | Add engine | `src/pairing/AddEngineDialog.tsx` |
| Sidebar top, order 90 | the engines that no longer recognize this computer, with Pair again and Remove | `src/engines/EnginesSection.tsx` |
| Settings › Engines, order 10 | Engines: the own engine first, then each remote one, with a page per engine | `src/engines/` |
| Settings › Devices, order 20 | Linked devices of the own engine, with unpairing one or all, and each connected device's way in (local network, remote access direct or by relay) folded under Details | `src/devices/` |
| Settings › Engines › This computer | Connections: direct connections, advertised addresses, additional address, tunnel, relay and rotation | `src/engine/Connections.tsx` |
| Settings › Advanced, order 200 | Engine: the picked engine's card, its updates, restart and Device alerts (each device with its push channel, `alert.status`, and the test alert, `alert.test`) | `src/engine/` |
| Welcome | the steps below | `src/welcome/` |

`bindEngines(...)` (called by `app/src/boot.ts`) hands the registry, the connections, the dialer and the client
description to the package; the views reach them with `useEngineServices()`.

## The client identity

One P-256 identity and its self-signed certificate for every remote engine, kept by the crate as one entry of the
system's secret store: the macOS keychain, or the freedesktop Secret Service over D-Bus on Linux (pure Rust: zbus, no
`libdbus`).

- Entry: service `koecode-desktop` (`koecode-desktop-dev` in debug builds), account `client-identity`.
  `KOECODE_KEYRING_SERVICE` names another service and `KOECODE_IDENTITY_DIR` another folder (tests, development).
- The old client-identity file, `<data>/client-identity.json`, moves into the store as it is (same key, same SPKI)
  and the file goes.
- Without any store, the identity lives in `<data>/identity/client-identity.json` (`0600`, folder `0700`) and Engines
  says so. A store that exists but refuses (locked, cancelled) is an error: no new identity is made in its place, the
  remote engines stay disconnected with a localized error, and the own engine keeps working.
- A store that no longer has the entry it held (another keyring, one reset, the entry deleted by hand) makes no new
  identity either: `state` is `lost`. Engines says so and offers to try again, once the entry is back, or to create
  another identity (`replace_lost_identity`), after which the remote engines are paired again.

The crate's `identity_status` gives `{storage: keyring|file, state: ready|none|unreadable|lost}`.

## Pairing a remote engine

`EnginePairing` (`src/pairing/EnginePairing.ts`), like Android's `PairingCoordinator`:

- **Link** (`koecode://pair?…`): `preview` shows the engine's name, first address and short fingerprint without sending
  anything; `pairLink` tries the hosts in order, pinned to `fp` from the first byte, and claims with the token. A link
  with a remote access address (`tc`, maybe without hosts) says Remote access instead of an address it lacks, races
  its hosts against a forward of the own engine to that address (asked only if they do not answer in time, closed
  once paired), and the address is stored with the engine.
- **Learning routes** ([RouteLearning](../koewire-client/src/host/RouteLearning.ts)): the adopted session processes
  snapshots before delivering events and RPC results. A complete direct list replaces
  that engine's routes in order. The app endpoint stays separate. On `running`, even when connected by forward,
  the app registers the own engine's forward key with `remote.tailcat`. It uses `remote.forward_key` for the
  client certificate, or the key from `remote.status` when the certificate cannot be read. A `remote.set` replacement
  is saved even during `starting`. The next forward uses that address, which is never shown or logged.
- **On this network** lists `_koecode._tcp.local.` services while choosing a pairing method. The native
  `browse_engines` command streams snapshots, excluding this computer by interface address. Selecting a name
  starts the PIN flow. An unreachable address advances to the next advertised address. Once a peer answers,
  the fingerprint and PIN belong to that connection. Link and manual entry also work without discovery.
- **PIN**: the crate's `probe_certificate` reads the engine's certificate (a TLS 1.3 handshake that carries nothing),
  the app shows its short fingerprint, and the pairing then runs on an ordinary connection pinned to that key:
  CPace (`src/pairing/CPace.ts`, `PinExchange.ts`, over `@noble/curves` and `@noble/hashes`) bound to the TLS
  connection's two certificates. The engine's `Tb` and `engine_certificate` are checked before anything is stored.
  The PIN never travels and is never logged.
- An engine already in the registry (same `engine_id` or SPKI), or the own engine, is not added twice.

`PairingViewModel` drives the Add engine dialog; `pairingErrorText` gives each failure its text and action.

### Diagnosing direct pairing on Windows

Discovery uses multicast DNS (UDP 5353) in the desktop app. The engine accepts direct connections over TCP on
the port shown in Connections. Seeing the name in the list confirms discovery alone.

If the connection times out, compare the advertised address and port with the listening engine's address and port.
Check the active network profile and the inbound TCP rule for that executable. The installed desktop engine runs
from `%LOCALAPPDATA%\KoeCode\engine\bin\koecode.exe`. A rule for that path does not cover a separate test build.
To confirm a firewall drop, check recent Windows Filtering Platform events for the listener port and match the
source address, inbound direction, process ID and blocking filter to the attempt.

## Linking a phone and the paired devices

`PairingWindowModel` (the Mac's `EnginePairingModel`) asks the own engine for a window (`pairing.open`) and shows its
QR (drawn here with `uqr`), PIN, countdown and addresses. The engine sends no event when a device pairs, so the model
polls `device.list` while a sheet is open and closes by itself when a new device appears. The last sheet to close
sends one `pairing.close` unless a device used the window. `PairedDevicesModel` (the Mac's `EngineDevicesModel`) polls
`device.list` every 2 s while a view shows it and unpairs with `device.revoke`. Every call goes through the
dispatcher on the own engine, so `canCall` applies.

## Welcome steps

The shell's welcome shows the registered steps by `order`, between its first and last pages. This package registers
two, and leaves one place free (`WELCOME_STEP_ORDER` in `src/welcome/agents.ts`):

| Order | Step | Owner |
|---|---|---|
| 100 | `engines.agents`, Your agents: the agents of the own engine's catalogue (`agents.list`), nothing to choose. The installed ones with their icon and a check, the engine's default agent of new sessions marked (`agents.settings`); with none, Install an agent to start with the engine's default (Claude Code) and its Install; the rest behind Other agents, each Install opening the page the engine gives (`install_url`). The engine itself shows only when it failed, with what to do, and Check again | this package |
| 200 | Test voice, with the microphone permission | the voice feature (not registered here: without it there is no step and no gap) |
| 300 | `engines.link-phone`: opens the same Link device as Settings; it can be skipped | this package |

None of these steps holds Next, and none asks to install anything. Remote access is not a welcome page (the
Mac's welcome has none either): it is in Settings › Devices and in each device's Details.

## Tests

```sh
npx vitest run --project engines                                              # unit and component tests (jsdom)
npx vitest run --config vitest.real.config.ts --project real-engines          # against real engines (seconds)
cargo test --locked -p koe-engines                                            # the crate
```

- `test/`: the vectors of `../protocol/schema/koewire/vectors/pairing-pin.json` (`PinExchangeVectorsTest`), the translations of
  Android's `PairingClaimTest` and `PairingViewModelTest`, and the component tests of every section and step against the
  fake engine of `@koe/testing` (with the domains of `src/testing/`). Tests that read files start with
  `// @vitest-environment node`.
- `real/` (project `real-engines`, part of `npm run test:real` and the `real` step of `scripts/check.sh`): engines of
  the real-engines harness (`scripts/real-engines.sh`, temporary data, sockets and ports) reached through the Rust core
  (`koe-conn-bridge`), never the user's engine or keychain. `pairRemote.real.test.ts` pairs a remote engine by link and,
  with another client identity, by PIN (each in under 10 s, the PIN in no frame nor log), reopens the app and
  reconnects, and removes it. `linkDevice.real.test.ts` links `koecode client pair` phones by link and by PIN through
  the window's model (seen in under 3 s), closes a window with one `pairing.close` (a later claim fails
  `pairing_closed`), and revokes a connected client (its connection closes with `revoked`). Each test logs its
  timings as `[real-engines] …`. In `real/`, the certificate probe is Node's TLS (`real/support.ts`): the crate's
  command has its own tests in `crates/koe-engines/tests`.

## Linux packaging

- **Third-party attributions**: [`third-party.json`](third-party.json), in the `koe-third-party/1` format of
  `crates/koe-voice/third-party.json`: `@noble/curves`, `@noble/hashes`, `uqr`, the keyring crates and the Linux-only
  crates the Secret Service brings (`secret-service`, `hkdf`, `cbc`, `block-padding`, `num`). `test/thirdParty.test.ts`
  keeps it in step with `package.json`, `package-lock.json` and `Cargo.lock`. `jsqr` is only a test dependency and is
  not shipped.
- **Native dependencies**: nothing at build time (the Secret Service client is pure Rust). At run time on Linux the
  identity needs a D-Bus session bus and a Secret Service provider (GNOME Keyring, KWallet's `ksecretd`, KeePassXC…);
  the `.deb` should recommend one (for example `Recommends: gnome-keyring | kwalletmanager`) rather than depend on it,
  since without one the app falls back to its `0600` file and says so.
  The `.deb` recommends it in `bundle.linux.deb.recommends` of `src-tauri/tauri.conf.json`, and the Licenses view
  and the package's copyright file take this list (`scripts/licenses.ts`, the `npm` and `crate` fields).
