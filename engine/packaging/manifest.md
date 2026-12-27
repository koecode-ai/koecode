# Release manifest and signature

This file is the **only** definition of the release manifest that the
installers (`install.sh`, `install.ps1`), the updater (`koecode update`)
and the release workflow share. The updater and the release use it as it is;
they may add fields, never rename, remove or change the meaning of the ones
below. Readers ignore fields they do not know.

## Where it lives

For a base URL `<base>` (`https://get.koecode.ai` in production; a local
server in the tests):

| Path | What |
|---|---|
| `<base>/stable.json` | the manifest of the latest version |
| `<base>/stable.json.sig` | its signature |
| `<base>/install.sh`, `<base>/install.ps1` | the installers (generated from `install.sh.in` and `install.ps1.in`) |

The binaries live wherever the manifest says.

## The manifest (`stable.json`)

UTF-8 JSON, one object:

```json
{
  "schema": 1,
  "channel": "stable",
  "version": "v0.4.0",
  "published": "2026-11-13T10:00:00Z",
  "platforms": {
    "linux-amd64":  { "url": "releases/v0.4.0/koecode-linux-amd64",  "size": 15925248, "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08" },
    "linux-arm64":  { "url": "releases/v0.4.0/koecode-linux-arm64",  "size": 14876672, "sha256": "…" },
    "darwin-arm64": { "url": "releases/v0.4.0/koecode-darwin-universal", "size": 33554432, "sha256": "…" },
    "darwin-amd64": { "url": "releases/v0.4.0/koecode-darwin-universal", "size": 33554432, "sha256": "…" }
  }
}
```

