# Swift apps for macOS, iOS, iPadOS and watchOS

Read the root `AGENTS.md` and [architecture](docs/architecture.md).
See the [build instructions](README.md#building).
Keep session logic in the [engine](../engine/docs/engine.md). Apps run no servers.
Prefer existing files. Keep purchase flows on macOS and out of iOS and iPadOS.

- Start Swift files with `// SPDX-License-Identifier: GPL-3.0-or-later` and a copyright line.
- Use generated typed `L10n` accessors, never raw key lookups or handwritten `.strings`.
  Use `Spoken` and `SpokenTable` for voice.
- Use Logger categories in `Shared/Utilities/Log.swift` and `DiagnosticNames.queueLabel(_:)`.
  Keep publisher settings in `Config/Local.xcconfig` and read them through `PublisherConfig`.

## Checks from apple/

- Quick check with `scripts/check.sh --quick` selects Mac suites and builds iOS when affected.
- Full checks require both `scripts/check.sh` and `scripts/run-mac-tests.sh <derived-data-dir>`.
  Always use this isolated host for Mac unit tests. Plain `xcodebuild test` can interfere with a running app.
- After changing `Shared/Engine` or its dependencies, verify warning-free Swift 6 builds
  with `scripts/check.sh --only swift6-macos,swift6-ios`. Keep target language settings unchanged.
- For connection changes add `scripts/engine-scenarios.sh` and `scripts/ios-scenarios.sh`.
  See [tests and checks](README.md#tests-and-checks) for suite selection.
- Use only the shared KoeCode iPhone and iPad via `scripts/simulators.sh`.
  Use `scripts/simulators.sh run iphone -- <command>` for locking and automatic shutdown.
  Never clone, create or boot other devices or open Simulator. Leave previously running devices running.
