# KoeWire

The [schema](schema/) defines messages exchanged by the engine and apps.
Edit it here, then run these commands from the repository root with the
Go version in [engine/go.mod](../engine/go.mod).

```sh
cd engine
go run ./cmd/koegen
go run ./cmd/koegen -check
```

The generator updates the engine and the [Swift](clients/swift/KoeWire/),
[Kotlin](clients/kotlin/koewire/) and [TypeScript](clients/typescript/koewire/)
clients. Each app builds its client from this checkout.
