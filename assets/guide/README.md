# The KoeCode user guide

This folder is the only place where the text of the user guide is written, in English and Spanish. Every
app builds its guide from it: the Apple app (Mac, iPhone and iPad), the Android app and the desktop app
(Windows and Linux). No app keeps a copy of a page, and each app's check fails if one does.

```text
assets/guide/
├── README.md        # this file
├── go.mod           # module koecode.ai/guide (go 1.22, standard library only)
├── *.go             # package guide: read, check and render the source
├── cmd/guide/       # the command: generate a target, check the source and an app
└── source/          # THE SOURCE, and nothing else
    ├── index.json
    └── <page>.<en|es>.md
```

Organize pages by function. Use platform blocks for genuine differences
between platforms. Track missing features separately.

## The source

### `source/index.json`

| Field | Type | Meaning |
|---|---|---|
| `schema` | integer | `1`. Any incompatible change raises it |
| `languages` | `["en","es"]` | the languages every page must have; the first, `en`, is the fallback |
| `platforms[]` | `{id, label:{en,es}}` | `mac`, `ios` (iPhone and iPad), `watch`, `android`, `desktop` (Windows and Linux). The label is what the generator writes on a block in a target that serves several platforms |
| `sections[]` | `{id, title:{en,es}, pages[]}` | in the order they are shown |
| `pages[]` | `{id, title:{en,es}, symbol, platforms?, body?}` | `symbol` is an SF Symbol name (Android and the desktop map it to their own icons). Without `platforms` the page goes to every target. `body` is `true` by default and `false` only for `whats-new`, which the apps build from their version history |

The index is read strictly: an unknown field is an error. Titles of sections and pages come only from here;
the apps read them from the generated index, never from their own strings.

### Pages

One Markdown file per page and language, `source/<page>.<lang>.md`,  which every app renders:

- One paragraph, list item or table row per line; no HTML, no nested lists, one-line callouts.
- `## ` headings for sections.
- Links between pages: `[text](koe-guide:<page>)`. Every link must go to a page the target has.
- Inline icons: `![](sf:<symbol>)`. Write the words too («the waveform ![](sf:waveform) button»): targets
  without SF Symbols drop the icon, and the sentence must still read.
- An extra illustration is a line `![](<asset>)` naming an imageset of `apple/Shared/Assets.xcassets/Guide`,
  the only source of the guide's illustrations.
- No amount with a currency, anywhere.
- No web address with a scheme (`http://`, `https://`), anywhere.

### Blocks

Platform differences and purchase content are whole blocks of lines, never part of a sentence:

```markdown
::: desktop
Press **Ctrl+,** to open Settings.
:::
```

- A line `::: <tokens>` opens a block and a line `:::` closes it (the fenced divs of pandoc and
  markdown-it-container). Blocks do not nest; a block may hold a whole `##` section.
- The tokens are platform ids of the index (`::: mac ios`, `::: ios android`) or `purchase`.
- `purchase` marks content about buying, prices, subscribing, a trial or a checkout page. It goes only with
  `desktop` (`::: desktop purchase`): only the desktop app may tell how to buy (App Store 3.1.3(f), Google
  Play). Any such word outside a `purchase` block fails the check. No page has one today; the rule stays so
  that nothing about buying ever reaches the phones.
- The writer never names the platform of a block: the generator adds the label where a target needs it.
- `en` and `es` must have the same `##` headings and the same blocks, in the same order.

## Targets

| Target | Platforms | `purchase` | `![](sf:…)` | `![](asset)` lines | Used by |
|---|---|---|---|---|---|
| `apple` | mac, ios, watch | no | kept | kept | the Apple app's build |
| `android` | android | no | removed | removed | the Android app's build |
| `desktop` | desktop | yes | removed | removed | the desktop app's build |
| `full` | all | yes | kept | kept | the whole guide, for readers outside the apps (the website) |
| `motor` | all | no | removed | removed | the engine's `app_guide` tool (`full` without purchase content, in plain Markdown) |

A page reaches a target when its `platforms` (all, by default) meet the target's. A block reaches a target
when its platforms meet the target's and, if it is a `purchase` block, the target gets purchase content.
In a target that serves several platforms (`apple`, `full`, `motor`), a block that does not cover all of
them gets a bold line with its platforms' labels, such as `**Mac, iPhone and iPad**`, at its start, or
after its `##` heading when it starts with one.

A target's output is a folder with:

- `guide-index.json`: the index's shape plus `"target": "<id>"`, with only the target's pages and platforms;
- `guide-<page>.<lang>.md` for every page with a body, filtered and labelled, with no `:::` line left.

The `motor` target is read by agents, which draw no icon and ask for pages by id: besides dropping the icons
and illustrations, it writes a link to another page, `[MCP servers](koe-guide:mcp)`, as its text and the
page's id, ``MCP servers (→ `mcp`)``. Its links are checked like every target's, before that rewrite.

Rendering the same source twice gives the same bytes.

## Commands

Run them from anywhere in the repository (or pass `-repo <root>`), with any Go from 1.22 on:

```sh
cd assets/guide
go test ./...                                         # every rule, with a test that breaks each one
go run ./cmd/guide generate -target apple -out <dir>  # write a target; the folder is wiped first
go run ./cmd/guide check                              # check the source
go run ./cmd/guide check -target android              # … and the Android app's folder and version history
go run ./cmd/guide check -target full -out <dir>      # … and compare a written output with the source
```

`generate -target <target> -out <dir> [-source <dir>]` checks the source (every rule but the illustrations)
and writes the target's output in `<dir>`, removing what was there, so a page taken out of the source does
not stay behind. `-source` defaults to `assets/guide/source` of the repository.

`check [-target <target>] [-out <dir>]` checks every rule of the source, the illustrations included. With an
app target (`apple`, `android`, `desktop`) it also checks:

- the app's folder (`apple/`, `android/`, `desktop/`): no `guide-*.md` page and no `guide-index.json` outside
  the build folders. The build folders are those named `build`, `DerivedData`, `node_modules`, `dist` or
  `target`, and any folder whose name starts with a dot; a build that writes the guide inside an app's
  folder must write it in one of them;
- the app's version history (`whatsnew-*.md`, outside the build folders): every `guide=<page>` of a
  `## Title {#id … guide=<page>}` heading goes to a page of the target, there is no amount with a currency
  nor a web address with a scheme, and for a target without purchase content no line talks about buying,
  prices or a trial. Reviewer notes (`<!-- … -->`) are skipped.

With `-out <dir>` it compares the folder with what the source generates for the target, and names each page
and language that is stale, missing, or not from the source.

Exit status: `0` when everything is right, `1` when a rule breaks (one line per problem, naming the target,
the file and the page), `2` when the arguments are wrong.

## The whole guide: `full`

The entry point to the whole guide, with every page and every platform's blocks labelled, purchase content
included and labelled as a desktop block, is the `full` target:

```sh
go run ./cmd/guide generate -target full -out <dir>
```

Its reading without purchase content, in plain Markdown for agents, is the `motor` target, which the engine
renders at run time for its `app_guide` tool (`engine/docs/engine.md`). Go code can render either without files:
import `koecode.ai/guide` (with a `replace` to this folder in its `go.mod`) and call `guide.Render("full")`
or `guide.Render("motor")`, which use the copy of `source/` built into the package (`guide.Embedded()`).
A reader that needs another presentation adds its target to this generator rather than filtering the source
again.
