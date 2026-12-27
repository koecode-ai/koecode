# Panel layout

The one model of how a session's window is split into panels, common to the Apple apps and the desktop: its saved
format, `schema.json`, the table of its cases, `cases.json`, and the table of the title's island, `island.json`. They are data, not code. Each app writes the model once
in its own language, and its tests read this table where it is, never a copy, so the apps cannot drift apart on what an
operation does.

## The model

A layout is a tree. A split lays out two or more children side by side (`horizontal`, left to right) or stacked
(`vertical`, top to bottom), with `sizes`, each child's share as a fraction. A leaf is a panel: a group of `tabs`, by
their raw names, and the `active` one it shows. The window shows one tab per leaf for now (the session's tab bar is
the only one), but a leaf keeps the group. `focus` is the id of the leaf where a tab picked in the tab bar opens.

```json
{"version": 1,
 "root": {"type": "split", "axis": "horizontal", "sizes": [0.6, 0.4], "children": [
   {"type": "leaf", "id": 1, "tabs": ["agent"], "active": "agent"},
   {"type": "leaf", "id": 2, "tabs": ["files"], "active": "files"}]},
 "focus": 1}
```

Each app saves it per session and per device; it never goes through the engine. A reader takes `version` 1 only:
another version, an older format (the panels named `primary`, `secondary` and `tertiary` with their ratios) or broken
JSON is not read, and the session starts from the default layout, the agent alone (`{"type": "leaf", "id": 1, "tabs":
["agent"], "active": "agent"}` with the focus on it). What it reads, it normalizes.

Leaf ids are a counter within the layout: a new leaf takes the highest id plus one, so an operation gives the same ids
every time.

### Normalizing

Every operation ends by normalizing, so each arrangement has one way to be written:

1. A tab is in one leaf at most: the first in reading order keeps it (a saved tab that no longer exists reads as
   `tasks` in every app, so a layout may read with `tasks` twice). A leaf's active tab is among its tabs (else its
   first), and a leaf id used twice gives the later leaf the next free id.
2. A leaf without tabs leaves its split. Its space goes to the child before it, or after it when it was the first, so
   the other panels do not move. When it held the focus, the focus goes to that child's leaf nearest to it: the last
   leaf in reading order of the child before, the first of the child after.
3. A split left with one child gives its place to the child.
4. A child with its parent's axis is flattened into the parent, its share split among its children in proportion.
5. Sizes add up to 1: scaled when they do not, shared equally when they are not one positive number per child.
6. The focus is on a leaf that exists: the one of rule 2, or the first leaf when it names none.
7. When no leaf is left, the layout is the agent alone.

Minimum sizes in points are not part of the model: the views apply them when they draw it.

### Operations

- `show(tab)`, a tab picked in the tab bar: activated where it is, or put in the focused leaf in place of the tab it
  showed, which goes back to the tab bar. Its leaf takes the focus.
- `split(tab, leaf, edge)`, `edge` being `left`, `right`, `top` or `bottom`: the tab in a new leaf on that edge of the
  leaf, with half of the leaf's space; with the axis of the leaf's split, the new leaf is a sibling. The tab leaves the
  leaf it was in (closing it if it empties) and the new leaf takes the focus. Splitting a leaf's only tab off that same
  leaf changes nothing.
- `splitRoot(tab, edge)`, a tab taken to a whole side of the window: the tab in a new leaf on that edge of the layout,
  all along it, with half of the space; the other leaves share the other half in the proportion they had. With the axis
  of the root's split, the new leaf is its first or last child, not nested. The tab leaves the leaf it was in (closing
  it if it empties) and the new leaf takes the focus. With one leaf it does what `split` does on it. The only tab of a
  leaf that already takes that whole side changes nothing, the focus included.
- `join(tab, leaf)`, a tab dropped on a leaf's center: it leaves its leaf (closing it if it empties) and takes the
  place of the leaf's active tab, which goes back to the tab bar. The leaf takes the focus.
