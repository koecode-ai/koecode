# Engine paths

The one table of where an engine keeps its data and which local address its clients dial: `cases.json`. It is test
data, not code. The engine (`engine/internal/platform`) decides these paths, and the desktop app's supervisor
(`desktop/crates/koe-engine-supervisor`) computes the same ones on its own, to find the engine it adopts or starts.
Both sides' tests read this file where it is, never a copy, so the two rules cannot drift apart: no test of either
side writes a name of its own. The `pipes` cases are text work, checked on every system; the `dirs` cases are checked
on the system they name, the engine's with the case's `home` or `localAppData` given to the rule instead of the
machine's.

## `dirs`: the state folder and the socket

- `system`: `macos`, `linux` or `windows`.
- `home`: the user's home folder (macOS and Linux). `localAppData`: the user's local application data folder
  (Windows' `FOLDERID_LocalAppData`), read from the shell's known folders, never from the environment.
- `env`: the environment variables of the case. Missing: none.
- `state`: the engine's state folder, without `--data-dir`.
- `socket`: the local socket's path, `engine.sock` in the state folder. On Windows it is the path the pipe's name is
  made from; no file is ever created there.
- `pipe`: on Windows, the named pipe the engine listens on and its clients dial.

## `pipes`: the local address on Windows

The engine's local address on Windows is a named pipe. `--socket` (and the supervisor's `KOE_ENGINE_SOCKET`) takes
either a pipe's name (`\\.\pipe\…`, any case), used as it is, or a path, whose pipe is `\\.\pipe\koecode-` and the
first 16 hex digits of the SHA-256 of the path with its ASCII letters in lower case (Windows' paths ignore case), its
separators as Windows takes them: each `/` a `\`, a run of them one (but the two that start a network path) and none
at the end but a root's (`C:\`). An engine and its clients derive the same name from the same state folder, as they
derive the same socket path on Unix.

Only `A`–`Z` are lowered; every other character stays as it is (`Á` is not `á`, `ẞ` is not `ß`). Each language's case
tables follow its own Unicode release, so lowering more would make the engine and the app name different pipes
whenever their releases differ, and they did (Rust 1.100 with Unicode 18, Go 1.27 with Unicode 17). Nothing is lost:
on Windows the socket's folder is first taken as the system names it (its final path: 8.3 names, junctions and links
followed, in the case the disk keeps), which no text case can show: each side tests it with a junction of its own.

- `address`: the absolute path or the pipe's name given.
- `pipe`: the pipe dialed.

## Changing the table

A new case goes in the same commit as the code that needs it, on both sides.

| Side | Test |
| --- | --- |
| Engine | `engine/internal/platform/enginepaths_test.go` (`TestEnginePathsDirs`, `TestEnginePathsPipes`) |
| Desktop | `desktop/crates/koe-engine-supervisor/src/config.rs` (`engine_paths`), `desktop/crates/koe-platform/src/local.rs` (`engine_paths`) |
