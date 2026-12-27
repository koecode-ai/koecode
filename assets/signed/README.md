<!--
SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
SPDX-License-Identifier: MIT
-->

# koecode.ai/signed

The one implementation of the signatures KoeCode Pro relies on. It covers the Ed25519 signed objects
(account proofs, push permits) and P-256 requests signed by installations and engines.

See [signed requests and account proofs](../../docs/account.md) and
[push permits](../../docs/push.md#permit) for the public client contracts.

## Testing

```
go test ./...
```

It runs offline and checks the published test vectors in `testdata/`: `vectors.json` (account proof and signed request). It also checks that
[`../pro`](../pro/README.md), the apps' shared table of the rule for «has Pro» (`pro.go`), is
what `go test -run TestProCases -update` writes. The keys there are
**test-only** and public: services refuse them outside tests.

## Deploying

Nothing: this is a library. Changing the wire format means changing the contract and the vectors together, and
keeping version 1 compatible (the contract's «Compatibility»).
