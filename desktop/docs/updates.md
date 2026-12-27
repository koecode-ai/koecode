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

The desktop package carries the engine. Update both through the app.
Keep loopback test endpoints confined to test builds.

The updater's key is not the one of Windows' own signature. The
[signing workflow](../../.github/workflows/release.yml) makes an installer signed for
Windows and without a `.sig`. Whoever publishes adds it on their own machine, where the key is,
with [`scripts/release publish windows`](../../docs/release.md#publish).
It must be the last change to the file.
