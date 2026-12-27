# Codex app-server schema (codex 0.175.0)

`codex_app_server_protocol.schemas.json` is the bundle written by

    codex app-server generate-json-schema --out DIR

with `codex-cli 0.175.0` (without `--experimental`), copied unchanged. It is
the source of `../protocol_gen.go`:

    go run ./internal/provider/codex/protocol/gen          # from the module root
    go run ./internal/provider/codex/protocol/gen -check

`TestGeneratedCodeMatchesSchema` (run by `go test ./...`, so by
`scripts/ci.sh` and `scripts/ci-linux.sh`) fails when the committed code is
not what this schema gives. To move to a newer Codex: replace the bundle,
update `SchemaVersion` in `../gen/methods.go` and regenerate.

## Licence

The schema is part of [OpenAI Codex](https://github.com/openai/codex),
© 2025 OpenAI, under the Apache License 2.0: see [LICENSE](LICENSE) and
[NOTICE](NOTICE). The code generated from it (`../protocol_gen.go`) keeps
that attribution in its header, and the engine's `THIRD_PARTY_LICENSES`
lists it.
