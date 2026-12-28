# Engine architecture

A running `koecode serve` owns the sessions on one host. Closing a client
leaves the agent process on that host. Stopping a session ends its process
but keeps its record. Reopening it depends on the provider's resume support.

## Request flow

1. The [server](../internal/server/) authenticates each connection and
   dispatches [KoeWire](protocol.md) calls according to role and capability.
2. [Domain services](../internal/domain/) manage projects, tasks and plans.
   [Providers](../internal/provider/) translate agent-specific input and
   output into session state, tool calls and permission requests.
3. Clients load snapshots and apply events. Keep session IDs scoped to the
   engine that issued them. After a gap, reload from that engine.
4. The engine tracks [alerts](alerts.md) independently of the connection
   that triggered them. A second device can answer a pending request.

## Windows terminals

Every session uses the Microsoft ConPTY shipped in the Windows engine.
Some system hosts discard faint intensity (SGR 2) while retaining bright
black (SGR 90). This changes the terminal display and makes an editor hint
indistinguishable from typed text. The screen reader skips faint cells
when checking Claude Code drafts. It keeps colored text.

The engine publishes the signed DLL, OpenConsole and their MIT notice in
a directory beside its executable, named by the digest of the image
manifest. It pins the directory and both files, verifies their hashes
and loads the DLL by absolute path with system-only dependency lookup.
Missing or invalid images fail startup and appear in `koecode doctor`.
Falling back to the system host could misclassify drafts again.

The executable is also the unit of signed update, service copy and
rollback. A new pair gets a separate directory. A running engine keeps
its pair for existing and new sessions. Later starts reclaim unused pairs.
On uninstall, the app supervisor finishes any pending removal after the
engine exits, so an active session keeps its console.

## Subscription usage

The subscription meter combines account queries and session events for
Claude Code and Codex. For Antigravity it asks the installed CLI (1.6.0
or later) for [quota data](https://antigravity.google/docs/cli/commands/usage/)
with `agy usage --json` in an empty directory while a session is running.
The command makes no model turn. Each weekly bucket supplies the model
group, remaining fraction and reset timestamp. Other units and unknown
windows are omitted.

For GitHub Copilot CLI 1.0.129 or later, the engine calls the SDK's
[`account.getQuota`](https://docs.github.com/en/copilot/how-tos/copilot-sdk/features/usage-and-billing)
over the CLI's stdio server without creating a conversation. It reads the
monthly chat pool for token billing or premium interactions for request
billing. Only a finite allowance with a remaining percentage and a reset
timestamp is shown. Calendar months have no fixed duration in minutes.

Neither quota response includes an account identity. Each check replaces the entire set
of windows. A failed or empty check or the last session stopping clears it.
An external sign-in change takes effect at the next check. With a client
connected, the poller checks every 15 minutes. Opening the detail can
refresh figures after five minutes.

## Transport

By default local clients dial `engine.sock` in the state directory on
Unix or the corresponding named pipe on Windows. The [path rules and
examples](../../assets/engine-paths/) cover explicit socket names and
pipe derivation. The local endpoint remains available with both network
routes off. See [local admission](security.md#local-clients) and
[client roles](../../protocol/schema/koewire/README.md#who-may-call-a-method).

Network clients use the [pairing procedure](protocol.md#pairing) and
[route selection rules](protocol.md#which-way-first). The engine owns
[folder trust](../../protocol/schema/koewire/README.md#folder-trust)
and [flow control](../../protocol/schema/koewire/README.md#resync).

## 6. Security

Treat a paired device like a terminal logged in as the engine user. It can
start programs and access that user's files. Revoke a lost device and review
processes it started. Revocation cannot undo commands already executed.

### Agents' credentials

Agents manage their own login. The engine launches their CLIs and leaves
agent tokens to them. Agent processes can access resources available to the
host account. Use a separate account or isolated host for untrusted work.
See [trust boundaries and tests](security.md).

## 7. Running the engine

A desktop app manages its bundled executable. For a standalone installation,
`koecode service install` configures the user's service or scheduled task.
See [development](development.md) and [updates](updates.md).
