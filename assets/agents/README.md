# Agent icons

The one source of the icons of the agents the engine can run. Every app (Mac, iPhone, iPad, Android, desktop) draws the
icon of an agent from what this folder generates, so an agent looks the same everywhere and no platform keeps an icon
of its own.

- `icons/<id>.svg`: one SVG per catalogue id with an icon of its own (`claude_code.svg`, `codex.svg`, `grok.svg`…), and
  `generic.svg`, the icon of every id without one.
- `icons/attributions.json`: one entry per id of the engine's catalogue, and one for `generic`: who holds the brand,
  where the logo comes from, where the brand's guidelines are, and whether the id draws its official logo or the
  generic icon.
- `cmd/generate`: the generator. It validates the source and writes every platform's resources from it, or checks
  that they are up to date.

The Go module (`koecode.ai/agenticons`, standard library only) is the only place where the shape of an agent icon is
defined (`format.go`). The engine imports it in a test, never in its binary.

## Which ids need an icon

The ids are the engine's: the native agents (`claude_code`, `codex`, `opencode`) and the ACP agents it ships with
(`engine/internal/provider/acp/catalog.go`, `included`). An agent the user adds by command is not in the source: it
draws the generic icon, as does any id an app does not know.

`TestCatalogAgentsHaveIcons` in `engine/internal/provider/builtin` reads those ids from the engine itself and fails,
naming the id, when one has neither its SVG nor an attribution entry that says it draws the generic icon. So adding an
agent to the engine without deciding its icon breaks the engine's tests.

`generic` is reserved: no agent may take it as its id.

## The format

Every SVG follows one format, which the generator enforces. A file that breaks it is rejected with its name and the
reason.

- `viewBox="0 0 64 64"`.
- Exactly two groups, `<g id="light">` and `<g id="dark">`: the icon on a light and on a dark appearance. Each app
  shows the one of its current appearance and switches when it changes.
- The first element of each group is the tile, `<rect width="64" height="64" rx="14" fill="…"/>`: a rounded square
  that fills the canvas. The apps draw the icon as it is, with no clip or corner radius of their own, so the tile is
  what gives every icon the same shape.
- After the tile, only `<path>` elements, with `d`, `fill` and optionally `fill-rule` (`nonzero`, `evenodd`),
  `fill-opacity` and `id`. No `transform`, `stroke`, `style`, `text`, `image`, `use`, `mask` or `clipPath`, and no
  arcs in the path data (convert them to curves): Android's VectorDrawable and the asset catalog must draw exactly
  what the SVG says.
- Every point of the brand, control points included, stays inside the safe zone, 10…54 on both axes: the same margin
  for every icon, so they all look the same size.
- Colours are `#rgb` or `#rrggbb`, or `url(#id)` of a gradient in an optional `<defs>` at the top level:
  `linearGradient` (`x1`, `y1`, `x2`, `y2`) or `radialGradient` (`cx`, `cy`, `r`), always with
  `gradientUnits="userSpaceOnUse"` and only `<stop>` children.

An official logo is put into this format by scaling and centring it, and by choosing the tile colours from the
holder's own material. Never redraw or recolour the brand.

## Adding an icon

1. Find the holder's official logo: the SVG the holder publishes or, when it publishes none, a recognised source that
   reproduces it (LobeHub Icons, Primer Octicons), named in the attribution. A logo is shown unmodified and only to
   identify the agent, never in a way that suggests a partnership or an endorsement. Read the holder's brand
   guidelines and record where they are. If the logo cannot be put into the format above without changing it, for
   example because it is drawn with a raster image, a blur or a mask, the agent draws the generic icon: the apps write
   its name next to it anyway.
