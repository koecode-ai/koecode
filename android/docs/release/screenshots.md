# Play screenshots

From `android/`, select a test emulator with `KOECODE_SCREENSHOT_DEVICE`
and run `scripts/screenshots.sh play`. Inspect the English and Spanish
sets under `docs/screenshots/play/` for real account or project data.
`scripts/screenshots.sh microphone` records the video that Play asks for
with the microphone's foreground service declaration.
Keep publisher images outside the source distribution.

The [validator](../../scripts/check-release-docs.sh) expects matching
filenames, four to eight PNGs per language, a 9:16 aspect ratio, width
of at least 1080 pixels and no alpha channel.
