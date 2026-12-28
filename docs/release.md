# Releasing KoeCode

From the repository root, edit only `release.json`. Reserve a new shared integer build for
every published app build and every store upload, including retries. Desktop
apps can keep their patch when the bundled engine or app changes. A desktop app always builds its own engine from the
same checkout with the app version. KoeWire determines mobile compatibility.
Run `scripts/release sync`, review the generated changes, then
`scripts/release check`. Commit them together. Never edit generated versions.

Development engines use the short Git revision, with `-dirty` for changes
to tracked engine files. Apple development builds show the commit count.
Only release builds and rehearsals explicitly set `KOE_VERSION` or
`KOE_ENGINE_VERSION` and the Apple build override `KOE_BUILD_NUMBER`.

Name the tag `v` and the highest version among the pieces that change, `v3.0.1`. If a previous build already
took that name, add a number: `v3.0.1-2`.

## Rehearse

Run `scripts/release` for all pieces or `scripts/release rehearse engine`
for one. Other choices are mac, ios, android, linux and windows.
Use `--out PATH` for a new output directory. Non-Windows rehearsals require the publisher’s remote
worker launcher, which is absent from source exports. The Windows app is built only on GitHub.
Missing workers make the overall run fail while preserving successful outputs.

Each piece has a JSON inventory with SHA-256 digests. The engine worker
serves two signed builds on loopback, installs the first without a service,
updates it and checks the executable. It discards the temporary home, second
release and signing key. Linux builds Linux and Windows engines. Darwin
requires the Apple worker. Apple rehearsal uses ad hoc signing, with a test
ZIP for iOS. Android and Tauri use temporary keys. Nothing from rehearsal
can be promoted. No tags, notarization, store submissions or uploads occur.

## Build and sign on GitHub

Run the [Signed builds](../.github/workflows/release.yml) workflow by hand on a tag, for `all` pieces or for some,
separated by spaces:

```sh
gh workflow run release.yml --ref v3.0.1 -f pieces="mac linux"
```

