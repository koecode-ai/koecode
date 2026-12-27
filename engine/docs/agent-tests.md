# Testing agent integrations

## The guard

Normal tests use fakes from [testutil](../internal/testutil/).
[testguard](../internal/testguard/) hides real agent executables and
guards against writes to agent files in the real home directory. If a
test trips the guard, give it a temporary home and inject the fake CLI.

## Recordings

Each provider's recordings directory describes how to refresh its
fixtures. Review normalized requests and responses before accepting a
change. Parallel work can arrive in different orders across runs.

## The real tests

Real and recording build tags opt out of the guard. Use an isolated
account and workspace. Live tests may consume quota. Check the provider's
build constraints before selecting a tag.

## The watch

[agentwatch](../tools/agentwatch/) compares upstream changes with pinned
versions. Inspect differences before updating providers or recordings.

### The canary

The canary compares new recordings against committed ones using a scripted
model. Check changes to tool calls, permissions and completion events.

### ACP conformance

Use the [ACP fixtures](../internal/testutil/fakeacp/) to exercise the
adapter independently of live model responses.
