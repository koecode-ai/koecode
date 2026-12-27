# Connection notices

Apple, Android and desktop tests read [cases.json](cases.json) here. Keep one
table in the repository. The Spanish title and advice are reference copy for
the tests. Apps display localized strings from [the text catalog](../texts/).

## Reading a notice

Match a core signal in `reasons[].signals` or look up a wire outcome below.
Use the stable `key` per engine. Keep the specific signal for details such as
revocation or a rejected certificate. A rejected address alone does not mean
the engine has failed. Report unreachable when all routes fail or the core
gives up without another reason. Use the same advice for every relay
choice, including `none` and an unknown choice. Routes belong in Settings.

The primary `action` is manual. Retry attempts a connection or starts the local
engine again, pair again opens pairing, and update app opens the store or
download. Every notice also offers `secondary_action` to open the engine in
Settings. Only `auto_retry` means the app keeps trying on its own. Keep the
notice through retries until connected or another reason takes its place.
The local startup signal applies only to Mac and desktop. Engines hidden by
Pro have no notice.

## Transitions

Run each `transitions` sequence on a fresh visible pairing with no previous
announcement. Optional `relay` is context only. Feed each `signal` in order
and compare the resulting presentation (`state`, optional reason key and
specific pairing `detail`) and whether it emitted one announcement. Resolve
the title, advice, icons and actions through `reasons`. There is no clock.

- `attempt` starts or resumes work, including a deliberate attempt after a
  refusal. `connecting` and `reconnecting` are the initial and returning
  forms of attempting. `reconnect` is an ordinary close followed by an attempt.
- `candidate_failed` leaves other candidates pending. `abandon` ends attempts
  in the foreground without a reason. `retry` starts another automatic round.
- `suspend` keeps the last presentation off screen. `resume_open` returns to
  a still live connection. `connected` means authenticated success.
- Other signals come from `reasons`. A changed detail counts as a change
  even when the primary action stays the same.

## Wire outcomes

Check version ranges in the first frame before interpreting authentication.
An engine maximum below the app minimum gives `Incompatible.engine_older`.
An app maximum below the engine minimum gives `Incompatible.app_older`.
Compare `protocol_version` and `min_protocol_version`, never release strings.
With overlap, continue the handshake. For a protocol close use the
`engine_older` override when known, otherwise the default `outcome` (including
a close with no version information).

Each array has one row per code. An outcome names a reason key or one of
these instructions without a new notice:

- [close](../../protocol/schema/koewire/defs/CloseCode.json) uses `reconnect` for
  ordinary disconnects. Resume and resync without replaying an invalid frame.
  An unauthorized frame alone does not establish that pairing was lost.
- [auth_status](../../protocol/schema/koewire/messages/auth_status.json) applies
  only when unauthenticated. The default assumes an existing device. During
  intentional pairing, apply `during_pairing` when present. `continue_pairing`
  sends hello then pairing.claim. `continue_session` sends hello with the
  session role. Both stay on the same connection.

From `engine/` run `GOFLAGS=-trimpath go test -run ConnectionNotice ./internal/connectionnotice`
after editing the table or either schema.
