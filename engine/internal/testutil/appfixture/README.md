# The Mac app's data, as a fixture

What the engine imports from the Mac app (`serve` without `--embedded` when it starts, `legacy.import` on request), for the engine's Go tests and the app's scenarios that test the import.

- `preferences/savedProjects.json`, `preferences/savedSessions.json`: the values of those keys in the app's UserDefaults, as `SessionStore` writes them (`JSONEncoder()` of `[Project]` and `[SessionConfig]`: ids in upper case, dates in seconds since 2001, `workingDirectory` a file URL). `__ROOT__` stands for the folder the projects live in.
- `support/`: the app's `~/Library/Application Support/KoeCode` (`autonomy/`, `trusted_devices.json`).
- `support/trusted_devices.json`: the app's trusted devices byte for byte as `CertificateService` writes them (`JSONEncoder()` of `[CertificateService.TrustedDevice]`: a JSON array of `{id, name, certificateDER, addedAt}`, the UUID in upper case, `certificateDER` in base64 with `\/` for each slash, `addedAt` a Double of seconds since 2001-01-01 UTC). Two devices: A «iPhone del salón» (`6F1C2A4E-…`) and B «iPad de prueba» (`0B9E3F1A-…`). What `identity.import` takes.
- `identity.go` generates fresh self-signed P-256 identities for the Mac and both devices once per test process. `TrustedDevices` and `Install` replace the public certificates in the static wire example with the matching test certificates.

Contents: project P «Web» with three sessions and project Q «API» with one session, Koe without a project, wake settings, two followed sessions, a delegation policy in the app's old format (fine rules, which the engine's import ignores but for the pause), two open decisions and an answered one.

The engine reads the app's sources from the environment:

| Variable | Points at |
|---|---|
| `KOECODE_APP_DIR` | a copy of `support/` |
| `KOECODE_APP_PREFS` | a property list file (a value with a `/` or ending in `.plist`, XML or binary) or a preferences domain (a test suite) |

With `--data-dir` and neither variable the engine reads none of the user's data.

- **Go:** `appfixture.MacIdentity`, `X963`, `Devices` and `TrustedDevices` read the identity part; `ImportParams` is `identity.import` as the app sends it, and `TrustedDevice`, `TrustedDeviceEntries`, `TrustedDeviceWith` and `TrustedDevicesOf` build a `trusted_devices.json` of a test's own (the one copy of these helpers). `appfixture.Install(t)` copies `support/`, creates the projects' folders, writes the preferences as a property list with `__ROOT__` replaced, and sets both variables. `Fixture.WritePrefs` replaces the preferences for a test that changes the app's data.
- **The app's scenarios:** replace `__ROOT__` in each JSON, store it as `Data` under its key in a `UserDefaults(suiteName:)` (or a plist file), and start the engine with `KOECODE_APP_PREFS` set to the suite's name or the file and `KOECODE_APP_DIR` to a copy of `support/`.
