# Tauri desktop app for Windows and Linux

Read the root `AGENTS.md`, [setup and source map](README.md)
and [development and CI](docs/development.md) before changing the React app or Rust host.

- Use `t("key", …)` from `@koe/texts`. Map computed choices to literal keys.
  Never cast with `as TextKey` or edit generated `packages/texts/src/generated/keys.ts`.
  Use `spokenText(language, "spoken_…", …)` from `@koe/voice` for speech.
- From `desktop/`, run `scripts/check.sh --quick` for affected checks including
  TypeScript and changed Vitest tests or Rust formatting, Clippy and affected crate tests.
  Run `scripts/check.sh` for full checks including Vite, Tauri, release checks and real engines.
