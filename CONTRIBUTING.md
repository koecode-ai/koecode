# Contributing to KoeCode

Thank you for helping. Bug reports, fixes, translations and features are
all welcome. For anything larger than a fix, open an issue first, so we can
agree on the approach before you write the code. Everyone taking part
follows the [code of conduct](CODE_OF_CONDUCT.md).

## Contributor License Agreement

Before your first pull request can be merged, read the
[KoeCode Individual Contributor License Agreement](CLA.md). You keep
your copyright. Think Big Labs can also distribute your work under other
terms, including through app stores, while keeping it available under
the applicable open source licence.

A bot comments on your first pull request with a link to the agreement
and the text that accepts it. Read the agreement and post that text as a
new comment from your own GitHub account. You do it once per version of
the agreement.

- Everyone who wrote a commit accepts separately, and so does whoever opens
  the pull request. Each commit's email must belong to a GitHub account.
- The bot keeps your account name, the version, the date and a link to your
  comment in the public `cla-signatures` branch. Do not post personal
  contact details.
- Comment `recheck` to have the pull request checked again.

### Third-party material

Identify any material you do not own separately in the pull request.
Include its source, licence and any known restrictions. Clearly mark it
“Not a Contribution” so reviewers can assess its terms separately.

## Where things are

| Folder | Read first |
|---|---|
| `engine/` | [README](engine/README.md) and [Developing the engine](engine/docs/development.md) (build, tests, `scripts/ci.sh`) |
| `protocol/schema/` | [The protocol schema](protocol/schema/README.md): change the schema, never the generated code, and regenerate with `go run ./cmd/koegen` from `engine/` |
| `apple/` | [README](apple/README.md) and [architecture](apple/docs/architecture.md) |
| `android/` | [README](android/README.md) |
| `desktop/` | [README](desktop/README.md) |
| `assets/` | [Shared resources](assets/README.md) |

## Local builds

Follow the [build table](README.md#build-from-source) in a full checkout.
Use the default [Apple settings](apple/README.md) for a local build.
For changes to KoeWire, run `go run ./cmd/koegen -check` from `engine/`
and include the regenerated clients with the schema change.

Describe the problem, how to reproduce it and which checks you ran.
Report [security issues](SECURITY.md) privately.

### Shared builds

Keep one checkout per concurrent build. On Linux, give each slot a dedicated
container with its own process and network namespaces, home and temporary
files. This keeps fixed ports, adb, emulator state and Xvfb displays local to
the slot. Avoid publishing ports or mounting the host Docker socket. Apple
hosts run one build at a time.

On the same local filesystem, slots can share the
[Go build cache](https://pkg.go.dev/cmd/go#hdr-Build_and_test_caching),
[Go modules](https://go.dev/ref/mod#module-cache),
[npm content cache](https://github.com/npm/cacache) and
[Cargo packages](https://doc.rust-lang.org/cargo/reference/cargo-home.html).
Give each slot its own Cargo target directory and writable
[Gradle user home](https://docs.gradle.org/current/userguide/dependency_caching.html#sub:cache_locking).
Gradle cache locking depends on communication between processes that may
be isolated in separate containers. Gradle and
[Kotlin daemons](https://kotlinlang.org/docs/kotlin-daemon.html) can outlive
the build that started them.

## Conventions

- **English** in code, comments, documents, commit messages and file names.
  Text the user sees is always localized: never a literal in the code.
- **Comments explain why.** Give the reason in place. Keep tracking IDs,
  personal names and local paths out of code and documentation.
- **One logical change per commit**, even when it spans several folders.
  Include the related tests and tracked generated files in the same commit.
  Prefix the commit message with the main component or the affected components.
- **No duplicated code.** Extend what exists before adding a second way of
  doing the same thing.
- **Tests**. Before writing one, look for a test that already catches the
  failure. Keep one test per behavior at the lowest layer that can observe
  it. Put similar cases in a table. Don't test doubles, the compiler,
  styles as text or source code. Remove tests with the code they cover.
- Run the folder's checks before opening a pull request (`scripts/ci.sh`
  for the engine).
- **Licence lines.** New source files of the engine start with their SPDX
  lines (`GPL-3.0-or-later`, or `MIT` in the [MIT folders](#licence-of-contributions)); see [Licences](engine/docs/development.md#licences).

## Licence of contributions

What you contribute is licensed under the licence of the folder it goes
into: the GNU General Public License, version 3 or later, and the MIT
License for `protocol/schema/`, `protocol/clients/`, `assets/signed/`,
`docs/account.md` and `docs/push.md` (see [NOTICE](NOTICE)).
