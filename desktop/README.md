# KoeCode for Windows and Linux

The Tauri app bundles the [engine](../engine/) and uses the generated
[TypeScript client](../protocol/clients/typescript/koewire) for KoeWire.

## Build

Use Node 22+, npm, stable Rust and the Go version in `../engine/go.mod`.
On Windows 10 22H2 or Windows 11 (x64), install the MSVC Rust toolchain, Visual Studio C++ build tools,
Windows SDK, WebView2 and Git Bash. On Ubuntu install build-essential,
pkg-config, libssl-dev, libwebkit2gtk-4.1-dev, librsvg2-dev,
libayatana-appindicator3-dev, libxdo-dev and libasound2-dev.

From `desktop/` in Bash, build a local debug app without signing.

```sh
npm ci
scripts/build-engine.sh
npx tauri build --debug --no-bundle --ci
```

Run `npm run dev` for development or `scripts/check.sh --quick` to check a change.
See [Development, packages and CI](docs/development.md) for the full checks,
package tests and release artifacts. Before removing a Linux package, each
user who ran the app should run `koecode service uninstall` to remove its user service.

## Source map

- `app/` connects the React features in `packages/` to the Tauri host in `src-tauri/`.
- `crates/` handles native services, including engine startup, networking and [audio](crates/koe-voice/).
- See [engines](packages/engines/), [project tools](packages/project/),
  [voice mode](packages/voice/), [the guide](../assets/guide/) and [updates](docs/updates.md).
