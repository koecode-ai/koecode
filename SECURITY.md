# Security policy

This policy covers the [engine](engine/), [KoeWire](protocol/), the
[Apple](apple/), [Android](android/) and [desktop](desktop/) apps,
[shared resources](assets/) and build scripts.

## Reporting a vulnerability

Use **Security → Report a vulnerability** on GitHub or email
**security@koecode.ai**. Keep the report private. Remove tokens, pairing
links, QR codes, personal data and project contents from any examples.

Include what you found, how to reproduce it, what an attacker gains, and the
versions involved (`koecode version` for the engine, the app's About screen
for an app).

We answer in that private channel, agree on a fix and on when to disclose
it, and publish an advisory once the fixed release is out. We credit you in
the advisory unless you prefer otherwise.

## Supported versions

Security fixes go to the latest release of the engine and of each app.
Update a standalone installation with `koecode update`. For a bundled
engine, update the desktop app. Update mobile apps through their stores.

The engine's threat model is in
[engine/docs/engine.md](engine/docs/engine.md#6-security) and
[engine/docs/security.md](engine/docs/security.md).
