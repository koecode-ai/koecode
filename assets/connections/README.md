# Connecting to an engine

Apple, Android and desktop tests read [cases.json](cases.json) directly.
From each app root (`apple/`, `android/`, `desktop/`) resolve
`../assets/connections/cases.json` against the source tree. Pass the file
to the test target as a test resource if it cannot read the tree. Keep a
single checked-in table. From the repository root run

```sh
python3 -B assets/connections/test_cases.py
```

This offline check uses the Python 3 standard library. It checks the inventory,
shape, references, times and consistency of recorded effects. Only the app
tests run the race. For signal classification and retry eligibility use
[connection notices](../connection-notice/README.md). For trust and pairing
see [KoeWire](../../engine/docs/protocol.md).

## Running a row

1. Require integer `version` 1. Iterate the entire nonempty `cases` array once
   per suite. Report each unique `id`, including on failure. Reject malformed
   records, unknown operations, duplicate or skipped cases. Compare the ids
   run with those loaded.
2. Start a fresh eligible engine at virtual time zero in round 1. Drive the
   production coordinator with **only** `input`, a monotonic test clock and
   fake transports. Keep `expected` for the final assertion. Supply synthetic
   trust, identity and link credentials locally. Never resolve or dial a host.
3. All times are integer milliseconds. Both `ms` and the inclusive observation
   limit `until` are absolute from case start, across retries. Run timers at
   their deadlines even between events. Deliver `events` in array order,
   including callbacks after cancellation, to the attempt identified by
   (`round`, `candidate`). Drain immediate work after each event. Deliver
   greetings at the preference deadline before expiring it. Drain through
   `until` even after a decision. Exclude test teardown.
4. Compare the complete observed trace with `expected`. Require the same
   operations, arguments, timestamps and multiplicities. Compare effects at
   the same millisecond as a multiset to allow independent cleanup order.
   Assert separately that adoption precedes any claim. Fail on extra starts,
   missing callbacks in the driver or an unexpected retry. A scheduled route
   cancelled before launch has no trace entry. Check that it stays silent.

## Input

`mode` is `link` (parsed link through the single claim, excluding subsequent
authenticated reconnection) or `reconnect` (stored pairing). `network` is
`wifi` or `cellular`. A `change` replaces the path without going offline.

`direct` is the ordered route snapshot before attempt deduplication. Each row
has a local test `id`, unbracketed `host` and effective integer `port`. Link
rows share the link port. `app` is null or one independent endpoint appended
after the list. Use the first occurrence of each canonical host and port
(DNS case insensitive, IP by value). `tunnel` enables candidate `t`, Tailcat
on internal port 8765. Map actual dial targets back to ids by transport,
host and port. Reuse inputs on each new round, numbering rounds consecutively.

Every event has `ms`, `round` and `op`. Only candidate operations also
have `candidate`. A candidate callback can arrive from an older round.

| Candidate stimulus | Fake peer or transport |
| --- | --- |
| `open` | Pinned transport opens. No greeting yet. |
| `welcome` | Deliver a valid KoeWire greeting. Reconnect is authenticated. Link uses the permitted pairing_required exchange. |
| `authenticated` | Valid greeting on a link from an already authenticated device. The winner must still claim. |
| `fail` | Retryable transport failure before open. |
| `pin` | Wrong SPKI during TLS. Release no client certificate, upgrade, token or application data. |
| `revoked` | Trusted peer sends the KoeWire close code of that name. |
| `drop` | Lose a greeted session. During a claim the answer is lost. |

A greeting without a preceding open includes an open at the same instant.
After an explicit open it completes that same handle, even when late.
No event means the operation remains pending until completion, timeout or
cancellation. Leave claims unanswered for observation.

Round stimuli have no candidate. `change` injects a new network, `retry`
requests a manual retry and `stop` disconnects explicitly. Target the old
round. Only the coordinator can start another one.

## Expected effects

Use the same event shape. Record logical effects at the decision boundary.
Observe actual handle disposal, cancellation, timer requests and claim sends.

| Candidate effect | Meaning |
| --- | --- |
| `start` | Launch one attempt, including any bridge setup. |
| `fail`, `pin`, `revoked`, `drop` | The coordinator accepts this result. Stale callbacks have no such effect. |
| `timeout` | Greeting budget elapsed without a welcome. |
| `cancel` | Cancel a started, unfinished dial or greeting. |
| `close` | Dispose of an opened handle once, including its lease. A held greeting has finished, so losing it needs only close. A late new handle needs its own close. |
| `win` | Decide and transfer this session once. Its timestamp is the decision time. |
| `claim` | Send pairing.claim on this winner. Never replay it. |

Round effects have no candidate. `idle` means no routes, `untrusted` means
all pins failed, and `stop` ends work. `restart` supersedes this round
immediately. `wait` schedules one retry and alone has a `delay` in ms.
`cancelWait` withdraws it. A new round's first start records actual resumption.

Direct starts are spaced 250 ms apart. Tailcat starts at 400 ms or earlier
on direct exhaustion, counting scheduled directs. Hold a live tunnel welcome
for at most 150 ms while directs remain. The first valid direct greeting
through that deadline wins, including ties in input order. Allow 12 seconds
for bridge startup and separately 10 seconds from open for a greeting.
Retry delays are 500, 1000, 2000, 4000, 8000 and then 10000 ms repeatedly.
Adopting an authenticated session, a path change or manual retry resets them.