- `close(leaf)`, closing a panel: the leaf leaves the tree with its tabs, which stay in the tab bar, as in rule 2, and
  the focus goes to the leaf that took its space. The last leaf does not close.
- `focus(leaf)` puts the focus on a leaf that exists. `focus(direction)`, `direction` being `left`, `right`, `up` or
  `down`, moves it to the leaf next to the focused one that way: among the leaves whose rectangle shares that side of
  the focused leaf's rectangle (in the frames of a unit container), the one sharing the longest part of it, and on a
  tie the first in reading order. Without one the focus stays.
- `resolve(hidden)`: the layout to draw, without the tabs the session hides (each app's rule gives the set), normalized.
  The saved layout stays as it is, so a hidden tab is back in its place when it shows again.
- `placeWebPage(presentation)`, the Web tab when an agent opens a page, `presentation` being `split`, `fullscreen` or
  none (a value the app does not know counts as none). The agent's leaf is the one showing `agent`, or the focused one
  when no leaf does. Nothing is maximized.

  | Request | The page is on a leaf | It is not |
  | --- | --- | --- |
  | none | stays there (`join` into its own leaf) | `join` into the agent's leaf |
  | `split` | stays there (`join` into its own leaf) | `split` on the right of the agent's leaf |
  | `fullscreen` | `join` into the agent's leaf | `join` into the agent's leaf |

  The page's leaf takes the focus, as when the user puts it there.
- `resize(path, sizes, hidden)`, a divider released: `path` names a split of the layout drawn, `resolve(hidden)`, by
  the index of the child to go into at each level from the root, and `sizes` are its children's new shares, scaled to
  add up to 1. They are written on the saved layout's split that holds the drawn children: the first in reading order
  (a split before its children) with the drawn split's axis that has each drawn child's first leaf in another of its
  children, in the same order. Those children share the space they had as `sizes` say; the others, holding only hidden
  tabs, keep theirs. The layout is unchanged when `path` names no split, when `sizes` is not one positive number per
  child, or when no saved split holds the drawn children so (a hidden tab took a whole level away). The focus does not
  move. A divider being dragged changes nothing: the views write the shares once, when it is released.
- `frames(container)`: each leaf's rectangle in the container, from the sizes alone, in reading order. Together they
  cover the container without overlapping. The origin is the top-left corner and y grows down.
- `target(point, container)`: where a tab dropped at the point goes, with the leaves laid out in the container. The
  leaf is the first in reading order whose rectangle (edges included) holds the point; none for a point outside every
  leaf. The zone is the edge the point is nearer to than a third of the leaf's side along it (strictly), the nearest
  when two are, and on a tie `left`, `right`, `top`, `bottom` in that order; otherwise `center`.
- `rootEdge(point, container)`: the whole side of the layout a tab dropped at the point takes, for `splitRoot`, or none.
  It is the container's edge the point is nearer to than **24** (points or pixels, strictly), the nearest when two are,
  and on a tie `left`, `right`, `top`, `bottom` in that order; also over a divider that reaches that edge. None for a
  point farther in, for one outside the container and with one leaf, whose edges are the layout's already. A view asks it
  before `target`, and goes on to `target` when there is none or when the side cannot be offered (the layout it leaves
  does not fit by the minimum sizes, or is the one there was).

Reading order is depth first, each split's children in order: left to right and top to bottom.

## A row of `cases.json`

- `op`: the operation, one of `normalize`, `decode`, `show`, `split`, `splitRoot`, `join`, `close`, `focus`, `resolve`,
  `placeWebPage`, `resize`, `frames`, `target` and `rootEdge`.
- `name`: what the row shows, unique within its operation.
- `layout`: the layout it starts from. For every operation but `normalize` it is already normalized.
- The operation's arguments: `tab`; `leaf`; `edge` (for `split` and `splitRoot`); `direction` (for `focus` by
  direction, else `leaf`); `hidden`, a list of tabs; `presentation`, a string or `null`; `path`, a list of child
  indices; `sizes`, a list of numbers; `container`, `{x, y, width, height}`; `point`, `{x, y}` (for `target` and
  `rootEdge`).
