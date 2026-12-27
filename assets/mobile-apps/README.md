# Mobile apps

The one source of «Link your phone» («Vincula tu móvil»), the welcome page where the Mac and the desktop app ask the
user to get KoeCode on their phone: where to get the app, and the page's illustration. Every app reads these files, or
what is generated from them, never a copy written by hand, so the Mac and the desktop show the same links, badges and
drawing.

- `stores.json`: the stores, in the order their badges are shown, each with its listing and its official badge in
  every language of the apps.
- `badges/`: the stores' official badges, as the stores publish them, never modified.
- devices-light.svg and devices-dark.svg: the shared welcome illustration in both appearances.
- `source.go`: the rules below, as code (`Load`); `source_test.go` checks the files against them and shows that each
  rule refuses what breaks it. The Go module (`koecode.ai/mobileapps`) is the standard library only.
- `generate.go` and `cmd/generate`: what the Mac takes from the source ([How each app takes it](#how-each-app-takes-it)).

## `stores.json`

`stores` is a list, in the order of the badges: the App Store's first, as Apple asks when its badge stands beside
other platforms' badges, then Google Play's. Each store has:

| Field | What |
|---|---|
| `id` | `app_store` or `google_play`. |
| `listing` | The app's listing, by language (`en`, `es`): the App Store in the storefront of the language (`/us/`, `/es/`), Google Play with `hl=<language>`. All of a store's listings name the same app. |
| `badge` | The official badge, by language: `file` (in `badges/`), `text` (what the badge says, the accessible name of its link), `width` and `height` (the SVG's `viewBox`, for the apps to keep its ratio), `sha256` (the digest of the file as published), `source` (where it was downloaded) and `retrieved` (the day). |

Verify both store links and their languages when publishing the mobile apps.

## The badges

The black «Download on the App Store» badge and the full-colour «Get it on Google Play» badge, in English (en-us) and
Spanish (es-es), downloaded on 2026-12-10:

- Apple: `https://toolbox.marketingtools.apple.com/api/v2/badges/download-on-the-app-store/black/{en-us|es-es}`
  (SVG, 119.66 × 40); the English one is byte-identical to the developer site's
  `https://developer.apple.com/assets/elements/badges/download-on-the-app-store.svg`. Guidelines:
  <https://developer.apple.com/app-store/marketing/guidelines/>.
- Google: the Partner Marketing Hub's assets of page 27277
  (`https://partnermarketinghub.withgoogle.com/storage/api/pages/27277/assets/`), «Digital Fullcolor» SVG, en-us
  `427b1544-b8c7-411f-a6f0-47680ccc6e6b` and es-es `e6a168a2-79de-465e-acaa-f57ca6b08f0d` (viewBox 238.96 × 70.87, no
  padding). Guidelines: <https://partnermarketinghub.withgoogle.com/brands/google-play/google-play/lockups-icons-badges/>.

The rules every app follows when it shows them:

- **Unmodified**: the file as published, never recoloured, cropped, redrawn or re-exported (`sha256` proves it). An
  app draws the SVG as it is, scaled with its ratio.
- **In the app's language**: the Spanish badges in Spanish, the English ones otherwise. «App Store» and «Google Play»
  are never translated (the test checks every `text` carries the store's name).
- **Order and colour**: the black App Store badge first, then Google Play's.
- **Size**: both at least 40 px high, Google Play's the same height as the others or more. The apps draw both 40 px
  high.
- **Clear space**: a quarter of the badge's height free around each (10 px at 40), so nothing else, the other badge
  included, comes nearer.
- **Each badge is a link** to its store's listing in the app's language, opened in the system's browser, named by the
  badge's `text`.
- **Only where the app is not reviewed by the App Store**: the App Store Review Guidelines (2.3.10) forbid images of
  other mobile platforms in an app that goes through App Store review. The Mac app is distributed outside the App
  Store, and the desktop app too, so they show both badges; the iPhone, iPad and Watch apps never do, and the Google
  Play badge's file and code go only into the macOS target, never into `apple/Shared` or iOS.

The badges are trademarks of Apple and Google, used under each holder's limited licence and guidelines, and are not
under the GPL: `desktop/TRADEMARKS.md` and `apple/TRADEMARKS.md` («Third-party marks») say so with the legal lines.
A modified version that cannot follow those guidelines takes the badges out of its welcome.

To update a badge, download it again from its source, replace the file, and update its `sha256`, `width`, `height`,
`source` and `retrieved`. Never edit the file.

## Device artwork

The 300 × 178 SVGs show the session list, the conversation and the watch waveform. The Mac asset catalog
references both files through relative symlinks in WelcomeDevices.imageset and switches appearance automatically.
The desktop imports the same SVGs as URLs. Neither app needs a generated drawing.

## How each app takes it

- **Desktop** (`desktop/packages/engines/src/welcome/mobileApps.tsx`): imports the files where they are, through
  Vite: the store JSON as a module and the badges and illustrations as URLs (`import.meta.glob(…?url)`), bundled into the window's
  build. `desktop/app/vite.config.ts` and the vitest configs that load the step allow the folder
  (`server.fs.allow`); `desktop/scripts/package.sh`, `check-linux.sh` and `.github/workflows/desktop.yml` list it
  among what the desktop reads outside its folder. The step `mobile-apps` of `desktop/scripts/check.sh` runs this
  folder's test, and the welcome's tests (`packages/engines/test/welcome.test.tsx`) read the files to check the
  page's links, badges and drawing against them.
- **Mac** (`apple/macOS/Views/OnboardingLinkPhoneStep.swift`): the same pattern as `assets/agents`, a generator in
  this module (`generate.go`, `cmd/generate`), which loads the source with `Load` and writes, or with `-check`
  compares and names every file that is missing, stale or extra:
  - `apple/macOS/Assets.xcassets/StoreBadges/<id>-<language>.imageset/`: each badge's SVG byte for byte, with a
    `Contents.json` that keeps its vector data (`preserves-vector-representation`) and never tints it; the Mac
    looks a badge up as `StoreBadges/<id>-<language>`;
  - `apple/macOS/Generated/MobileApps.swift`: the stores in order (listings, badge texts, sizes and image sets, by
    language).

  Regenerate with `go -C assets/mobile-apps run ./cmd/generate`. `apple/scripts/check.sh` runs this folder's tests and
  the generator with `-check` (step `mobile-apps`) when this folder or the generated files change, as it does for
  `agent-icons`. Only the macOS target takes them: the step `macos-only` (`apple/scripts/check-macos-only.py`) fails
  when a folder of another target (`Shared/`, iOS, watchOS, the extensions) names Google Play, `StoreBadges` or
  `MobileApps`. The Mac's tests (`macOSTests/OnboardingLinkPhoneStepTests.swift`) check the page's order, links,
  badges and pairing button.

## Checks

```sh
cd assets/mobile-apps
go test ./...
```

The tests check the source and the Mac's generator (`generate_test.go`: the badges byte for byte, the Swift in the
source's order, `-check` naming each kind of difference). The desktop's check (step `mobile-apps`) and the Apple
apps' (step `mobile-apps`) run them whenever this folder changes.
