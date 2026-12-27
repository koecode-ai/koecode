# Release notes

Starting with 3.0.0, edit `VERSION.en.md` and `VERSION.es.md` here using
the format of the [English entries](3.0.0.en.md). Keep shared entries applicable
to all apps. Append platform-specific entries in `android-VERSION.en.md`,
`desktop-VERSION.en.md` or `apple-VERSION.en.md` and their Spanish counterparts.

From the root, run `python3 assets/whatsnew/generate.py` (Python 3.9+).
Commit the generated resources with the sources. The apps discover the files
by name. For release, set the date and reviewed status here before regenerating.
Check with `python3 assets/whatsnew/generate.py --check` and
`python3 apple/scripts/whatsnew.py check 3.0.0 --allow-draft` during review.
`scripts/release` refuses to package or publish an app while the notes of its
version are missing, stale or a draft.
