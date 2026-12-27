# Agent Client Protocol v1 schema (schema 1.32.0)

`schema.json` and `meta.json` are the files of `schema/v1/` of
[agentclientprotocol/agent-client-protocol](https://github.com/agentclientprotocol/agent-client-protocol)
at tag `schema-v1.32.0` (released 14 Nov 2026, commit
`13b765828f961812f0c78ae577220e994209fa2f`), copied unchanged on 18 Nov 2026.
They describe protocol version 1 (`meta.json`'s `version`). The unstable
files of that folder (`schema.unstable.json`, `meta.unstable.json`) are not
copied: nothing unstable is generated.

They are the source of `../protocol_gen.go`:

    go run ./internal/provider/acp/protocol/gen          # from the module root
    go run ./internal/provider/acp/protocol/gen -check

`TestGeneratedCodeMatchesSchema` (run by `go test ./...`, so by
`scripts/ci.sh` and `scripts/ci-linux.sh`) fails when the committed code is
not what this schema gives. To move to a newer v1 schema: replace both
files, update `SchemaVersion` in `../gen/methods.go`, regenerate and update
this README.

## Licence

The schema is part of the Agent Client Protocol, © 2025 the Agent Client
Protocol authors, under the Apache License 2.0: see [LICENSE](LICENSE) and
[NOTICE](NOTICE). The code generated from it (`../protocol_gen.go`) keeps
that attribution in its header, and the engine's `THIRD_PARTY_LICENSES`
lists it.
