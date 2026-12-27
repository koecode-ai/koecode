# Desktop checks

Follow the [build instructions](../README.md) before running tests.
From `desktop/`, use `scripts/check.sh --quick` for a branch or
`scripts/check.sh` for the full suite.

- Run `npm run typecheck` across packages. Use `npx vitest run packages/sessions`
  to focus on session rendering.
- Run `scripts/build-engine.sh` before testing native integration. Use
  `cargo test --locked -p koe-voice` to exercise the audio crate.
- Run `scripts/check.sh --only tauri` for the desktop shell.

## Run the app

| Command | Engine it uses | Data it touches |
| --- | --- | --- |
| `npm run dev` | The one in `src-tauri/binaries/`, which `scripts/build-engine.sh` leaves there | Only a folder of its own, `$KOE_DEV_DIR` or `/tmp/koe-dev` |
| `npm run dev:web` | None: only the page, in a browser | None |
| An installed package | The one inside it | Your own app data and sessions |

Each feature of the window adds its line to [`features.ts`](../app/src/features.ts), and each
native plugin its line to [`lib.rs`](../src-tauri/src/lib.rs).

The window build generates the guide from [shared sources](../../assets/guide/).
Set `KOE_GO` if Go is outside PATH. Rebuild after changing source assets.

For distribution, follow the [release procedure](../../docs/release.md)
and check the [update feed](updates.md) for the target system.
