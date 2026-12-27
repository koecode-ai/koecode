# Shared resources

Edit the sources here. App builds generate platform resources from them.
Start with the [guide](guide/), [localized text](texts/) or [agent icons](agents/).
Shared JSON cases describe behavior that clients test independently.

Use the Go version in [engine/go.mod](../engine/go.mod). From this folder run

```sh
(cd guide && go run ./cmd/guide check)
(cd texts && go run ./cmd/texts swift -check && go run ./cmd/texts typescript -check && go run ./cmd/texts cli -check)
```
