# Trust boundaries

## Local clients

On Unix, the engine checks the peer's identity. It checks process ancestry
and, on Linux with delegated cgroups, group membership to distinguish
session processes from the user's CLI. A program launched through an
unrelated user service may appear to be the CLI. This mechanism cannot
isolate mutually hostile programs running under the same account.

A session can create another session without asking for permission, and the
new one starts in its agent's default permission mode, which may be one that
asks for nothing.

## Network clients

Discovery and relay maps supply addresses. They cannot establish identity.
Verify the engine pin even on a private network. Keep the pairing link
secret and close the pairing window after use. A tunnel carries the same
authenticated connection as the LAN. An intermediary can delay or drop
traffic and observe connection metadata.

A [paired device](engine.md#6-security) can change the routes it uses.
Preserve local access when testing connection settings. Check that revoked
devices cannot reconnect and that an unknown peer cannot read settings
during pairing. See [method roles](../../protocol/schema/koewire/docs/index.md).

## Checks

From `engine/`, run `go test ./internal/transport/... ./internal/server/... ./internal/pairing/...`.
For disclosure instructions see the [security policy](../../SECURITY.md).
