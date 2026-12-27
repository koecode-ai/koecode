# KoeCode for Apple platforms

KoeCode lets you work with AI coding agents such as Claude Code by voice or by text. Each project opens as a
session with its own agent, terminals, Git view, files, tasks and plans, and an orchestrator (Koe) can run work
across sessions. The sessions run in a **KoeCode engine** (`koecode`, in [`../engine`](../engine)); the apps in this
folder are its clients:

- **Mac** (macOS 26.1 or later): the full app. It carries its own engine inside the bundle and talks to it over the
  engine's Unix socket; it can also connect to the engines of other machines.
- **iPhone and iPad** (iOS 26 or later): a remote client of the engines you pair, over TCP with mutual TLS. In voice
  mode you talk to the agent hands-free; speech is recognized on the device.
- **Apple Watch**: a companion of the iPhone app, with a widget.

The apps speak the engine's protocol, KoeWire, through `KoeWire`, the Swift client generated from the protocol schema
(`../protocol/clients/swift/KoeWire`). Logic about sessions belongs to the engine; the apps connect and draw.

## What you need

- **Xcode 26.1** or later.
- **Go** (the version in `../engine/go.mod`): the macOS and iOS targets generate the in-app guide from
  `../assets/guide` in a build phase («Generate the Guide», `scripts/build-guide.sh`), and the macOS target also
  builds the engine from `../engine` (`scripts/build-engine.sh`). Both phases look for `go` with
  `scripts/find-go.sh`, in the PATH and the usual places; `KOE_GO` points at another binary.
- **This whole repository**, not only `apple/`: the build takes the engine from `../engine`,
  KoeWire from `../protocol/clients/swift/KoeWire` and the
  guide from `../assets/guide`.

Swift packages are resolved by Xcode on the first build. Their licences are in
[`THIRD_PARTY_NOTICES`](THIRD_PARTY_NOTICES).

## Building

Open `KoeCode.xcodeproj` and run the `macOS` or `iOS` scheme, or from the command line:

```sh
xcodebuild -project KoeCode.xcodeproj -scheme macOS -destination 'platform=macOS' -skipPackagePluginValidation -skipMacroValidation build
xcodebuild -project KoeCode.xcodeproj -scheme iOS -destination 'generic/platform=iOS Simulator' -skipPackagePluginValidation -skipMacroValidation build
```

The two `-skip` flags let `xcodebuild` run the build plugins and macros of the Swift packages without the approval
that Xcode asks for the first time you build there.

The shared schemes use the `Fast` configuration (Debug without the slow parts); `Release` is the one for
distribution.

### Your own settings: `Config/Local.xcconfig`

A fresh checkout builds as is, with neutral settings (`Config/Base.xcconfig`):

- no signing team: the Mac app signs to run locally, and the iOS app builds for the simulator;
- bundle identifiers under `org.example.koecode`;
- no iCloud, push notifications or associated domain, so no alerts to the phone while it is not connected and no
  settings synced through iCloud;
- no telemetry and no automatic updates;
- no Meta glasses.

To sign with your team, use your own identifiers or turn those services on, copy the template and fill in what you
use:

```sh
cp Config/Local.xcconfig.example Config/Local.xcconfig
```

Git ignores `Config/Local.xcconfig`. Every setting is described in the template:

