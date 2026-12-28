# Signing an engine release

Follow the [release sequence](../../docs/release.md). Run
`scripts/release-docs-check.sh` from `engine/` after changing inputs.

## 2. What GitHub does

The [Signed builds](../../.github/workflows/release.yml) workflow builds the
engine and every app of a version tag, signs them for their systems and
leaves them as artifacts for 30 days. It sends the iPhone and Android apps
to their stores (§8) and publishes nothing else. Whoever publishes the
rest takes it with [`scripts/release publish`](../../docs/release.md#publish),
on their own machine, where the keys that sign the updates are: the
engine's, the desktop app's and the Mac app's. They are never on GitHub.

Protect the `release` environment so that only `v*` tags reach it. Add a
ruleset for `v*` tags that lets only administrators create, move and delete
them. The environment holds every secret below, and the variables that go
into the apps: only an administrator changes it, while anybody with write
access changes the repository's variables.

What a build runs of others, such as packages and build phases, never has the
key that notarizes and uploads nor Android's: other jobs do that with what the
build left. No job of this workflow uses a cache.

A release always needs every binary. There are no beta releases: a version
is [tried](../../docs/release.md#try-a-version-before-it-is-public) with the
files that will be published.

A published binary is never rewritten. After a publication cut in the middle,
publish the same build again: it goes on if what is already there is the same,
byte for byte, and otherwise uploads nothing.

## 3. The Ed25519 release keys

Run `go run ./tools/releasetool keygen -out DIR` twice with different
private directories outside the checkout. Put only the current and next
public keys in `packaging/keys/release.pub` before building. Keep the next
private key offline. Use the current private key to sign the
[manifest](../packaging/manifest.md).

## 6. Apple signing

The [action](../../.github/actions/apple-signing/action.yml) puts the
certificate in a keychain of that run, which a last step deletes. An app
also needs its provisioning profiles, one for each bundle id, in one
`.tar.gz`. With them
[publisher-config.py](../../apple/scripts/publisher-config.py) sets the
project to be signed by hand: no job has an Apple account nor a key that
can create certificates. The engine and the Mac app are
[notarized](../packaging/notarize.sh) by one script, the app in a job where
Xcode builds nothing.

## 7. Windows signing

KoeCode signs its own Windows files with
[Azure Artifact Signing](https://learn.microsoft.com/en-us/azure/artifact-signing/how-to-signing-integrations).
The [action](../../.github/actions/windows-signing/action.yml) logs in
through OIDC as a managed identity, with no stored password, and
[one script](../../scripts/windows-signing.ps1) signs and checks. The
engine and the desktop app share both. A run fails if a file is not
validly signed by Think Big Labs or has no timestamp. The two ConPTY
images keep their Microsoft signatures. Native builds check them before
embedding, and the installed app check requires both files signed by
Microsoft Corporation. Cross builds verify the same pinned bytes.

## 8. The stores

Once every piece of a version is good, two jobs of the same workflow send the
iPhone app to TestFlight and the Android app to a draft of the internal test.
Each builds nothing and reads only its own credential. A rehearsal goes to
neither. The App Store Connect key is the one that notarizes. Google Play is
reached through OIDC as a service account, with no stored key.

## 10. Reference: every secret and variable

Secrets and variables go in the environment `release`. Only the desktop app's
two TelemetryDeck variables go in the repository, because its packages are
built outside the environment. A variable missing from the environment is
taken from the repository, so leave none of the others there.

| Name | Kind | Read by | Purpose |
|---|---|---|---|
| `KOECODE_SIGN_P12` | secret | `release.yml` (engine-darwin, mac-build, mac), `apple-signing.sh` | The Developer ID Application certificate with its private key, the `.p12` in base64. |
| `KOECODE_SIGN_P12_PASSWORD` | secret | `release.yml` (engine-darwin, mac-build, mac), `apple-signing.sh` | The `.p12`'s password. |
| `KOECODE_MAC_PROFILES` | secret | `release.yml` (mac-build) | The Developer ID provisioning profile of the Mac app, in a `.tar.gz` in base64. |
| `KOECODE_IOS_P12` | secret | `release.yml` (ios) | The Apple Distribution certificate with its private key, the `.p12` in base64. |
| `KOECODE_IOS_P12_PASSWORD` | secret | `release.yml` (ios) | The `.p12`'s password. |
| `KOECODE_IOS_PROFILES` | secret | `release.yml` (ios) | The App Store provisioning profiles of the iPhone app, the watch app and their extensions, in one `.tar.gz` in base64. |
| `KOECODE_NOTARY_KEY_ID` | secret | `release.yml` (engine-darwin, mac, app-store-connect), `notarize.sh` | The Key ID of an App Store Connect API key with the Developer role. By hand: an environment variable. |
| `KOECODE_NOTARY_ISSUER_ID` | secret | `release.yml` (engine-darwin, mac, app-store-connect), `notarize.sh` | The App Store Connect API Issuer ID. By hand: an environment variable. |
| `KOECODE_NOTARY_KEY` | secret | `release.yml` (engine-darwin, mac, app-store-connect), `notarize.sh` | The content of `AuthKey_<KeyID>.p8`. By hand, `KOECODE_NOTARY_KEY_FILE` is simpler. |
| `KOECODE_UPLOAD_KEYSTORE` | secret | `release.yml` (android) | The keystore of Android's upload key, in base64. |
| `KOECODE_UPLOAD_STORE_PASSWORD` | secret | `release.yml` (android) | The keystore's password. |
| `KOECODE_UPLOAD_KEY_PASSWORD` | secret | `release.yml` (android) | The upload key's password. In a PKCS12 keystore it is the keystore's. |
| `KOECODE_UPLOAD_KEY_ALIAS` | variable | `release.yml` (android) | The upload key's alias. |
| `KOECODE_AZURE_CLIENT_ID` | secret | `release.yml` (engine-windows, windows) | The client ID of the Azure managed identity used for signing, with a federated credential for the environment `release`. |
| `KOECODE_AZURE_TENANT_ID` | secret | `release.yml` (engine-windows, windows) | The Azure tenant (directory) ID of that managed identity. |
| `KOECODE_AZURE_SUBSCRIPTION_ID` | secret | `release.yml` (engine-windows, windows) | The Azure subscription of the Artifact Signing account. |
| `KOECODE_SIGNING_ENDPOINT` | variable | `release.yml` (engine-windows, windows) | The Artifact Signing account's regional endpoint, e.g. `https://weu.codesigning.azure.net`. |
| `KOECODE_SIGNING_ACCOUNT` | variable | `release.yml` (engine-windows, windows) | The Artifact Signing account's name. Signing stops if it is empty. |
| `KOECODE_SIGNING_PROFILE` | variable | `release.yml` (engine-windows, windows) | The account's certificate profile, public trust, in the name of Think Big Labs. |
| `KOECODE_PLAY_IDENTITY_PROVIDER` | variable | `release.yml` (google-play) | The Google Cloud workload identity provider that trusts the environment `release`: `projects/…/locations/global/workloadIdentityPools/…/providers/…`. |
| `KOECODE_PLAY_SERVICE_ACCOUNT` | variable | `release.yml` (google-play) | The email of the service account invited to Google Play. |
| `KOECODE_PLAY_TOKEN` | environment | `release.yml` (google-play), `upload-play.py` | The access token Google gives that run. Nothing to set. |
| `KOECODE_TELEMETRYDECK_APP_ID_MACOS` | variable | `release.yml` (mac-build) | The TelemetryDeck app id of the Mac app. An official app is not built without its id. |
| `KOECODE_TELEMETRYDECK_APP_ID_IOS` | variable | `release.yml` (ios) | The TelemetryDeck app id of the iPhone app. |
| `KOECODE_TELEMETRYDECK_APP_ID_ANDROID` | variable | `release.yml` (android-build) | The TelemetryDeck app id of the Android app. |
| `KOECODE_TELEMETRYDECK_APP_ID` | environment | `release.yml` (android-build), Android's build | The same id, by the name Android's build reads. Nothing to set. |
| `KOECODE_TELEMETRYDECK_APP_ID_DESKTOP` | variable | `release.yml` (linux, windows-build) | The TelemetryDeck app id of the desktop app. In the repository. |
| `KOECODE_TELEMETRYDECK_NAMESPACE` | variable | `release.yml` (linux, windows-build, android-build) | Optional: the TelemetryDeck namespace. In the repository for the desktop app and in the environment for Android. |
| `KOECODE_SPARKLE_FEED_URL` | environment | `release.yml` (mac-build) sets it | The [feed](../../docs/release.md#every-public-address) the Mac app looks for updates in. Nothing to set. |
| `KOECODE_SPARKLE_PUBLIC_KEY` | variable | `release.yml` (mac-build) | The public half of the existing key that signs Mac update archives. The workflow sets the [feed URL](../../docs/release.md#every-public-address). |
| `KOECODE_FIREBASE_APPLICATION_ID` | variable | `release.yml` (android-build) | The Firebase app id of the Android app, for its push alerts. Every app carries it. |
| `KOECODE_FIREBASE_API_KEY` | variable | `release.yml` (android-build) | The Firebase API key of the Android app, for its push alerts. Every app carries it. |
| `KOECODE_FIREBASE_PROJECT_ID` | variable | `release.yml` (android-build) | The Firebase project id of the Android app, for its push alerts. Every app carries it. |
| `KOECODE_FIREBASE_SENDER_ID` | variable | `release.yml` (android-build) | The Firebase project number of the Android app, for its push alerts. Every app carries it. |
| `KOECODE_TEAM_ID` | environment | `sign-darwin.sh`, `apple-signing.sh`; `release.yml` sets it | The team the signature must carry. |
| `KOECODE_PROFILES` | environment | `apple-signing.sh`; `release.yml` sets it through the action | The profiles of the app being built. |
| `KOECODE_SIGN_IDENTITY` | environment | `sign-darwin.sh`, `apple/scripts/release.sh`; `apple-signing.sh` sets it from the `.p12` | The signing identity, `Developer ID Application: …` or its SHA-1, as `security find-identity -v -p codesigning` shows it. Only set by hand. |
| `KOECODE_SIGN_KEYCHAIN` | environment | `sign-darwin.sh`; `apple-signing.sh` sets it to its temporary keychain | Optional: the keychain that holds the identity. By hand, the search list is used. |
| `KOECODE_UPLOAD_STORE_FILE` | environment | Android's `release.sh`; `release.yml` sets it | The path of the upload keystore. |
| `KOECODE_NOTARY_KEY_FILE` | environment | `notarize.sh` | By hand only: the path of `AuthKey_<KeyID>.p8`, instead of its content in `KOECODE_NOTARY_KEY`. |
| `KOECODE_NOTARY_PROFILE` | environment | `notarize.sh` | By hand only: the name of a notarytool keychain profile of the team, instead of the three values of the API key. |
| `KOECODE_NOTARY_TIMEOUT` | environment | `notarize.sh` | Optional: how long to wait for Apple's answer (`1h` by default; notarytool's format, e.g. `30m`). |
| `KOECODE_RELEASE_KEY` | environment | `publish.sh` and `releasetool` unless `--key` is given | The private Ed25519 release key, the PEM text of `release.key`. `scripts/release` gives its file instead. |
| `KOECODE_RELEASE_BUCKET` | environment | `publish.sh` unless `--bucket` is given | The bucket's name. |
| `KOECODE_RELEASE_DISTRIBUTION` | environment | `publish.sh` unless `--distribution` is given | The CloudFront distribution's ID, `E…`. |
| `AWS_PROFILE` | environment | `publish.sh`, the aws CLI | The aws CLI profile of whoever publishes. |
| `AWS_REGION` | environment | `publish.sh` unless `--region` is given | The bucket's region. |

## 11. Rotating and revoking the keys

Sign the transition release with the preinstalled next key. Ship that
key and a fresh successor in the new build. Check upgrades from a build
that trusts the transition key. Older installations still trust the old
key until replaced. If it leaked, suspend publishing, revoke distribution
access and provide an independently verified installation path.