2. Add the id's entry to `icons/attributions.json`:

   | Field | What |
   |---|---|
   | `holder` | Who owns the brand. |
   | `source_url` | Where the logo comes from (https). |
   | `guidelines_url` | The holder's brand guidelines or terms or, when it publishes none, its site (https). |
   | `license` | Whose mark it is and that it is not under the GPL. Claim no permission the holder has not given. |
   | `retrieved` | The day the logo was taken from its source, `YYYY-MM-DD`. |
   | `decision` | `official` (the holder's official logo, unmodified, with its SVG), `generic` (no SVG: the generic icon) or `own` (the project's own artwork; only `generic` is). |
   | `reason` | Which file was used and how, or why the agent draws the generic icon. |

   `source_url` and `guidelines_url` may be empty only for `own`. Unknown fields are rejected.
3. For `official`, add `icons/<id>.svg` in the format above. The source and the attributions must match one to one:
   `official` and `own` have their SVG, `generic` has none.
4. Generate and commit what it writes, together with the source.

To give an agent that draws the generic icon its own logo later, for example once a vector logo that fits the format
appears, change its entry to `official` and add its SVG. No app code changes.

## Generating and checking

From the root of the repository:

```sh
go -C assets/agents run ./cmd/generate                          # write every platform
go -C assets/agents run ./cmd/generate -platforms android       # write only some
go -C assets/agents run ./cmd/generate -check apple,android,desktop   # check, writing nothing
go -C assets/agents test ./...                                  # the generator's own tests
```

The output is deterministic: running it twice leaves the tree as it was. The generator owns its output folders and
deletes there whatever it did not generate, so an icon removed from the source disappears from every platform.

| Platform | What it writes | How the app finds an icon |
|---|---|---|
| Apple | `apple/Shared/Assets.xcassets/AgentIcons/<id>.imageset` (`<id>.light.svg`, and `<id>.dark.svg` for the dark appearance, kept as vectors) | `AgentIcons/<id>`, else `AgentIcons/generic` (`AgentIconView`). The asset catalog is a synchronized folder of the Xcode project, so `project.pbxproj` never changes. |
| Android | `android/app/src/main/res/drawable/agent_icon_<name>.xml` (light) and `drawable-night/agent_icon_<name>.xml` (dark), and the Kotlin table `feature/sessions/AgentIconResources.kt` | `AgentIconResources.of(id)`, with the generic drawable for an unknown id. |
| Desktop | `desktop/packages/sessions/assets/agents/<id>.light.svg` and `<id>.dark.svg` | `agentLogo(id)` in `packages/sessions/src/agentLogos.ts`, over an `import.meta.glob` of that folder, with the generic icon for an unknown id. |

`-check` fails naming the platform, the id and the file that is missing, stale or extra, for example
`apple: grok: apple/Shared/Assets.xcassets/AgentIcons/grok.imageset/grok.dark.svg is stale`. Each app's
`scripts/check.sh` runs it for its own platform (step `agent-icons`). Three workflows run whenever this folder
changes: `.github/workflows/android.yml` and `desktop.yml` run their app's check, with that step, and `engine-ci.yml`
runs the engine's tests, with `TestCatalogAgentsHaveIcons`. There is no Apple workflow: Apple's check runs only in
`apple/scripts/check.sh`, on a Mac.

### Android resource names

An Android resource name admits only `[a-z0-9_]`, so the generator translates each id: `agent_icon_`, then the id in
lower case with every other character replaced by `_` (`gemini-cli` would give `agent_icon_gemini_cli`). Two ids that
give the same name are rejected, naming both. The app never repeats this translation: it looks the drawable up by
catalogue id in the generated `AgentIconResources` table, which keeps the resources referenced from code (safe with
R8's resource shrinking).

## Licence

The code of this folder and `generic.svg` are under the GPL, version 3 or later, like the rest of the project. The
other SVGs are their holders' logos and trademarks: they are not under the GPL, they only identify each agent and
they imply no endorsement. `attributions.json` records the holder and source of each. The `TRADEMARKS.md` of `apple/`, `android/` and `desktop/` say what a modified version must do
with them.