| Setting | What it is |
| --- | --- |
| `DEVELOPMENT_TEAM`, `CODE_SIGN_IDENTITY[sdk=macosx*]` | Your team id, and `Apple Development` to sign the Mac app with it. |
| `KOECODE_BUNDLE_ID_PREFIX` | Prefix of every bundle identifier (`<prefix>.mac`, `<prefix>.ios`, …). |
| `KOECODE_APP_SERVICES` | `YES` to sign with CloudKit, push notifications (with the keychain group the notification service extension shares) and the associated domain. Your App IDs need those capabilities. |
| `KOECODE_ASSOCIATED_DOMAIN` | The domain of those services. |
| `KOECODE_ICLOUD_CONTAINER` | CloudKit container assigned to both apps with app services enabled. Defaults to `iCloud.<prefix>.shared`. |
| `KOECODE_NOTIFICATION_FILTERING` | `YES` once Apple granted your team the notification filtering entitlement. |
| `KOECODE_TELEMETRYDECK_APP_ID_MACOS`, `KOECODE_TELEMETRYDECK_APP_ID_IOS` | Your [TelemetryDeck](https://telemetrydeck.com) apps. Empty: no telemetry. |
| `KOECODE_SPARKLE_FEED_URL`, `KOECODE_SPARKLE_PUBLIC_KEY` | Your [Sparkle](https://sparkle-project.org) appcast and its EdDSA public key. Empty: no automatic updates. |
| `KOECODE_GLASSES`, `KOECODE_META_APP_ID`, `KOECODE_META_CLIENT_TOKEN` | The Meta glasses, below. |

A value with `//`, like a URL, is written `https:/$()/example.com/…`: in an xcconfig file `//` starts a comment.

### Meta glasses

The iPhone app can use Ray-Ban Meta glasses as a live camera source, through Meta's Wearables Device Access
Toolkit. The toolkit is not free software: it comes under Meta's own terms, and the licence of this folder grants
an additional permission to link with it (see [`LICENSE`](LICENSE) and [`NOTICE`](NOTICE)).

The glasses are off by default (the `KOE_GLASSES` compilation condition). One line in `Config/Local.xcconfig` turns
them on in Debug and Fast builds:

```
KOECODE_GLASSES = YES
```

Even then the app leaves the toolkit and Bluetooth alone until the person turns on Settings › Recording › «Use my
glasses» on that device.

Release builds always leave them out, and remove the toolkit's frameworks from the app, because Meta does not allow
apps built with the toolkit in the App Store yet. `KOECODE_META_APP_ID` and `KOECODE_META_CLIENT_TOKEN` hold your
app in Meta's Wearables Developer Center for the day that changes; Debug and Fast use the toolkit's Developer Mode.

## Tests and checks

- Mac unit tests: `scripts/run-mac-tests.sh <derived-data-dir>`, optionally with
  `-only-testing:macOSTests/<Suite>`. Always through this script, never a plain `xcodebuild test`: it builds the
  test host with its own bundle id and ad hoc signing, so the tests never touch a KoeCode that is running, nor its
  defaults, keychain or engine.
- Scenario tests against a real engine (`macOSTests/EngineScenarios` and its neighbours, skipped in a plain run):
  `scripts/engine-scenarios.sh`. It builds a test engine and the engine's fake `claude` from `../engine` (it needs Go)
  and runs them in temporary folders.
- iOS tests: `scripts/ios-scenarios.sh` (step 3 alone, `scripts/ios-scenarios.sh 3`, runs `iOSTests` on the
  simulator that `scripts/simulators.sh` sets up for KoeCode, which it erases first, against an engine of its own). A
  plain `xcodebuild test -scheme iOS` does not build `iOSTests`: it needs the build settings that script passes.
- `scripts/check.sh`: the named checks of this folder (`--only` and `--skip` take step names). Today it checks that
  every Swift file starts with the licence header (`headers`), that no file names plans, requirement or scenario
  ids, task UUIDs or real home folders (`references`, patterns and exceptions in `scripts/check-references.py`),
  that the guide and the what's-new notes follow the guide's rules (`guide`: the generator's tests and
  `guide check -target apple`, in `../assets/guide`), that the agents' icons in `Shared/Assets.xcassets/AgentIcons`
  are what the common source generates (`agent-icons`: `go -C ../assets/agents run ./cmd/generate -check apple`),
  that `Shared/Engine` compiles clean in Swift 6 mode on macOS and on iOS (`swift6-macos`, `swift6-ios`), and that
  neither app has a compile warning in our own code (`warnings-macos`, `warnings-ios`).
  `tailcat` runs the tests of the Tailcat fork. Build outputs go to `$KOECODE_BUILD_DIR`.
- `scripts/check.sh --quick` is the check for a contained change: it runs only what the branch's changes reach.

Run these commands from `apple/` on a Mac with Xcode installed.

Every Swift file starts with this header, except those of `third_party/`, which keep the BSD-3-Clause one:

```swift
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
```

## Structure

| Folder | What it holds |
| --- | --- |
| `Shared/` | Code of both apps: the engine client (`Shared/Engine`), models, voice and audio, views shared by Mac and iOS, the Monaco editor, localizations (`Shared/Resources`). |
| `macOS/` | The Mac app: the embedded engine and its LaunchAgent, session windows, terminals, settings. |
| `iOS/` | The iPhone and iPad app: pairing, sessions, voice mode, recording and live video. |
| `watchOS/`, `watchOSWidget/` | The Apple Watch app and its widget. |
| `VoiceActivityWidget/` | The iOS Live Activity of voice mode. |
| `NotificationServiceExtension/` | Writes the engine's alerts in the phone's language. |
| `macOSTests/`, `iOSTests/` | Unit tests. |
| `third_party/tailcat-swift/` | Our fork of Tailcat for Swift, which reaches the engine from any network. [`VENDORED.md`](third_party/tailcat-swift/VENDORED.md) lists what we changed, how to update it and its tests: `third_party/tailcat-swift/Scripts/test.sh "$TMPDIR/tailcat-swift"`. |
| `Config/` | Build settings: `Base.xcconfig` and the `Local.xcconfig` template. |
| `scripts/` | Build phases, test and check scripts. |
| `docs/` | Start with [`docs/architecture.md`](docs/architecture.md). |

User-facing strings are localized (Spanish and English), never literals in the code. They are written once, for every
app, in `../assets/texts/source` (its README), and the code reads them through the generated `L10n`
(`Shared/Generated/L10n.swift` and, for the Mac's alone, `macOS/Generated/L10n+Mac.swift`). After changing the catalog,
regenerate them with `go -C ../assets/texts run ./cmd/texts swift`. The build phase «Generate the Texts»
(`scripts/build-texts.sh`, which needs Go) writes the tables of each app and extension from the catalog; nothing of
them is versioned in `apple/`. What the voice says and understands is in the catalog too, in its area `spoken`: the same
phase puts its table, `spoken.json`, into the Mac and iOS apps, and the code reads it through the generated `Spoken`
(`Shared/Generated/Spoken.swift`).

## App Store and forks

KoeCode is free software under the GNU GPL version 3 or later ([`LICENSE`](LICENSE)): you can build it, run it, change it
and share your changes under the same licence. The official builds in the App Store are published by the copyright
holder. The licence adds no permission for the App Store's terms, which are generally held to be incompatible with
the GPL, so it does not cover distributing a fork through the App Store.

A fork sets its own team, identifiers, telemetry and update feed in `Config/Local.xcconfig`. A build still uses
KoeCode's own services, whose addresses are in the code:

- accounts and push alerts: [`../assets/signed/services.go`](../assets/signed/services.go), the source of the
  `services.json` the apps read ([its README](../assets/pro/README.md#servicesjson));
- connection relays: the maps in `../engine/internal/tailcatnet`, from which `../scripts/relay-map.py` writes
  `Shared/Engine/BuiltInRelays.swift` ([`../docs/relay.md`](../docs/relay.md)).

A fork that runs its own services changes them there.

The KoeCode name, icon and the Koe fox are trademarks and are not covered by the GPL; see
[`TRADEMARKS.md`](TRADEMARKS.md).
