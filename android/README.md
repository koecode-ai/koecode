# KoeCode for Android

KoeCode lets you work with AI coding agents such as Claude Code from your phone, by voice or by text. The
agents run on your own computer, inside a **KoeCode engine**; this app is one of its clients. It lists the
sessions of every engine you paired, and in each one you can follow the chat, answer the agent's permissions and
questions, open its terminal, and look at the project's files, Git, tasks, knowledge and processes. In voice mode
you talk to the agent hands-free, also with the screen locked: speech is recognized on the phone and the answers
are read aloud, and no audio ever leaves the device.

It is a native app in Kotlin and Jetpack Compose (Android 12 and later). It talks to the engine over the
engine's protocol, KoeWire, through `koewire`, the Kotlin client generated from the protocol schema
(`../protocol/schema/koewire`). It follows the iPhone app (`../apple`) screen by screen.

- [`docs/android.md`](docs/android.md): the architecture.
- [`docs/release/`](docs/release/README.md): publishing on Google Play.

## Pairing with an engine

The app needs a KoeCode engine to talk to: the one inside KoeCode for Mac, or the `koecode` engine running as a
service on a computer or server ([`../engine/README.md`](../engine/README.md)). The app pairs once with each
engine, and can stay connected to several at once.

1. On the engine's machine, open a pairing window: `koecode pair`. It prints a QR code, the
   `koecode://pair?…` link it encodes and a 6-digit PIN, valid for 5 minutes.
2. In the app, tap *Pair* and either:
   - scan the QR code (or open the link on the phone): the link pins the engine's key from the first byte;
   - or, on the same network, choose the engine found on the LAN (or type its address) and type the PIN. The
     exchange proves that both sides know the PIN before the app trusts the engine's key, so there is nothing to
     compare.

