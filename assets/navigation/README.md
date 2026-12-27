# Navigation

The one rule of an app's navigation stack, common to the Apple apps, the desktop and Android: where you are, and
where back takes you. `cases.json` is its table of cases. It is data, not code. Each app writes the rule once in its
own language, and its tests read this table where it is, never a copy, so the apps cannot drift apart on what back,
the breadcrumbs or the sidebar do.

## The stack

Each app has one stack, and nothing else keeps where you are. It is not saved: the app starts on its base.

- **The base** is what the window shows without Settings: a session, Koe or the empty home. It is always at the
  bottom, and there is always one.
- **Settings' root** is the list of sections. On the phones it is a page of its own. On wide screens (the Mac, the
  iPad, the desktop and Android's tablets) the sidebar is the root, and it takes no place in the stack.
- **A section**: General, Engines, Agents…
- **A page** inside a section: an engine or a license.

Back shows when the stack has more than one entry. Back is where you were; the breadcrumbs are where you are.

## The table

```json
{"version": 1,
 "cases": [{"name": "…", "layout": "wide", "before": [Entry, …], "lastSection": "engines",
            "op": "push", "arg": Entry, "after": [Entry, …], "lastSectionAfter": "engines"}]}
```

- `layout`: `wide` (the Mac, the iPad, the desktop, and Android from 840 dp) or `phone` (the iPhone, Android's phones).
- `before` and `after`: the stack, bottom first. The first entry is the base, and only the first.
- `lastSection`: the last section seen before the operation, which `open` enters on wide screens. Absent, `general`.
- `lastSectionAfter`: the last section seen after it. Absent, it does not change.
- `op` and `arg`: the operation and what it takes (none for `open` and `back`).

| `kind` of an `Entry` | `id` | What it is |
| --- | --- | --- |
| `home` | — | The base: the empty home. |
| `koe` | — | The base: Koe. |
| `session` | the session | The base: a session. |
| `root` | — | Settings' list of sections (phones only). |
| `section` | the section: `general`, `engines`, `agents`, `help`… | A section of Settings. |
| `engine` | the engine | An engine's page. |
| `license` | the license | A license's page. |

Ids are labels of the table: a reader maps each one to its own ids, the same label to the same id.

## The operations

| `op` | `arg` | What it does |
| --- | --- | --- |
| `open` | — | Enters Settings over the base: on wide screens the last section seen (General the first time), on phones the root. In Settings already, it does nothing. |
| `section` | a section | Chooses a row of the list of sections. On wide screens it changes the section in place: it does not stack, and it drops the pages above it. On phones it pushes it. |
| `push` | a page, or a section from a link | Pushes it, from a row or a link: the session's «Engine details», «Sign in» on an engine's page, the sidebar's devices indicator. Back returns to where the link was. What is on top already does not stack again. |
| `back` | — | Drops the entry on top. With the base alone it does nothing. |
| `up` | an entry | Down to that entry if it is in the stack; if it is not (you came by a link), the entry on top is swapped for it. The breadcrumbs use it. |
| `select` | a base | Leaves the new base alone: choosing a session or Koe, or a notification. |

Only a `section` entry counts as seen: a page reached by a link was not entered by its section, so it does not change
`lastSection`. Every operation that leaves a section in the stack remembers the last one.

## When the base's session is closed

A session may be closed or deleted while Settings is open over it: on another device, by its agent, or because its
engine is gone. Nobody went anywhere, so Settings stays as it is, and back ends on the home. It is no operation of the
table, since no one asks for it: Apple's `AppNavigation.follow(session: nil)` and the desktop's `Navigation.dropSelected`
put the home as the base under what is shown; on Android the session's own screen leaves as soon as back shows it, to
the session list.

## Who reads it

The table has 36 rows: 23 wide and 13 phone. Each app's test reads it here, pins both numbers, and runs its own stack on
the rows of its layouts:

- **Apple**: `apple/macOSTests/NavigationCasesTests.swift`, on `AppNavigation` (`apple/Shared/Models/AppNavigation.swift`),
  every row. The Mac and the iPad use it; the iPhone keeps SwiftUI's `NavigationPath`, with the system's own back, so
  the phone rows hold the rule and not the iPhone's screens.
- **The desktop**: `desktop/packages/shell/test/navigationCases.test.ts`, on `Navigation`
  (`desktop/packages/shell/src/navigation.ts`), the 23 wide rows: it has no phone layout.
- **Android**: `android/app/src/test/kotlin/ai/koecode/android/navigation/NavigationCasesTest.kt`, on `SettingsStack`
  (`android/app/src/main/kotlin/ai/koecode/android/navigation/SettingsStack.kt`), which the NavHost's operations come
  from, every row but the five of `up` (3 wide and 2 phone): `up` is the breadcrumbs', and Android has none. Its test
  counts them too.

Adding or changing a row is a change every reader takes in the same commit, with the numbers here. Each app's quick check
runs its test when the table changes.
