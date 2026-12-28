# Copied: Termux's terminal emulator and view

The process terminal's renderer. These are two libraries of Termux, copied
and adapted. They are not a dependency.

| | |
|---|---|
| Origin | <https://github.com/termux/termux-app>, folders `terminal-emulator/` and `terminal-view/` |
| Tag | `v0.118.3`, the latest stable when copied (later tags are betas) |
| Commit | `5b657c6adf4304e5198951ce815fe0205dcac29c` |
| Copied on | 2026-11-11 |
| License | Apache-2.0 ([`LICENSE`](LICENSE), [`NOTICE`](NOTICE)) |
| Gradle projects | `:termux-terminal-emulator` and `:termux-terminal-view` (`settings.gradle.kts`); `app` uses the view |

## Licence

The `termux-app` repository is GPLv3. Its `LICENSE.md` makes an exception for these two folders. They come
from Jack Palevich's Terminal Emulator for Android and are Apache-2.0. Nothing else from Termux is used: no
`app/`, no `termux-shared/`.

Apache-2.0 asks for three things:

- the licence goes with the code: `LICENSE`;
- the attribution goes in `NOTICE`;
- every changed file says so in its header.

## Why a copy

- **No Maven Central artifact.** Termux publishes these libraries only through JitPack, which we keep out of
  the build.
- **The process.** Upstream, `TerminalSession` starts a local shell through JNI (`libtermux.so`), with
  threads for its pseudo-terminal. Here the pseudo-terminal runs in the KoeCode engine on another machine.
  Copying lets us delete the JNI and change one small seam.

## What changed

The first commit of this folder (2026-11-11) is upstream as it was, without the JNI. The commits
after it hold every change. In detail:

- **Removed:**
  - `terminal-emulator/src/main/jni/` (`termux.c`, `Android.mk`) and `JNI.java`: there are no native libraries;
  - upstream's `build.gradle` and `proguard-rules.pro` files, and the Maven publishing;
  - `terminal-view`'s instrumentation runner.
- **`TerminalSession.java`** (changed): now an abstract session without a process. It holds the emulator and
  the client and forwards the emulator's callbacks. The subclass decides two things: where input goes
  (`write`) and what a size from the view means (`updateSize(cols, rows, cellW, cellH)`). Removed: the
  shell, its threads and queues, `waitFor`, `finishIfRunning`, the pid, the exit status and `getCwd`.
- **`RemoteTerminalSession.java`** (added): the seam the app uses. It creates its emulator at once.
  - `append(bytes)`: the engine's output (`terminal.out`). The emulator reads it and the view repaints.
  - `write(...)`: what the user types, pastes, or the emulator answers to a query (DSR, DA). It goes to
    `Listener.onInput`, which the app sends as `terminal.in`.
  - `updateSize(cols, rows, …)`, called by the view: reports the view's size to
    `Listener.onViewSizeChanged` and resizes the emulator.
  - `updateSize(cols, rows)`: fixes the emulator at the driver's size until `followViewSize()`.
  - `clear()`: wipes the screen, the scrollback and the alternate screen before the engine resends its
    buffer.
  - The default colours are the app's: background `#1a1a1e`, text and cursor `#e5e5e5`.
- **`TerminalBuffer.java`** (changed): allocate history rows on demand when the width changes.
- **`TerminalRow.java`** (changed): index single-width text after complex characters from the end of the row.
- **`TerminalEmulator.java`** (changed): write simple printable ASCII runs together within a row.
- **`TerminalView.java`** (changed):
  - before the first layout, `onDraw` paints the colour scheme's background instead of black;
  - an emulator wider than the view (the size another device fixed) scrolls
    sideways with the finger (`scrollSideways`, the view's `scrollX`), and the touch and selection
    positions (`getColumnAndRow`, `getCursorX`, `getPointX`) count that scroll.
- **`AndroidManifest.xml`** (both modules): without `package`. With AGP 9 the namespace goes in
  `build.gradle.kts`.
- **`terminal-view/src/main/res/values-es/strings.xml`** (added): the Spanish of the selection menu (Pegar,
  Copiar, Más…). The app's lint requires every string in English and Spanish.
- **Build:** `build.gradle.kts` with the project's SDK levels (compile 37, min 31) and Java 17.
- **Tests:**
  - upstream's JVM tests are kept unchanged and run with the rest (`scripts/check.sh`);
  - `RemoteTerminalSessionTest.java` (added) feeds the emulator through the seam with the output of a real
    pseudo-terminal: `src/test/resources/pty/capture.bin`, written by `capture.py` running `output.sh`.

## Size

Measured on 2026-11-11 with the app's build, before and after adding the two modules:

| APK | Before | After | Difference |
|---|---|---|---|
| release (R8), every `com.termux` class kept | 12,625,366 B | 12,708,902 B | **+83,536 B** (about 82 KB) |
| release (R8), nothing using it yet | 12,625,366 B | 12,626,982 B | +1,616 B |
| debug (no shrinking) | 58,221,376 B | 57,582,403 B | −638,973 B |

- The first row is the upper bound: a temporary `-keep class com.termux.** { *; }`.
- The debug APK is no measure: its dex files are packed again on each build and moved more than the code
  weighs.

## Updating

1. Clone `termux-app` at the new tag.
2. Copy `terminal-emulator/src` and `terminal-view/src` over these folders.
3. Delete the JNI again.
4. Re-apply the changes listed above. `git log -p -- third_party/termux-terminal` shows them.
5. Update the tag and the commit here and in `NOTICE`.
6. Run `scripts/check.sh`.
