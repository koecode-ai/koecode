# Project icons

The one source of the icons a project may choose: their order, the SF Symbol a project stores for each, and their
names in every language of the apps. The engine, the Mac and the desktop read this list, or what is generated from
it, never a copy written by hand, so the agent's `update_project` tool and the pickers of the Mac and the desktop
offer the same icons in the same order with the same names.

- `icons.json`: the list.
- `source.go`: its rules, as code (`Parse`), and the list built into the package (`Icons`); `source_test.go` checks
  the file against them and shows that each rule refuses what breaks it. The Go module (`koecode.ai/projecticons`)
  is the standard library only.
- `generate.go` and `cmd/generate`: what the Apple apps take from the source ([How each app takes
  it](#how-each-app-takes-it)).

## `icons.json`

A list, in the order the pickers show the icons (rows of seven on the Mac and the desktop). The first one is the
default: the icon of a project that chose none, and the one an app shows for a symbol it does not know. It must stay
`folder.fill` (`source_test.go` fails otherwise): projects without a choice store that symbol, and the engine's import
of the app's old data (`engine/internal/appimport`) has it fixed. Each icon has:

| Field | What |
|---|---|
| `name` | Its name for code: the Mac's `ProjectIcon` case and what an agent passes to `update_project` (also the symbol is taken). Lower-case letters and digits, starting with a letter, not a Swift keyword, unique. |
| `symbol` | The SF Symbol a project stores as its icon (`project.icon`), unique. |
| `en`, `es` | Its name for people in English and Spanish: what a screen reader says for it in a picker. A line of text, without spaces around it. |

Adding an icon: add it here, regenerate the Apple apps' files (below), and draw it in the apps that draw the symbols
with art of their own: the desktop's `PROJECT_SYMBOLS` (`desktop/packages/shell/src/window/ProjectBadge.tsx`, whose
test fails for an icon of this list without a drawing) and Android's `ProjectBadgeIcon.kt`. The iPhone and iPad draw
the SF Symbol itself.

## How each app takes it

- **Engine** (`engine/internal/mcp/tools/organize.go`): `engine/go.mod` replaces `koecode.ai/projecticons` with this
  folder, and the tools read `Icons()`: `list_projects`' `available_icons`, the icon `update_project` and
  `create_project` take (by name, any case, or by symbol), and the name `list_projects` gives a project's symbol;
  `engine/internal/session` takes the first one's symbol as `DefaultProjectIcon`, a new project's icon.
- **Mac and iPhone/iPad** (`apple/Shared`): the generator (`generate.go`, `cmd/generate`) checks the source with
  `Parse` and writes, or with `-check` compares and names every file that is missing, stale or extra:
  - `apple/Shared/Generated/ProjectIcons.swift`: the enum `ProjectIcon`, one case per icon in the source's order, its
    raw value the symbol, `default` the first one, and `localizedName`, the icon's name in the app's language;
  - `apple/Shared/Resources/<language>.lproj/ProjectIcons.strings`: the names, by the icon's `name`, one table per
    language.

  Regenerate with `go -C assets/project-icons run ./cmd/generate`. `apple/scripts/check.sh` runs this folder's tests
  and the generator with `-check` (step `project-icons`) when this folder or the generated files change. The Mac's
  tests (`macOSTests/ProjectIconPickerTests.swift`) read `icons.json` and check `ProjectIcon`, its names in both
  tables and the picker's cells against it.
- **Desktop** (`desktop/packages/shell/src/window/ProjectBadge.tsx`, `PROJECT_ICONS` and `DEFAULT_PROJECT_SYMBOL`,
  and `src/texts.ts`, the names as the texts `project_icon_<name>`): imports `icons.json` where it is, through Vite, bundled into the window's
  build. `desktop/app/vite.config.ts` and the vitest configs that load it allow the folder (`server.fs.allow`);
  `desktop/scripts/package.sh`, `check-linux.sh` and `.github/workflows/desktop.yml` list it among what the desktop
  reads outside its folder. The step `project-icons` of `desktop/scripts/check.sh` runs this folder's tests, and
  `packages/shell/test/projectIcons.test.ts` checks the list, the names and that every icon is drawn.
- **Android** draws the stored symbol (`ProjectBadgeIcon.kt`) and has no picker.

## Checks

```sh
cd assets/project-icons
go test ./...
```
