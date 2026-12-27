# Android (Kotlin and Compose)

Read the root `AGENTS.md`, the [build instructions](README.md) and
[Android architecture](docs/android.md). Match iPhone behavior unless there is a reason to differ.

- Start Kotlin and Gradle Kotlin sources with the GPL-3.0-or-later SPDX line and copyright.
  Preserve third-party headers.
- Use generated `R.string` and `R.plurals`, never handwritten `strings.xml`.
  Voice uses `SpokenText` and `SpokenTable` with the generated `spoken.json`.
- From `android/`, run `scripts/check.sh --quick` for affected modules and dependents.
  Run `scripts/check.sh` for full checks including lint, tests, saved Tailcat cases and release builds.
  For screen, connection or voice changes use `KOECODE_CHECK_AVD=<avd> scripts/check.sh` with an existing emulator.
- Separately run `scripts/check.sh --only fuzz` before releases and after changes to `third_party/tailcat-kotlin`.