- `decode` has no `layout`: `json` is the text read.
- `expected`: the layout the operation gives, or `null` for a `decode` that reads nothing. For `frames`, a list of
  `{leaf, x, y, width, height}`; for `target`, `{leaf, zone}` or `null`; for `rootEdge`, the side's name or `null`.

Every layout of the table, starting or expected, follows `schema.json`. Layouts are compared as JSON values: object keys
in any order, arrays in order, and numbers within **1e-9** of each other. A test also checks that normalizing an
expected layout changes nothing.

## Changing the table

Each app's test pins how many rows of each operation the table has. Removing a row, or changing a result, fails a test in
every app that reads it; adding one means updating those counts in the same commit, which names every folder it touches.
A change of the format is a new `version`, with the schema and every app's reader.

| App | Test |
| --- | --- |
| Apple (macOS test target; the model is in Shared, for the Mac and the iPad) | `apple/macOSTests/PanelLayoutCasesTests.swift`, on `apple/Shared/Models/PanelLayout.swift` |
| Desktop (Linux and Windows; the shell package's Vitest project) | `desktop/packages/shell/test/panelLayout.test.ts`, on `desktop/packages/shell/src/panelLayout.ts` |

## The title's island, `island.json`

The island after the session's title follows the focused panel (`focus`, the same the tab bar and the focus frame
show): it holds a capsule with what the focused panel's tab can do, drawn from the layout as the window draws it
(`resolve(hidden)`) in its container. The rule:

- Each tab has its own actions, in order, given by `tabs`: `view` and `clear` for the agent (its chat or its terminal,
  and clearing its context), `closeTerminal` for the shell («Cerrar terminal»: asks first, closes the shell in the
  engine and closes its panel, the agent taking its place when it was the only one), `closeWebPage` for the page
  («Cerrar la página»: closes the page, which leaves the layout). Every other tab (Files, Tasks, Git, Plan, Context,
  MCP, Knowledge…) has none: with one panel, it has no capsule.
- With two panels or more on screen (more than one leaf, and not compact mode: the layout fits in the container, see
  the apps' minimum sizes), the capsule starts with the panel's mark, the focused tab's icon, small, grey, not a button
  and not read by VoiceOver or a screen reader; and ends with «Cerrar panel» (`close` of the focused leaf), unless one
  of the tab's actions closes its panel already (`closeTerminal`, `closeWebPage`): there is one × only.
- With one panel, or in compact mode (only the focused panel is drawn), neither the mark nor «Cerrar panel»: the last
  panel does not close. A container not laid out yet (`null`) is not compact mode.

`tabs` names every tab of the session, each with its list of actions (empty for none). Each row of `cases`:

- `name`: what the row shows, unique.
- `layout`: the layout as drawn, already normalized; its `focus` is the focused panel.
- `container`: `{width, height}` in points (pixels on the desktop), or `null` when it is not laid out yet.
- `expected`: `{tab, icon, actions, closePanel}`, the focused tab, the mark (`null` when there is none), the tab's
  actions in order and whether «Cerrar panel» is there.

The containers are far from the compact threshold on purpose (1600×1000 is roomy, 400×300 compact for any two
panels), so the row does not depend on the exact minimum sizes, which each app's own tests pin.

| App | Test |
| --- | --- |
| Apple (macOS test target; the rule is in Shared, for the Mac and the iPad) | `apple/macOSTests/PanelIslandCasesTests.swift`, on `apple/Shared/Models/PanelIsland.swift` |
| Desktop (Linux and Windows; the shell package's Vitest project) | `desktop/packages/shell/test/panelIsland.test.ts`, on `desktop/packages/shell/src/panelIsland.ts`, which reads `tabs` from the table itself |

Both pin the number of cases (42). As with `cases.json`, removing or changing a row fails a test in each app, and
adding one updates both counts in the same commit.
