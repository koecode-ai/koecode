# Desktop updates

The Tauri updater reads `latest.json` from the endpoint in
[tauri.conf.json](../src-tauri/tauri.conf.json). The
[Windows override](../src-tauri/tauri.windows.conf.json) selects a separate
feed. Keep the two feeds independent when publishing.

The [manifest writer](../scripts/write-manifest.ts) associates packages
with platform keys and signatures. Sign the final artifact and upload it
before updating the feed. A matching version number alone cannot authorize
installation. The updater checks the package signature against the embedded
public key and requires a signed version.

For version 3.0.0 and build 30005, publish packages with 3.0.0-30005 in their
names and sign with --app-version 3.0.0+30005. The feed announces that same
signed value. Packaged apps compare SemVer precedence first and numeric builds
on ties. Development builds without a number use Tauri's default comparison.

The desktop package carries the engine. Its JSON version report includes the
build used to refresh the service copy on Windows and AppImage. When the local
engine reports an older build or lacks a build at the same version, the app
requests an idle restart. The Debian package replaces the engine in place.
Keep loopback test endpoints confined to test builds.

The updater's key is not the one of Windows' own signature. The
[signing workflow](../../.github/workflows/release.yml) makes an installer signed for
Windows and without a `.sig`. Whoever publishes adds it on their own machine, where the key is,
with [`scripts/release publish windows`](../../docs/release.md#publish).
It must be the last change to the file.
