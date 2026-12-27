# The rule for «has Pro»

The one rule every KoeCode app follows to decide whether it has Pro, as test data, not code, and the facts about the
services they share (`services.json`). The tests of the Apple
apps, Android and the desktop read these files where they are, never a copy, so the apps cannot drift apart on when
Pro unlocks.

Whether an account has Pro is decided by the accounts service alone. It reaches an app as a **proof**: the signed
object `koecode.entitlement.v1`, bound to the app installation's key and valid for at most the service's
entitlement lifetime (72 hours). An app verifies the proof with the service's pinned public keys and turns the
verdict, with what it knows of its last call to the service, into one **state**. Every Pro lock of an app reads only
`state == pro`. No app holds a list or a condition over subscription states.

The reference is Go: `CheckProof` and `ProState` in [`assets/signed/pro.go`](../../assets/signed/pro.go),
and `Entitlement.Pro` in [`assets/signed/types.go`](../../assets/signed/types.go), which the push relay
enforces too. Each app reimplements it as a small verifier (`ProProof`) that must pass every row here.

## `proof-cases.json`

- `proofs`: the verdict on a proof for one Pro feature. A row gives the `envelope` (its JSON, exact bytes), the
  `installation` (lower-case hex SHA-256 of the installation key's SPKI), the pinned `keys` (`ed25519:<base64>`),
  `allow_test_key`, the device's `now` (Unix seconds), the `feature` checked, and the expected `verdict` with its
  `reason`.
  - `feature` is one of `features`: `multi_engine` (several engines at once: the app's engine lock) or `push` (alerts
    through the push relay: an app registers with the relay only when its proof is `valid` for `push`, and the relay
    enforces the same rule). A plan may grant one without the other.
  - `verdict`: `valid`, `expired` or `invalid`. `reason` is `null` unless the verdict is `invalid`; then it is one
    of `unknown_key`, `bad_signature`, `malformed`, `wrong_type`, `not_bound`, `not_pro`, `no_feature`,
    `not_yet_valid`.
  - The rule, in order: the envelope's `kid` names a pinned key (the test-only key counts only when
    `allow_test_key` is true, and that is false in every release build); Ed25519 over
    `"KoeCode signed object v1\0" + typ + "\0" + kid + "\0" + payload` verifies; the payload has `v` 1, `typ`
    `koecode.entitlement.v1`, `exp` after `iat`, `iat` ≤ now + skew, a 64-digit lower-case hex `identity`, the
    `engine_id` derived from it and a known `kind`; `identity` is the installation; `kind` is `pro_kind` (`paid`),
    else `not_pro`; `features` contains the row's `feature`; and `exp` + skew > now, or the verdict is `expired`.
    The skew is `skew_seconds` (300).
  - `kind` `paid` is an account's subscription, also while it is in its Stripe Checkout trial (14 days, card up
    front): that trial is full Pro, push included. `kind` `trial` is only an engine's card-less trial, which any key
    can ask the service for: it is never Pro, whatever features it lists.
  - An expired proof that fails a later check (another installation's, say) is `invalid`, not `expired`.
- `states`: the app's state. A row gives `signed_in`, `proof` (the verdict on the stored proof for `multi_engine`, or `none` when there
  is none), `reached` (the last call got an answer from the service), `server_time` of that answer (`null` when not
  reached) and the device's `now`; and the expected `state`:

  | State | When |
  |---|---|
  | `signed_out` | The app is not signed in. |
  | `pro` | The stored proof is valid. |
  | `no_pro` | The service was reached and sent no valid proof. |
  | `unreachable` | The proof is expired, invalid or missing, and the service was not reached. |
  | `clock_wrong` | The service was reached, its proof is expired by the device's clock, and the device's clock is more than the skew ahead of `server_time`. |

  Only `pro` opens a lock. What each app says is its own wording, with one fixed meaning per state: `no_pro`, that
  the account has no Pro; `unreachable`, that the accounts service cannot be reached (never «no Pro»);
  `clock_wrong`, that the device's date is wrong (never «no Pro»). An app shows the dates of the account answer
  (`renews_at`, `ends_at`), never a subscription status.

- `verdicts`, `reasons`, `state_names`: every value the tables use. Each one is given by at least one row.

## `request-cases.json`

The canonical string an installation's P-256 key signs for every call to the service (and to the push relay), from
`RequestString` in [`assets/signed/request.go`](../../assets/signed/request.go):

```text
"KoeCode signed request v1\n" + audience + "\n" + METHOD + "\n" + path_query + "\n" +
hex(SHA-256(body)) + "\n" + timestamp + "\n" + nonce + "\n" + hex(fingerprint)
```

A row gives the inputs, the `string_to_sign` and its SHA-256 (`string_to_sign_sha256`), the digest the ECDSA
signature covers. The `identity` is the test-only installation key's SPKI and fingerprint. ECDSA signatures are
random, so a full signed request with its signature is in `assets/signed/testdata/vectors.json`
(`signed_request`); the accounts service contract specifies the format under «Signed requests».

## `services.json`

The facts about the services that the engine, the service, the push relay and every app share, generated from their
one source, [`assets/signed/services.go`](../../assets/signed/services.go). The Go pieces read that file;
the apps read this one, at build or in their tests, and keep no copy of the values.

- `app_platforms`: every `platform` an app installation may declare at sign-in (`name`), and whether it is a
  computer's (`computer`: a Mac or desktop app). Only a computer's installation buys or manages a subscription,
  opens an account at its sign-in and frees another installation; the service refuses the rest with `not_offered`.
- `apns_environments`: every APNs environment the push relay pushes to, by KoeWire's name (`koewire`, the
  `ApnsEnvironment` an app tells its engine) and the relay's (`relay`, what a registration and a permit carry):
  `development` is the relay's `sandbox`.
- `release_push_relay`: the push relay of a release build, its `base_url`, its `audience` (the host every signed
  request to it names) and `max_items`, the most items one request carries: the pushes of an engine's send, and the
  engines of an app's registration, which an app with more engines splits into several calls. A debug or test build
  may point at another relay; a release build never does.
- `release_accounts_service`: the accounts service of a release build, its `base_url`, its `audience` and `keys`, its
  published signing keys (`ed25519:<base64>`, as `/v1/keys` lists them): the only keys a release build trusts in a
  proof. While `keys` is empty a release build would never have Pro, so the apps' release builds fail on it (the
  Apple apps' build phase, `apple/scripts/build-pro-services.sh`). A debug or test build also trusts the test-only key
  and may point at another service.

The Apple apps' build writes this file into the bundle as it is (`apple/scripts/build-pro-services.sh`), and
`ProServices` reads it there.

## The keys are test-only

Every proof here is signed by the test-only key of `assets/signed/testdata` or by a second key derived from a
public label. Both are public. No release build trusts either: an app pins the service's real keys in release
builds and allows the test-only key only in debug and test builds (`test_key_in_release` is that row).

## Regenerating

The files are written by a Go test, never by hand:

```sh
cd assets/signed
go test -run TestProCases -update
```

Without `-update`, the same test fails when a file is not what the generator writes, or when the Go reference
disagrees with a row. Changing the rule means changing
`pro.go`, regenerating, and updating every app's verifier in the same commit, which names every folder it touches.