It builds each piece, signs it for its system, notarizes what goes to a Mac and leaves everything as artifacts
of the run for 30 days, for the stores to approve their apps meanwhile. It does not have the keys that sign the updates.
An app is not built without its [release notes](../assets/whatsnew/README.md) reviewed or its TelemetryDeck app id. The
build number of the Mac and mobile apps must be above that of every version tagged before.
[Its secrets and variables](../engine/docs/release.md#10-reference-every-secret-and-variable) are listed apart.

For a rehearsal use a tag with `rehearsal` in its name, such as `v3.0.1-rehearsal.1`. With it checked out,
`scripts/release rehearse --tag v3.0.1-rehearsal.1` does all of a publication but the upload. It signs the desktop app's
updates with a temporary key and leaves out the engine's and the Mac app's, which only their real key can sign.
A rehearsal's tag is never published.

### The stores

When every piece asked for is built and signed, and the engine's tests pass, the same run sends the iPhone app to
TestFlight and the Android app to Google Play, as a draft of the internal test. Nobody receives them until you release
them in each store. An internal TestFlight group with automatic distribution would receive its build at once.

Each store has a job of its own. If one fails, *Re-run failed jobs* on the run's page, or `gh run rerun RUN --failed`,
sends only that one again, and the other pieces can be downloaded and published in the meantime. *Re-run all jobs* builds
everything again with the same build number, which both stores refuse: reserve a new one and a new tag instead.

## Try a version before it is public

There is no separate test version: who tries it gets the files that will be published. With the tag checked out:

```sh
scripts/release download --tag v3.0.1 --out ~/KoeCode-3.0.1
```

It checks everything as `publish` does, uploads nothing and needs only `gh`. Each piece has its folder: the Mac's disk image,
the Linux packages and the Windows installer are signed and ready to hand out. Before the engine is published only its bare
binary can be, because its installers download it from get.koecode.ai. The folder also has the Mac's and iPhone's
debug symbols, which are worth [keeping](#read-a-crash-report).

Publish later with `--from ~/KoeCode-3.0.1`: it takes from GitHub those same builds, which `builds.json` names, even if
the workflow has run again. Without it, `publish` refuses to choose when the tag has several builds of a piece. If
a desktop build needs a fix, increase the build number and use a new tag, for example v3.0.0-2.
Mac, Windows and Linux accept a newer build of the same version. Publish only those pieces
when the standalone engine and mobile apps are unchanged.

## Make a Mac disk image outside a release

`scripts/release package mac` makes `package/KoeCode-VERSION-BUILD.dmg`, signed,
notarized and stapled like a release. It makes no Sparkle archive or appcast and
uploads nothing except the notarization request to Apple. It needs the same clean
checkout, Apple configuration and signing settings as `build mac` and `sign mac` below, and `KOE_LAST_BUILD`, the last build number
assigned. The image uses up its build number, though
nothing is published: reserve a new one before the next package or release.

Building, packaging or publishing an app also needs the [release notes](../assets/whatsnew/README.md)
of its version, reviewed. Release builds do not show a draft.

## Read a crash report

Every Mac and iOS build, rehearsals included, leaves its debug symbols in
`symbols/PIECE/KoeCode-PIECE-VERSION-BUILD-symbols.zip` in the output directory,
outside the folders that are uploaded. Keep that file private for as long as the build
is in use. It cannot be made again: another build has other UUIDs. The build
fails if the app or one of its extensions has no matching dSYM.

- For the apps, unpack it where Spotlight indexes and open the report in Xcode, or run
  `atos -arch arm64 -o KoeCode.app.dSYM -l LOAD_ADDRESS ADDRESS`.
- A panic of the engine already names its functions, files and lines. Go keeps
  that table in the binary, also without the symbol tables the build leaves out.
  For the bare addresses of a system report, take the slice of the `koecode` in the zip
  with `lipo koecode -thin arm64 -output engine`. Subtract the load address the report gives
  from each address, add `0x100000000` and pass them to `go tool addr2line engine`.
  C code linked into the engine has no line information.

## Publish

With the tag checked out, in a clean checkout, on the machine that holds the keys of the updates, once
the stores have approved their apps, so that everything comes out at once:

```sh
scripts/release publish --tag v3.0.1 --from ~/KoeCode-3.0.1
```

It publishes the engine and the Mac, Linux and Windows apps, or only those you name: `scripts/release publish mac linux
--tag v3.0.1`. In this order, it:

1. takes from GitHub what a good run on that tag left of each piece: the builds of the folder you give with `--from`, or
   those of the run you give with `--run`, or the only ones there are. It checks that it was that workflow, that tag and
   the commit checked out here, that each file has the SHA-256 GitHub recorded, and the version and build number. The
   engine for macOS, the Mac app and its disk image must be signed by our team, the last two notarized, and the app must
   look for its updates where they are published. A desktop app must be newer than the published one
2. shows the pieces, their files, who ran the build and where each goes, and goes on only once you type the tag
3. signs the updates, asking for the keys' passwords, and checks each signature against the public key the
   published apps carry
4. uploads the engine, the Mac app and the desktop apps, each feed after its files

If anything fails before the fourth step, nothing is published. If an upload fails, it says what is out and the order
that publishes the rest. An engine cut in the middle goes on only with the same build, so give `--from` or `--run` if
the workflow has run again since.

The Mac app's build number must be above that of every version tagged before, or of `KOE_LAST_BUILD` if
it is higher.

It needs `gh`, logged in, the aws CLI and Node, and these settings, in the environment or in
`~/.config/koecode/release.env` as `NAME=value` lines. That file holds paths and names, never a key:

| Setting | For | What it is |
| --- | --- | --- |
| `KOECODE_RELEASE_KEY_FILE` | engine | File of the engine's [release key](../engine/docs/release.md#3-the-ed25519-release-keys) |
| `KOECODE_RELEASE_BUCKET` | engine, mac, linux, windows | Bucket of get.koecode.ai |
| `KOECODE_RELEASE_DISTRIBUTION`, `AWS_REGION` | engine | Its CloudFront distribution and region |
| `TAURI_SIGNING_PRIVATE_KEY_PATH` | linux, windows | File of the desktop app's update key |
| `GENERATE_APPCAST` | mac | Sparkle's `generate_appcast`, which takes its key from the keychain |
| `DEPLOY_S3_BUCKET` | mac 3.0.0 only | Website bucket for the legacy feed |
| `AWS_PROFILE` | all of them | Optional: the aws CLI's profile |

## Every public address

Apps already installed look at these addresses, so none may move after a release. What is overwritten is served for five
minutes from a cache. The rest never changes under its name. `scripts/test_release.py` fails if an app looks where
`scripts/release` does not publish, or if this table differs from what it uploads for the Mac, Linux and Windows apps.

| Address | What | On each version | Looked at by |
| --- | --- | --- | --- |
| `https://get.koecode.ai/install.sh`<br>`https://get.koecode.ai/install.ps1` | The engine's installers for macOS and Linux, and for Windows | Overwritten | People, and the guides |
| `https://get.koecode.ai/stable.json`<br>`https://get.koecode.ai/stable.json.sig` | The engine's latest version: its [manifest](../engine/packaging/manifest.md) and signature | Overwritten | The engine and its installers |
| `https://get.koecode.ai/releases/vVERSION/koecode-SYSTEM-ARCH` | The engine's binaries, with `.exe` on Windows | New, immutable | The manifest |
| `https://get.koecode.ai/models/SHA-256/FILE` | Voice models, uploaded apart | Untouched, immutable | The Linux, Windows and Android apps |
| `https://get.koecode.ai/models/NOTICE.txt` | The models' licences, uploaded apart | Untouched | People |
| `https://get.koecode.ai/desktop/windows/latest.json` | The Windows app's feed | Overwritten | The Windows app |
| `https://get.koecode.ai/desktop/windows/KoeCode-windows-x64.exe` | The link to download the last installer | Overwritten | People, and the website |
| `https://get.koecode.ai/desktop/windows/KoeCode_VERSION-BUILD_x64-setup.exe`<br>`https://get.koecode.ai/desktop/windows/KoeCode_VERSION-BUILD_x64-setup.exe.sig` | Each build's installer and its update signature | New, immutable | The feed |
| `https://get.koecode.ai/desktop/windows/windows.json` | The SHA-256 of the last publication | Overwritten | People |
| `https://get.koecode.ai/desktop/linux/latest.json` | The Linux app's feed | Overwritten | The Linux app |
| `https://get.koecode.ai/desktop/linux/KoeCode-linux-x64.deb`<br>`https://get.koecode.ai/desktop/linux/KoeCode-linux-x64.AppImage` | The links to download the last packages | Overwritten | People, and the website |
| `https://get.koecode.ai/desktop/linux/koecode_VERSION-BUILD_amd64.deb`<br>`https://get.koecode.ai/desktop/linux/koecode_VERSION-BUILD_amd64.deb.sig`<br>`https://get.koecode.ai/desktop/linux/koecode_VERSION-BUILD_amd64.AppImage`<br>`https://get.koecode.ai/desktop/linux/koecode_VERSION-BUILD_amd64.AppImage.sig` | Each build's packages and their update signatures | New, immutable | The feed |
| `https://get.koecode.ai/desktop/linux/linux.json` | The SHA-256 of the last publication | Overwritten | People |
| `https://get.koecode.ai/desktop/mac/appcast.xml` | Sparkle feed from 3.0 onward | Overwritten | The Mac app |
| `https://get.koecode.ai/desktop/mac/KoeCode.dmg` | The link to download the last disk image | Overwritten | People, the website and the Mac app's button |
| `https://get.koecode.ai/desktop/mac/KoeCode-VERSION-BUILD.zip` | Each build's update | New, immutable | The feed |
| `https://get.koecode.ai/desktop/mac/KoeCode-VERSION-BUILD.dmg` | Each build's disk image | New, immutable | People |
| `https://get.koecode.ai/desktop/mac/mac.json` | The SHA-256 of the last publication | Overwritten | People |
| `https://koecode.ai/downloads/appcast.xml` | Copy of the 3.0.0 feed | Each 3.0.0 build | Mac 2.1 |

The iPhone and Android apps update from their stores.

Keep `https://koecode.ai/downloads/KoeCode.dmg` working with an exact-path HTTP 302 to
`https://get.koecode.ai/desktop/mac/KoeCode.dmg` at the website edge once the new DMG is live.
Leave historical downloads in place.

### Moving installed Macs to the new feed

The official Mac build sets SUFeedURL in the release workflow and keeps the existing Sparkle public key.
For 3.0.0, use a build above 404. Publish the immutable ZIP and DMG first, then the stable DMG and inventory,
then the new feed. The final upload copies that XML to the old feed. Keep the 3.0.0 ZIP available.
Later releases only write to get. A redirect to the latest feed could skip the intended upgrade from 2.1 to 3.0.

[Sparkle](https://sparkle-project.org/documentation/publishing/) follows the absolute enclosure URL.
[EdDSA](https://sparkle-project.org/documentation/) authenticates the archive bytes independently of the host.
Feed signing is separate. After installation the next check uses the new app’s SUFeedURL.

## Build a signed piece by hand

`scripts/release build PIECE --out DIR`, for mac, ios, android or linux, is what the workflow runs. It leaves the Mac app
without notarizing and Android's unsigned, and `scripts/release sign PIECE --from DIR/PIECE --out OTHER` ends them. They
need a clean checkout. What they leave cannot be published: `publish` only takes GitHub's.

- Apple requires `KOE_TEAM` and an export-only `KOE_EXPORT_OPTIONS` plist for the platform. `sign mac` needs
  `KOE_TEAM`, `KOECODE_SIGN_IDENTITY` and the credentials of [notarize.sh](../engine/packaging/notarize.sh).
- An app stops before compiling without its TelemetryDeck app id. Apple reads
  `KOECODE_TELEMETRYDECK_APP_ID_MACOS` or `_IOS` from `apple/Config/Local.xcconfig`. Android reads
  `koecode.telemetryDeckAppId` from `android/local.properties`, or else `KOECODE_TELEMETRYDECK_APP_ID`.
  Linux reads `KOECODE_TELEMETRYDECK_APP_ID_DESKTOP` from the environment. Git ignores those files, so a new
  worktree or a build host has none. Rehearsals and builds from source need no id and send nothing.
  The engine has no telemetry.
- `sign android` takes the [upload key](../android/docs/release/signing.md) from `KOECODE_UPLOAD_*`.
  Review the [release documentation](../android/docs/release/).

## Platform references

[Apple build numbers](https://developer.apple.com/documentation/bundleresources/information-property-list/cfbundleversion)
and [notarization](https://developer.apple.com/documentation/security/notarizing-macos-software-before-distribution),
[Sparkle EdDSA signatures](https://sparkle-project.org/documentation/),
[Tauri signed updates](https://v2.tauri.app/plugin/updater/),
[Play version codes](https://developer.android.com/studio/publish/versioning)
and [upload signing](https://developer.android.com/studio/publish/app-signing),
[Microsoft Artifact Signing](https://learn.microsoft.com/en-us/azure/artifact-signing/quickstart).
