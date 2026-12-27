# Working on KoeCode

Read the [contribution rules](CONTRIBUTING.md#conventions) before editing, especially
for English code and docs, test coverage, commits and licence headers.
Check the [licence for your folder](CONTRIBUTING.md#licence-of-contributions).
Use the [build table](README.md#build-from-source) for setup and local builds.

## Where to start

Read the local `AGENTS.md` for each area you touch, even when starting at the root.

- `engine/` owns sessions and their state. The apps are KoeWire clients.
- `apple/`, `android/` and `desktop/` own platform UI.
- [protocol](protocol/schema/README.md) defines KoeWire. Edit the schema and [regenerate clients](CONTRIBUTING.md#where-things-are).
  [Verify generated code](CONTRIBUTING.md#local-builds) before committing.
- [assets](assets/README.md) holds shared sources and behavior cases. Read the affected directory's README.
- CI workflows live in `.github/workflows/` and shared scripts in `scripts/`.
- Use relative paths between components.
- In human-readable text use “KoeWire” and “the old protocol”. Give version numbers only when essential.
  Use `KoeWire` or `koewire` in code.

## Shared changes

- Write UI text once in English and Spanish in [the catalog](assets/texts/README.md).
  Use its `spoken` area for speech and recognition. Never hardcode strings or maintain app-local translations.
  From the root run `go -C assets/texts run ./cmd/texts swift` after key changes.
  Repeat with `typescript` and `cli` in place of `swift` to refresh desktop keys and CLI messages.
- Update both languages in `assets/guide/source/` following the [guide README](assets/guide/README.md) when documented behavior changes.
  Builds generate guide pages, indexes and localized tables. Keep generated bundles out of source.
- For `agents`, `mobile-apps`, `project-icons` and `home`, run `go -C assets/<folder> run ./cmd/generate`.
  For [release notes](assets/whatsnew/README.md) run `python3 assets/whatsnew/generate.py`.
- Update shared cases alongside behavior and run the consuming clients' tests.
  Never edit generated outputs by hand.

## Checks and commits

- Start with the component's quick command. `scripts/changed-files.sh`
  includes branch changes since the merge base, staged and unstaged edits and new unignored files.
  Append `--base <ref>` to override the usual base (`origin/main`, falling back to `main`).
- Run full checks for cross-component changes, KoeWire,
  concurrency, connections, session state, permissions, security, program execution or storage.
  After a correction rerun quick checks and rerun affected tests.
- Follow the [commit conventions](CONTRIBUTING.md#conventions).
