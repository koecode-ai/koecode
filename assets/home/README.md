# Home

The one source of the illustrations of the empty home, the screen an app shows when there is nothing open yet: one
line drawing for each of its three ways in. Every app reads these files, or what is generated from them, never a copy
redrawn by hand, so all the apps show the same drawings.

| Way in | Files |
|---|---|
| Create your first project | `project-*.svg` |
| Talk to the agent with your voice | `voice-*.svg` |
| Pair your phone | `phone-*.svg` |

Each drawing comes in four files:

- `<name>-light.svg` and `<name>-dark.svg`: the full drawing, 240 × 128, for the light and the dark appearance.
- `<name>-compact-light.svg` and `<name>-compact-dark.svg`: a simpler drawing, 120 × 64, for a narrow window, where the
  full one would be too small to read.

The rules of the drawings:

- **Lines, grays and one blue**: 2 px strokes with round caps and joins, grays for everything and the app's blue
  (`#007AFF` light, `#0A84FF` dark) for the one thing each drawing is about.
- **Shown at 1:1**, at the size of their `viewBox`, so the lines keep to the pixel grid. An app may scale them only by
  whole factors.
- **The dark file is the light one with its colours swapped**, nothing else: the same shapes in the same places.

To change a drawing, edit both of its files of the same size, light and dark, and every app takes the change.

## The rules as code

`source.go` checks the files against the rules above (`Load`): every way's four files and no other drawing, each at
the size of its kind, only basic shapes (no text, filter, mask, pattern, gradient or image), colours as `#RRGGBB`,
every stroke 2 wide with round caps and joins, the app's blue in each, and the dark file the light one with its
colours swapped, one colour always to the same one and the blue to the blue. `source_test.go` checks the folder and
breaks each rule once to show it is refused. The Go module (`koecode.ai/homeart`) is the standard library only.

## How each app takes it

- **Apple** (the Mac, the iPhone and the iPad, `apple/Shared/Home/HomeView.swift`): a generator in this module
  (`generate.go`, `cmd/generate`) writes one image set per drawing into the shared asset catalogue,
  `apple/Shared/Assets.xcassets/Home/<way>.imageset` and `<way>-compact.imageset`, with the light and the dark file
  byte for byte, the dark one for the dark appearance, the vector data kept and never tinted. The apps look a drawing
  up as `Home/<way>` or `Home/<way>-compact` and draw it at its own size. Regenerate every app's files with
  `go -C assets/home run ./cmd/generate`; with `-check` it names every file that is missing, stale or extra instead.
  `apple/scripts/check.sh` runs this folder's tests and the generator with `-check` (step `home-art`, every app's
  files) when this folder or the image sets change.
- **Desktop** (Linux and Windows, `desktop/packages/shell/src/window/Home.tsx`): reads the SVG files where they are,
  with Vite's glob import (`import.meta.glob` of `assets/home/*.svg`), with no copy and no generator. Its test
  (`desktop/packages/shell/test/home.test.tsx`) checks that it uses every drawing here and no other; it looks only at
  the `.svg` files, so the Go files of this folder do not concern it.

## Checks

```sh
cd assets/home
go test ./...
```