Engine and app authenticate each other with mutual TLS: the app's key lives in the Android Keystore and never
leaves it, and the engine's key is pinned when pairing. Away from home, an engine is reached through its remote
access (Tailcat, whose address the pairing link carries while it is on) or by an address of a private network such as
[Tailscale](https://tailscale.com). On any network the app tries every address it knows, the direct ones 250 ms apart
and Tailcat 400 ms after the first, and stays with the best one that answers
([`../assets/connections`](../assets/connections/README.md)).

## What you need

- **JDK 17**, for example Temurin. On macOS: `export JAVA_HOME=$(/usr/libexec/java_home -v 17)`.
- **The Android SDK**, with `ANDROID_HOME` pointing at it (on macOS, Android Studio puts it in
  `~/Library/Android/sdk`). The project compiles against platform 37 (`platforms;android-37.0`); the emulator
  of the tests uses `system-images;android-35;google_apis;arm64-v8a` (or `x86_64` on an x86 computer). Install
  what is missing with `sdkmanager`.
- **This whole repository**, not only `android/`: the build takes `koewire` and the protocol's fixtures from
  `../protocol`, and the texts, the guide and the tables of cases the clients share from `../assets`.
- **Go**, the version in `../engine/go.mod`: the build generates the in-app guide and the engine's texts with it. Gradle looks
  for `go` on the PATH, or takes `KOE_GO` (Android Studio may not see your shell's PATH: [docs/android.md](docs/android.md),
  «The guide»).
- Nothing else: the Gradle wrapper (`./gradlew`) brings Gradle.

`scripts/check.sh` and the other scripts set `ANDROID_HOME` (macOS's default) and `JAVA_HOME` (with
`/usr/libexec/java_home`) themselves when they are not set. On Linux, set both before running them.

## Building

```sh
./gradlew assembleDebug
# → app/build/outputs/apk/debug/app-debug.apk
```

To keep the build outputs out of the repository, as `scripts/check.sh` does, give the project
`KOECODE_BUILD_DIR` and the included build `koewire` its own property:

```sh
export KOECODE_BUILD_DIR=~/build/koecode-android
./gradlew -Pkoewire.buildDir="$KOECODE_BUILD_DIR/koewire" assembleDebug
# → $KOECODE_BUILD_DIR/app/outputs/apk/debug/app-debug.apk
```

Other useful tasks: `test` (the JVM tests of every module), `koewireTest` (koewire's own tests, with the
protocol's fixtures), `lint`, `:app:verifyReleaseWithoutVoiceDebug`, and `connectedDebugAndroidTest` (the
instrumented tests, which need the fake engines: [Fake engines](#fake-engines)).

For Google Play: `bundleRelease` (the bundle to upload, minified with R8) and `assembleRelease`. Without an
upload key they come out unsigned, and the build says so. `assembleMinified` is the release's code signed with the
debug key, to try R8's output on an emulator (`scripts/minified-smoke.sh`); it is never distributed. The version
lives in `gradle.properties`. Signing and versions: [`docs/release/signing.md`](docs/release/signing.md).

### Dependencies

Every dependency comes from Google's Maven repository or Maven Central, except **sherpa-onnx** (Silero VAD and
the optional Parakeet recognizer), whose Android AAR is only published on JitPack. `settings.gradle.kts`
resolves only that one group (`com.github.k2-fsa.sherpa-onnx`) from JitPack, and the AAR is the same file as
the project's GitHub release, but a fully reproducible build (F-Droid's, for instance) would need to pin it by
hash or build it from source.

## Testing

While you work, check only what your change reaches: the scans of the sources, and the tests and lint of the modules
it touches, of those that read a shared file it changes and of the ones that depend on them.

```sh
scripts/check.sh --quick                 # against origin/main; --base <ref> for another
```

One command checks everything, step by step, and stops with exit code 1 at the first failure:

```sh
scripts/check.sh
```

Each step has a name, which `--only` and `--skip` take, separated by commas:

1. `text`: no visible text written in Kotlin (`Text("…")` with a literal: lint does not see Compose).
2. `headers`: every Kotlin and Gradle Kotlin file starts with the license header (below, «License»).
3. `references`: no internal references in the sources and docs: plan or task numbers, requirement ids,
   macOS home folders nor personal logins. Comments say the reason in words.
4. `quick-selection`: what the quick check runs for a change (`scripts/quick-selection-test.sh`).
5. `guide`: the guide's generator (`../assets/guide`) passes its tests, which first check that each rule catches a
   break, and its check for Android passes: the source follows every rule of the guide, `android/` has no guide page
   of its own, and the what's-new notes link to pages Android's guide has. In `../assets/guide`, with Go
   (`KOE_GO`, or `go` on the PATH, as for the build):
   `GOTOOLCHAIN=local GOPROXY=off go test -count=1 ./...` and
   `GOTOOLCHAIN=local GOPROXY=off go run ./cmd/guide check -target android`.
6. `texts`: the common catalog of texts (`../assets/texts`) passes its tests and `texts check -target android`,
   which among its rules wants the Spanish of every code of `../protocol/schema/koewire/texts.yaml` in
   `source/engine.es.arb`; then, in the quick check, `EngineTextsCatalogTest` over the engine's texts the build
   generates from it (the full check runs it in `test`). In `../assets/texts`, with Go:
   `GOTOOLCHAIN=local GOPROXY=off go test -count=1 ./...` and
   `GOTOOLCHAIN=local GOPROXY=off go run ./cmd/texts check -target android`.
7. `release-docs`: check the [release documents](docs/release/) for personal data and
   unknown placeholders. Publisher checkouts also validate store listings and screenshots.
8. `agent-icons`: the agents' icons (`res/drawable{,-night}/agent_icon_*.xml` and `AgentIconResources.kt`) are what
   the common source in `../assets/agents` generates: its generator runs in check mode for Android and names each
   id whose drawable is missing, extra or stale (needs Go):
   `go -C ../assets/agents run ./cmd/generate -root ../.. -check android`.
9. `build`: `assembleDebug`, and the APK of the instrumented tests.
10. `lint`: `HardcodedText`, `MissingTranslation`, `ExtraTranslation` and `UnusedResources` are errors.
11. `test`: the JVM tests of every module and of `buildSrc`.
12. `koewire`: `koewire`'s tests, with the protocol's fixtures.
13. `voice-debug`: `verifyReleaseWithoutVoiceDebug`: the voice commands over adb of the debug build are neither in
    the release's manifest nor in its classes.
14. `release`: the release builds, `bundleRelease` and `assembleRelease` with R8, and no keystore or upload
    password tracked in the repository.
15. `device`: with a device (below), the instrumented tests against two fake engines that the script starts on this
    computer: the sessions and the chat, pairing over real mutual TLS, a permission answered from its
    notification, the connections in the background, the agent's terminal, the project's screens, the device
    calls, and voice (test WAVs dictated into the live capture). The recognition tests are skipped without the
    system's es-ES language pack or Parakeet's model.
16. `minified`: with a device too, the smoke test of the minified release (`scripts/minified-smoke.sh`): pairing,
    the sessions, a message and its answer, the agent's terminal, voice on and off, and the QR scanner's camera.

Run `scripts/check.sh --only fuzz` separately before each release and whenever `third_party/tailcat-kotlin`
changes. The campaign runs for `KOECODE_CHECK_FUZZ_SECONDS` seconds per target (300 by default) and saves
crashing inputs under `$KOECODE_BUILD_DIR/tailcat-kotlin/fuzz-findings`. The normal `test` step always
replays the saved corpus.

```sh
scripts/check.sh --only text,headers,references   # the quick checks of the sources
scripts/check.sh --skip lint,release              # everything but these
```

The `device` and `minified` steps run on an emulator or device that is already running, or on an AVD that the
script starts for them and shuts down at the end, also when it fails (`scripts/emulator.sh`: no window, 4 cores,
`KOECODE_EMULATOR_CORES` to change it):

```sh
KOECODE_CHECK_DEVICE=emulator-5554 scripts/check.sh   # a running emulator or device, by its adb serial
KOECODE_CHECK_AVD=koecode scripts/check.sh            # an AVD started for the device and minified steps
```

The fake engines listen on this computer's loopback, on ports 8777 and 8778 (`KOECODE_CHECK_ENGINE_PORT`), which
an emulator reaches at `10.0.2.2`. For a physical device, `adb reverse` every port and its control port (port +
100), and set `KOECODE_CHECK_ENGINE_HOST=127.0.0.1`.

The outputs go to `$KOECODE_BUILD_DIR`, by default `../build/android-check` (outside `android/`). The first run
takes a few minutes; later ones, about one. The repository's CI (`.github/workflows/android.yml`, at the
repository's root) runs the same script.

## Running on an emulator

Create an AVD once, start it and install the app. Several emulators can be open at once, so always name the
device (`adb -s <serial>`, `ANDROID_SERIAL`):

```sh
avdmanager create avd -n koecode -d pixel_7 -k "system-images;android-35;google_apis;arm64-v8a"

# Start it (add -no-window to run it headless). -port fixes its serial: emulator-5584.
$ANDROID_HOME/emulator/emulator -avd koecode -port 5584 &
adb -s emulator-5584 wait-for-device

ANDROID_SERIAL=emulator-5584 ./gradlew installDebug
adb -s emulator-5584 shell am start -n ai.koecode.android/.MainActivity

# Links: a session's chat, or a pairing.
adb -s emulator-5584 shell am start -a android.intent.action.VIEW -d 'koecode://session/<engine>/<session>'
adb -s emulator-5584 shell am start -a android.intent.action.VIEW -d 'koecode://pair?h=<host>&p=8765&fp=<spki sha256>&t=<token>'

adb -s emulator-5584 emu kill   # shut it down
```

## Running on a device

1. On the phone, *Settings → About phone*: tap *Build number* seven times. Then, in *Developer options*, turn on
   *USB debugging* (or *Wireless debugging*).
2. Connect it by USB and accept the computer's key, or pair it over Wi-Fi: `adb pair <ip>:<pairing port>` with the
   code the phone shows, then `adb connect <ip>:<port>`.
3. `adb devices` lists its serial. Install and open the app:

   ```sh
   ANDROID_SERIAL=<serial> ./gradlew installDebug
   adb -s <serial> shell am start -n ai.koecode.android/.MainActivity
   ```

## Fake engines

The tests, and anyone trying the app without a real engine, use a fake KoeWire engine (`testing:fake-engine`) that
runs on the computer. An emulator reaches the computer's loopback at `10.0.2.2`.

```sh
scripts/fake-hosts.sh             # one fake engine on port 8767; Ctrl-C stops it
scripts/fake-hosts.sh --help      # every option
```

The engine prints one JSON line per event. Its first lines give its SPKI SHA-256 and **the pairing link**; open it
on the emulator:

```sh
adb -s emulator-5584 shell am start -a android.intent.action.VIEW \
    -d 'koecode://pair?h=10.0.2.2&p=8767&fp=<spki sha256>&t=fake-token&n=fake-engine'
```

To pair by PIN instead, open *Pair* in the app and type the address by hand (`10.0.2.2:8767`: the emulator
does not see the computer's LAN discovery) and enter `123456`. The sixth digit submits the PIN.

Useful options:

- `--scenario NAME`: the engine plays a scripted set of sessions, built from the protocol's fixtures. `demo`
  (engine «estudio») has a finished turn with a diff and markdown, a session waiting on a Bash permission, a
  question in two parts, an unread answer and a stopped shell; `demo-2` (engine «servidor») has a working session
  and an idle one; `demo-en` and `demo-2-en` are the same in English, and `store` and `store-en` are the Play screenshots' recipes app. A prompt sent is echoed and answered
  «Recibido: …»; permissions, questions, cancel, close, start, clear, delete and create do what they say.
- `--second`: a second engine on port + 1, playing `--second-scenario` (default `demo-2`).
- `--keep-window-open`: the pairing window stays open after a pairing, to pair again.
- `--state-dir DIR`: keeps the certificates and the paired devices between runs (default
  `$KOECODE_BUILD_DIR/fake-hosts`), so a paired emulator reconnects after a restart; delete it to start over.
- `--notice-seconds N`, `--fixtures`, `--beat-ms N`, `--duration-seconds N`, `--link-host HOST`.

With a scenario, each engine also takes plain HTTP commands on its port + 100:

```sh
curl http://127.0.0.1:8867/reset   # the scenario starts over; the clients are dropped and load it again
curl http://127.0.0.1:8867/drop    # the connections cut without a word
curl http://127.0.0.1:8867/down    # cut, and new connections refused: an engine that went away
curl http://127.0.0.1:8867/up      # back
# A device call to the app, as an agent's MCP tool makes it; prints the app's answer as JSON.
curl -d '{"session_id":"<session>","text":"hola"}' 'http://127.0.0.1:8867/device_rpc?method=clipboard.copy'
```

To run the instrumented tests by hand against them:

```sh
scripts/fake-hosts.sh --scenario demo --second --keep-window-open &
A=-Pandroid.testInstrumentationRunnerArguments
ANDROID_SERIAL=emulator-5584 ./gradlew connectedDebugAndroidTest \
    $A.koecodeFakeEngine=10.0.2.2:8767 $A.koecodeFakeEngine2=10.0.2.2:8768
# One class: add "$A.class=ai.koecode.android.NotificationActionTest"
```

Without the engines' addresses, the tests that need them are skipped (the smoke test still runs).

### Screenshots

`ScreenshotsTest` takes the app's screenshots against two fake engines; it is skipped unless asked:

```sh
KOECODE_SCREENSHOT_DEVICE=emulator-5584 scripts/screenshots.sh        # the main screens, light and dark, in $KOECODE_BUILD_DIR/screenshots-app
KOECODE_SCREENSHOT_DEVICE=emulator-5584 scripts/screenshots.sh play   # the Play listing's, in docs/screenshots/play
KOECODE_SCREENSHOT_DEVICE=emulator-5584 scripts/screenshots.sh microphone   # Play's video of the microphone in the background, in $KOECODE_BUILD_DIR/screenshots-microphone
KOECODE_SCREENSHOT_DEVICE=emulator-5584 scripts/screenshots.sh chat   # the chat's work thread, phone and tablet, light and dark, in $KOECODE_BUILD_DIR/screenshots-chat
KOECODE_SCREENSHOT_DEVICE=emulator-5584 scripts/screenshots.sh plans  # the plan view and its steps, phone and tablet, light and dark, in $KOECODE_BUILD_DIR/screenshots-plans
KOECODE_SCREENSHOT_DEVICE=emulator-5584 scripts/screenshots.sh settings  # Engine navigation and agent settings on phone and tablet in $KOECODE_BUILD_DIR/screenshots-settings
```

[`docs/release/screenshots.md`](docs/release/screenshots.md) explains the Play set.

## Architecture in brief

| Module | What it holds |
|---|---|
| `app` | `Application`, `MainActivity`, the composition root (`AppGraph`), navigation, notifications, device calls, and the screens as packages under `feature/` (sessions, chat, pairing, settings, terminal, files, git, tasks, knowledge, processes, web, voice). `voice` holds the Android audio services: capture, routes, Silero VAD, the system's recognizer and Parakeet, TTS and the `AudioTrack` output. Debug builds add voice commands over adb (`src/debug`). |
| `core:account` | The KoeCode account: signing in, its proof, the rule for having Pro and the push relay's permits (pure Kotlin/JVM) |
| `core:connection` | The connection to engines over KoeWire: identity, mutual TLS and pinning, pairing, reconnection and resync (pure Kotlin/JVM) |
| `core:state` | The state of every engine and its sessions, reduced from KoeWire events, and the dispatcher of the user's actions (pure Kotlin/JVM) |
| `core:voice` | The voice and audio-route state machines, ported from the iPhone with their tests, and every audio piece that needs no Android (pure Kotlin/JVM) |
| `core:text` | The agent's markdown as plain text, for the voice and the one-line previews (pure Kotlin/JVM) |
| `core:ui` | The theme and the shared composables (Android library) |
| `core:testtags` | The screens' test tags, shared by the instrumented tests and the minified smoke test |
| `testing:*` | The fake engine, the fixtures and helpers the tests share, and the minified smoke test's APK; never in the app |
| `third_party/termux-terminal` | Termux's terminal emulator and view (Apache-2.0), copied and adapted to a remote terminal ([`README.md`](third_party/termux-terminal/README.md)) |
| `third_party/tailcat-kotlin` | The Tailcat client (BSD-3), a pinned fork ([`VENDORED.md`](third_party/tailcat-kotlin/VENDORED.md)) |
| `buildSrc` | What the build files share: running the Go generators |

`koewire` is not copied here: `settings.gradle.kts` includes `../protocol/clients/kotlin/koewire` as a Gradle
included build, and the tests read the protocol's fixtures and its text catalog from `../protocol/schema/koewire`. A
change in the schema reaches Android by regenerating the client in `engine/`.

[`docs/android.md`](docs/android.md) covers state, connections and notifications.

## Texts

Visible texts are never written in code (the `text` and `lint` steps of `scripts/check.sh`), nor in `android/`: they
live once, for every app, in the common catalog [`../assets/texts`](../assets/texts/README.md), in English and
Spanish. The build generates `values/strings.xml` and `values-es/strings.xml` from it for each variant
(`generate<Variant>Texts` in `app/build.gradle.kts`), so the code reads `R.string.<key>` and `R.plurals.<key>` as
usual. A text is added or changed in `../assets/texts/source` (the area's `.en.arb` and `.es.arb`), with the same
key as the other apps for the same piece; a key only Android has carries `x-platforms: ["android"]` and its reason,
and `texts check` (the `texts` step) fails while no code names it: the catalog's rule «Unused keys», the same for every app. A catalog that breaks a rule fails the build, naming
`assets/texts`, the file and the key. What voice mode says aloud and the words it understands are in the catalog too,
in its area `spoken`, in every language of the voice: `core/voice`'s build generates them into `spoken.json`, which
`SpokenTable` reads ([`docs/android.md`](docs/android.md), «Texts»).

The engine's texts arrive as codes of its catalog (`../protocol/schema/koewire/texts.yaml`), and the app translates each
code with an `engine_text_<code>` string of a table of its own, which the build also generates from the common
catalog of texts, the English from `texts.yaml` and the Spanish from
[`../assets/texts/source/engine.es.arb`](../assets/texts/source/engine.es.arb) ([`docs/android.md`](docs/android.md),
«Texts of the engine»). A new code of the engine gets its Spanish there; until it does, the build fails naming it.

## License

KoeCode for Android is free software under the GNU General Public License, version 3 or later, with
an additional permission to combine it with the Google Play services client libraries, Firebase Cloud Messaging
and Google Play In-App Updates (Play Core). See [`LICENSE`](LICENSE), which the app shows from its copy
`app/src/main/assets/licenses/KoeCode.txt`. Copyright © 2026 Think Big Labs S.L.

Every Kotlin and Gradle Kotlin file starts with its license and copyright, and `scripts/check.sh` fails when one
does not:

```kotlin
// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
```

Termux's copy in `third_party/termux-terminal` keeps its own headers.

The third-party pieces it includes or downloads (Termux's terminal, the Silero VAD and Parakeet models, the
libraries) keep their own licenses, listed in [`NOTICE`](NOTICE). `koewire` and the protocol schema are under
the MIT license. The app shows every license under Settings › Licencias, from
`app/src/main/assets/licenses/catalog.json`; `LicenseCatalogTest` fails when a library of the release is missing
from it.

## Contributing

Issues and pull requests are welcome. Before opening a pull request:

- run `scripts/check.sh` (`--quick` for a change within one module), with an emulator if your change touches the screens, the connection or voice;
- write code, comments and commit messages in English; visible texts go to the common catalog,
  `../assets/texts/source` (the area's `.en.arb` and `.es.arb`, «Texts»), never in code;
- when behaviour or interface is in doubt, do what the iPhone app does (`../apple/iOS`, `../apple/Shared`), and say so
  in a comment that names the Swift file; a change to the voice or audio-route state machines must be made on
  both sides;
- a new library needs its entry in `app/src/main/assets/licenses/catalog.json` and, if the app ships it, in
  `NOTICE`.

Contributions follow the repository's [contribution rules](../CONTRIBUTING.md#licence-of-contributions) and its
[contributor licence agreement](../CLA.md).