| Field | Type | Meaning |
|---|---|---|
| `schema` | integer | Format version, `1`. A reader refuses a manifest whose `schema` is higher than the one it knows. |
| `channel` | string | Always `stable`, the only channel. A reader MUST refuse any other. |
| `version` | string | The version of every binary in it, exactly as `koecode version` prints it (`main.version`, the `KOE_VERSION` of `scripts/build.sh`), e.g. `v0.4.0` (a release writes its tag, see below). |
| `published` | string | RFC 3339 UTC time of publication. Informative. |
| `platforms` | object | One entry per platform, keyed `<goos>-<goarch>`: `linux-amd64`, `linux-arm64`, `darwin-arm64`, `darwin-amd64`, `windows-amd64`, `windows-arm64` (with a dash, never `linux/amd64`). A platform may be missing; a reader on that platform reports that there is no build for it and installs nothing. |
| `platforms.*.url` | string | Where the binary is. Either absolute (`https://…`; `http://` only for local tests) or relative, resolved against the manifest's own URL (RFC 3986, as Go's `url.ResolveReference` does: `releases/v0.4.0/x` next to `<base>/stable.json` is `<base>/releases/v0.4.0/x`). Relative URLs are plain paths: they never start with `/` and never contain `..`, `?`, `#` or `\`. The rule is `release.CheckRelativeURL`; `release.Parse` applies it, and the installer's `resolve_url` repeats it in shell. |
| `platforms.*.size` | integer | Size of the binary in bytes. |
| `platforms.*.sha256` | string | SHA-256 of the binary, 64 lowercase hex digits. |

The binary is the bare executable (not an archive). Both darwin entries may
point to the universal binary of `scripts/build.sh`.

Writers keep the layout simple (no `\u` escapes in values, no duplicate
keys); the installer parses the JSON with a small awk parser and refuses
anything that is not a well-formed object.

## The signature (`stable.json.sig`)

- Algorithm: **Ed25519** (RFC 8032, pure, no pre-hash, no context).
- Signed message: the **exact bytes** of `stable.json` as served, with
  nothing removed or normalised (trailing newline included if there is one).
  A reader verifies the bytes it downloaded and then parses those same bytes.
- Encoding: the 64-byte signature in standard base64 with padding (88
  characters), on one line; a trailing newline is allowed and ignored.

## The keys

- The production public keys live in one place:
  [`keys/release.pub`](keys/release.pub). Lines starting with `#` are
  comments; the other lines are the keys, each the 32 raw bytes of an
  Ed25519 public key in standard base64 (44 characters): exactly two
  different ones, first the **current** key (the one releases are signed
  with), then the **next** key (kept offline, to replace the current one;
  [docs/release.md §11](../docs/release.md#11-rotating-and-revoking-the-keys)).
  Or a single `UNSET` line while the user has not generated the production
  key pairs ([docs/release.md §3](../docs/release.md#3-the-ed25519-release-keys)).
- A manifest is good when **either** key signed it. Readers try each key on
  the same bytes; a manifest signed by neither is refused.
- `packaging/gen-installers.sh` copies both keys into
  `install.sh` and `install.ps1`. The updater (#2) embeds them in the
  binary from the same file (`packaging/keys/keys.go`, `go:embed`); with
  `UNSET` the updater says updates are not configured and downloads
  nothing. A file with one key, more than two or the same key twice is
  refused by both.
- With `UNSET`, an installer cannot check signatures: it says so and stops,
  unless `--allow-unverified`, which goes on with the size and SHA-256
  checks only, as on a system without an Ed25519 capable OpenSSL. The
  installer's keys can be replaced for tests with a single
  `KOECODE_INSTALL_PUBKEY` (same base64 form), and only together with
  `KOECODE_INSTALL_BASE`; see `install.sh --help`.
- On macOS, with the installer's own keys, the binary must also carry the
  release team's Developer ID signature (`codesign --verify --strict -R`,
  Developer ID anchor and leaf, the team in the subject's OU). That check
  needs no OpenSSL, so it covers a Mac whose only `openssl` is LibreSSL;
  OpenSSL 3, in the `PATH` or Homebrew's `openssl@3`, still verifies the
  manifest when there is one.
- The private production keys are never in the repository. Test keys are
  generated outside it by `go run ./tools/releasetool dev keygen` and are only
  ever accepted through `KOECODE_INSTALL_PUBKEY` (installer) or a binary
  built for tests (#2): `go build -tags koecode_testkey -ldflags "-X
  koecode.ai/engine/internal/updater.testKey=$(cat test.pub)"`. Without
  the tag the `-X` has nothing to set, so a release binary trusts the
  production keys only, whatever flags, environment or configuration it
  is given.
- For OpenSSL the raw key becomes an SPKI PEM by prefixing the 12 bytes
  `30 2a 30 05 06 03 2b 65 70 03 21 00`, whose base64 is
  `MCowBQYDK2VwAyEA` (12 bytes, so the two base64 strings simply join):

  ```sh
  printf -- '-----BEGIN PUBLIC KEY-----\nMCowBQYDK2VwAyEA%s\n-----END PUBLIC KEY-----\n' "$KEY" >pub.pem
  openssl base64 -d -A -in stable.json.sig -out sig.bin
  openssl pkeyutl -verify -pubin -inkey pub.pem -rawin -in stable.json -sigfile sig.bin
  ```

  This needs OpenSSL 3 or later; LibreSSL (macOS's `/usr/bin/openssl`) and
  OpenSSL 1.1 cannot do it, so the installer tests the capability with a
  known signature instead of trusting the presence of `openssl`.

## How the updater reads it

The updater (`internal/updater`, `koecode update` and the engine's
periodic checks) adds **no field**: it reads the ones above, and the
installer is unchanged. On top of the rules above:

- It fetches `<base>/stable.json` and `<base>/stable.json.sig`, with
  `<base>` the `base` of `update.json` in the engine's config folder or,
  for one process, `KOECODE_UPDATE_BASE` (default
  `https://get.koecode.ai`). The key is never configurable.
- It checks the signature over the bytes it downloaded before it parses
  them. It then refuses a `schema` other than `1`, a `channel` other
  than `stable`, a relative URL that breaks the rules above and, for the
  binary, an `http://` URL unless the manifest itself came over `http://`
  (local tests).
- It only downloads a `version` newer than the installed one, in semver
  order with pre-releases below their final: an old manifest served again
  does nothing.
- A missing platform is reported ("no build for this system") and nothing
  is installed.
- Its requests say only `User-Agent: koecode/<version> (<goos>; <goarch>)`.

The user's guide is [docs/updates.md](../docs/updates.md).

## How a release is published

`.github/workflows/release.yml` builds and signs the binaries of a `v*` tag
and publishes nothing. `scripts/release publish` takes them and, through
`packaging/publish.sh`, publishes to get.koecode.ai with the layout above:

- the binaries go to `releases/<tag>/` (`koecode-linux-amd64`,
  `koecode-linux-arm64`, `koecode-darwin-universal`, which both darwin
  entries point to), with relative URLs;
- `version` is the tag as it is (`v0.4.0`), because the
  binaries are built with `KOE_VERSION=<tag>` and `koecode version` must
  say exactly the manifest's version.

`tools/releasetool` writes and signs the manifest with `internal/release`,
the code the updater verifies with, and checks it before the upload
(`stage`, `verify`; see its `-h`). The steps that only the user can take,
from the bucket to the key, are in
[docs/release.md](../docs/release.md).

## Test tooling

`go run ./tools/releasetool dev` (see `releasetool dev <command> -h`):

- `keygen -dir <dir>`: a test key pair outside the repository
  (`test.key`, PKCS#8 PEM, and `test.pub`, the base64 form above).
- `publish -key <dir>/test.key -dist dist -out <dir> -version <v>`:
  copies the binaries of `dist/` under `<out>/releases/<v>/`, writes
  `<out>/stable.json` and its `.sig`, and can tamper with the result for
  the negative tests (`-tamper`).
- `serve -dir <dir> -addr 127.0.0.1:8099`: a plain HTTP server for it.
