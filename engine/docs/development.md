# Developing the engine

Use the Go toolchain specified in [go.mod](../go.mod) in a full checkout.
Run these commands from `engine/`. Local module replacements need the
sibling assets directory.

```sh
go build -o koecode ./cmd/koecode
./koecode serve
```

Before a Windows build or test from source, run `go run ./tools/conpty`
from the engine directory. The release and desktop scripts do this for
you. To upgrade [Microsoft.Windows.Console.ConPTY](https://www.nuget.org/packages/Microsoft.Windows.Console.ConPTY/),
review the NuGet archive and the signatures of both images on Windows,
update the version and archive digest in [the downloader](../tools/conpty/main.go)
and the image hashes under [conpty](../internal/platform/conpty/).
Only the digests and licence belong in Git.

## Drive it with `koecode client`

In a second terminal run `./koecode client info` and
`./koecode client sessions`. Use `./koecode client attach --watch` to
inspect events. To connect from another host run `./koecode pair` locally
and use `koecode client pair` there with the private pairing link.
List saved pairings with `koecode client engines`.

## Tests and CI

Run `scripts/ci.sh --quick` for affected packages or `scripts/ci.sh` for
the full checks. Use `go test -race ./...` for Go tests and
`go test -tags e2e ./e2e/...` for end-to-end tests with fake agents.
See [agent tests](agent-tests.md) before opting into live tests.

After editing the [schema](../../protocol/schema/README.md), run
`go run ./cmd/koegen` and commit the generated files together.
Verify with `go run ./cmd/koegen -check` and `scripts/docs-check.sh`.
See [release signing](release.md) for distribution builds.

## Licences

Start Go files with the project's SPDX copyright and
`SPDX-License-Identifier: GPL-3.0-or-later` comments.
The protocol schema and generated clients under `protocol/` and the signed
formats in `assets/signed/` use MIT.
