// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// The rule «Unused keys» (usage.go): each case of the README breaks it in a small repository, and the problem
// names the file, the key and the app.

// usageFS is a small catalog with a common key, keys of some platforms and a phrase of the voice.
func usageFS() fstest.MapFS {
	fs := spokenFS()
	fs["plans.en.arb"] = &fstest.MapFile{Data: []byte(`{
  "@@locale": "en",
  "plan_desk": "Click to open it.",
  "@plan_desk": {"x-platforms": ["desktop"], "x-platforms-reason": "A pointer."},
  "plan_phone": "Tap to open the plan.",
  "@plan_phone": {"x-platforms": ["android"], "x-platforms-reason": "A finger."},
  "plan_start": "Start plan",
  "plan_steps_count": "{count, plural, one {{count} step} other {{count} steps}}",
  "@plan_steps_count": {"placeholders": {"count": {"type": "int"}}}
}`)}
	fs["plans.es.arb"] = &fstest.MapFile{Data: []byte(`{
  "@@locale": "es",
  "plan_desk": "Haz clic para abrirlo.",
  "plan_phone": "Toca para abrir el plan.",
  "plan_start": "Lanzar plan",
  "plan_steps_count": "{count, plural, one {{count} paso} other {{count} pasos}}"
}`)}
	return fs
}

// usageRepo writes files into a new repository.
func usageRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := t.TempDir()
	for name, data := range files {
		p := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

// usedEverywhere names every key of usageFS where its apps use it.
func usedEverywhere() map[string]string {
	return map[string]string{
		// Apple: the common keys, the voice, the plural inside an extension of L10n.
		"apple/Shared/Plans/PlanView.swift":          "let a = L10n.planStart\nlet b = Spoken.permissionReadDetail(detail: d, language: l)\n",
		"apple/Shared/Plans/Plan+Localization.swift": "extension L10n {\n    static func size(_ n: Int) -> String {\n        \"\\(planStepsCount(count: n))\"\n    }\n}\n",
		// The common keys of validFS, and tap_to_open, of iOS and Android.
		"apple/Shared/Common.swift":            "[L10n.cancel, L10n.deleteTitle(name: n), L10n.linesMore(count: 2), L10n.tapToOpen]",
		"android/core/ui/src/main/kotlin/A.kt": "R.string.tap_to_open",
		// Android: its key, by its resource.
		"android/app/src/main/kotlin/Plan.kt": "val s = context.getString(R.string.plan_phone)\n",
		// The desktop: its key in t(…), and the voice in spokenText(…).
		"desktop/packages/plans/src/Plan.tsx":   `t("plan_desk"); spokenText(lang, "spoken_test_phrase");`,
		"desktop/packages/voice/src/Voice.ts":   `const KEYS = { read: "spoken_permission_read_detail" } as const;`,
		"desktop/packages/plans/src/Steps.tsx":  `t("plan_steps_count", n);`,
		"android/core/voice/src/main/Spoken.kt": `text("spoken_permission_read_detail"); text("spoken_test_phrase")`,
	}
}

func checkUses(t *testing.T, fsys fstest.MapFS, files map[string]string, target string) Problems {
	t.Helper()
	cat, probs := load(t, fsys)
	if len(probs) > 0 {
		t.Fatalf("the catalog breaks its rules:\n%v", probs)
	}
	probs, err := CheckRepoUses(usageRepo(t, files), cat, target)
	if err != nil {
		t.Fatal(err)
	}
	return probs
}

// expectUnused checks that a problem names the file, the key and the words (the app).
func expectUnused(t *testing.T, probs Problems, file, key, words string) {
	t.Helper()
	for _, p := range probs {
		s := p.String()
		if strings.HasPrefix(s, "source/"+file+": "+key+": ") && strings.Contains(s, words) {
			return
		}
	}
	t.Fatalf("no problem with %s, %s and %q; got:\n%v", file, key, words, probs)
}

func TestUsesAllUsed(t *testing.T) {
	for _, target := range append([]string{""}, Targets()...) {
		if probs := checkUses(t, usageFS(), usedEverywhere(), target); len(probs) > 0 {
			t.Errorf("target %q: unexpected problems:\n%v", target, probs)
		}
	}
}

// TestUsesCommonKeyWithoutUse: a common key no app names is unused, with and without a target.
func TestUsesCommonKeyWithoutUse(t *testing.T) {
	fs := edit(t, usageFS(), "plans.en.arb", `"@plan_steps_count": {"placeholders": {"count": {"type": "int"}}}`,
		`"@plan_steps_count": {"placeholders": {"count": {"type": "int"}}},
  "plan_stop": "Stop plan"`)
	fs = edit(t, fs, "plans.es.arb", `"plan_steps_count": "{count, plural, one {{count} paso} other {{count} pasos}}"`,
		`"plan_steps_count": "{count, plural, one {{count} paso} other {{count} pasos}}",
  "plan_stop": "Parar plan"`)
	for _, target := range append([]string{""}, Targets()...) {
		probs := checkUses(t, fs, usedEverywhere(), target)
		expectUnused(t, probs, "plans.en.arb", "plan_stop", "unused: no app names it (apple (L10n.planStop), android (R.string.plan_stop")
		if len(probs) != 1 {
			t.Errorf("target %q: want only plan_stop:\n%v", target, probs)
		}
	}
	// One app is enough.
	files := usedEverywhere()
	files["android/app/src/main/res/layout/plan.xml"] = `<TextView android:text="@string/plan_stop"/>`
	if probs := checkUses(t, fs, files, ""); len(probs) > 0 {
		t.Errorf("used by Android alone: %v", probs)
	}
}

// TestUsesPlatformKeyNotUsedByItsApp: a key of the desktop or of Android that its app does not name is unused by
// that app; with a target, only that app's check finds it.
func TestUsesPlatformKeyNotUsedByItsApp(t *testing.T) {
	for key, app := range map[string]string{"plan_desk": "desktop", "plan_phone": "android"} {
		files := usedEverywhere()
		for name, data := range files {
			files[name] = strings.ReplaceAll(strings.ReplaceAll(data, `t("`+key+`")`, ""), "R.string."+key, "")
		}
		for _, target := range append([]string{""}, Targets()...) {
			probs := checkUses(t, usageFS(), files, target)
			if target != "" && target != app {
				if len(probs) > 0 {
					t.Errorf("%s, target %s judges only its app: %v", key, target, probs)
				}
				continue
			}
			expectUnused(t, probs, "plans.en.arb", key, "unused by "+app+": x-platforms names "+app)
		}
		// Named by another app, it is still unused by its own.
		files["apple/Shared/Other.swift"] = "L10n." + SwiftName(key)
		expectUnused(t, checkUses(t, usageFS(), files, ""), "plans.en.arb", key, "unused by "+app)
	}
}

// TestUsesRemovingTheOnlyUse: a key named once is unused once that use goes, also a phrase of the voice and a key
// named inside an extension of L10n.
func TestUsesRemovingTheOnlyUse(t *testing.T) {
	cases := []struct{ file, old, area, key string }{
		{"apple/Shared/Plans/PlanView.swift", "L10n.planStart", "plans", "plan_start"},
		{"apple/Shared/Plans/Plan+Localization.swift", "planStepsCount(count: n)", "plans", "plan_steps_count"},
		{"android/app/src/main/kotlin/Plan.kt", "R.string.plan_phone", "plans", "plan_phone"},
		{"desktop/packages/plans/src/Plan.tsx", `t("plan_desk");`, "plans", "plan_desk"},
	}
	for _, c := range cases {
		files := usedEverywhere()
		if c.key == "plan_steps_count" {
			delete(files, "desktop/packages/plans/src/Steps.tsx")
		}
		files[c.file] = strings.Replace(files[c.file], c.old, "", 1)
		expectUnused(t, checkUses(t, usageFS(), files, ""), FileName(c.area, Template), c.key, "unused")
	}
	// The phrase of the voice: Apple names it through Spoken, Android and the desktop by its key.
	files := usedEverywhere()
	files["apple/Shared/Plans/PlanView.swift"] = "let a = L10n.planStart\n"
	delete(files, "desktop/packages/voice/src/Voice.ts")
	files["android/core/voice/src/main/Spoken.kt"] = `text("spoken_test_phrase")`
	expectUnused(t, checkUses(t, usageFS(), files, ""), "spoken.en.arb", "spoken_permission_read_detail",
		"no app names it (apple (Spoken.permissionReadDetail), android (\"spoken_permission_read_detail\"), desktop")
}

// TestUsesNotTestsNorGenerated: a use in a test, in generated code, in a script, in other people's code or outside
// the shipped sources is not a use.
func TestUsesNotTestsNorGenerated(t *testing.T) {
	for _, name := range []string{
		"apple/macOSTests/PlanTests.swift", "apple/iOSTests/PlanTests.swift", "apple/Shared/PlanViewTests.swift",
		"apple/Shared/Generated/L10n.swift", "apple/scripts/bench/Bench.swift", "apple/third_party/x/Sources/X.swift",
		"android/app/src/test/kotlin/PlanTest.kt", "android/app/src/androidTest/kotlin/PlanTest.kt",
		"android/app/src/debug/kotlin/Debug.kt", "android/app/build/generated/Plan.kt", "android/testing/src/main/Plan.kt",
		"desktop/packages/plans/test/Plan.test.tsx", "desktop/packages/plans/src/Plan.test.tsx",
		"desktop/packages/texts/src/generated/keys.ts", "desktop/packages/testing/src/fake.ts",
		"desktop/packages/plans/node_modules/x/index.ts", "desktop/app/screens/plans.ts", "desktop/src-tauri/src/plan.ts",
	} {
		files := map[string]string{name: `L10n.planStart R.string.plan_start t("plan_start")`}
		cat, _ := load(t, usageFS())
		uses, err := CollectUses(usageRepo(t, files))
		if err != nil {
			t.Fatal(err)
		}
		e := cat.Entry("plan_start")
		for _, app := range Targets() {
			if uses.Uses(app, e) {
				t.Errorf("%s counts as a use by %s", name, app)
			}
		}
	}
}

// TestUsesHowEachAppNamesAKey: the names each app's code uses a key by.
func TestUsesHowEachAppNamesAKey(t *testing.T) {
	cat, _ := load(t, usageFS())
	cases := []struct {
		app, file, code string
		used            bool
	}{
		{"apple", "apple/macOS/A.swift", "L10n.planStart", true},
		{"apple", "apple/watchOS/A.swift", "L10n\n    .planStart", true},
		{"apple", "apple/VoiceActivityWidget/A.swift", "Text(L10n.planStart)", true},
		{"apple", "apple/macOS/A.swift", "L10n.planStartTitle", false},
		{"apple", "apple/macOS/A.swift", "planStart", false},
		{"apple", "apple/macOS/A.swift", "extension L10n {\n    static var x: String { planStart }\n}\n", true},
		{"apple", "apple/macOS/A.swift", "extension L10n {\n}\nlet x = planStart\n", false},
		{"apple", "apple/macOS/A.swift", `"plan_start"`, false},
		{"android", "android/app/src/main/kotlin/A.kt", "stringResource(R.string.plan_start)", true},
		{"android", "android/core/ui/src/main/kotlin/A.kt", "pluralStringResource(R.plurals.plan_start, n)", true},
		{"android", "android/app/src/main/res/xml/a.xml", `android:title="@string/plan_start"`, true},
		{"android", "android/app/src/main/kotlin/A.kt", `"plan_start"`, false},
		{"android", "android/app/src/main/kotlin/A.kt", "R.string.plan_start_title", false},
		{"desktop", "desktop/packages/plans/src/A.tsx", `t("plan_start")`, true},
		{"desktop", "desktop/app/src/A.ts", `const M = { a: 'plan_start' };`, true},
		{"desktop", "desktop/packages/plans/src/A.tsx", "t(`plan_${what}`)", false},
		{"desktop", "desktop/packages/plans/src/A.tsx", `t("plan_start_title")`, false},
	}
	for _, c := range cases {
		uses, err := CollectUses(usageRepo(t, map[string]string{c.file: c.code}))
		if err != nil {
			t.Fatal(err)
		}
		if got := uses.Uses(c.app, cat.Entry("plan_start")); got != c.used {
			t.Errorf("%s, %s: %q: used %v, want %v", c.app, c.file, c.code, got, c.used)
		}
	}
}

// TestUsesSystemAndLocKey: Apple uses the keys of the system area (Info.plist) and a key with x-loc-key with no
// code naming them; x-loc-key is only for a key that reaches iOS.
func TestUsesSystemAndLocKey(t *testing.T) {
	fs := usageFS()
	fs["system.en.arb"] = &fstest.MapFile{Data: []byte(`{
  "@@locale": "en",
  "mic_usage": "KoeCode listens to you.",
  "@mic_usage": {"x-apple-key": "NSMicrophoneUsageDescription", "x-platforms": ["mac", "ios"], "x-platforms-reason": "Info.plist."}
}`)}
	fs["system.es.arb"] = &fstest.MapFile{Data: []byte(`{"@@locale": "es", "mic_usage": "KoeCode te escucha."}`)}
	fs = edit(t, fs, "plans.en.arb", `"@@locale": "en",`, `"@@locale": "en",
  "plan_alert": "You have a new alert.",
  "@plan_alert": {"x-loc-key": "The relay sends it as the loc-key of an APNs alert."},`)
	fs = edit(t, fs, "plans.es.arb", `"@@locale": "es",`, `"@@locale": "es",
  "plan_alert": "Tienes un aviso nuevo.",`)
	if probs := checkUses(t, fs, usedEverywhere(), ""); len(probs) > 0 {
		t.Fatalf("unexpected problems:\n%v", probs)
	}
	fs = edit(t, fs, "plans.en.arb", `{"x-loc-key": "The relay sends it as the loc-key of an APNs alert."}`,
		`{"x-loc-key": "The relay sends it.", "x-platforms": ["mac"], "x-platforms-reason": "The Mac."}`)
	expect(t, fs, "plans.en.arb", "plan_alert", "x-loc-key is for a key iOS looks up")
}

// TestRealUses: the repository's catalog has no unused key.
func TestRealUses(t *testing.T) {
	repo, err := FindRepo(".")
	if err != nil {
		t.Fatal(err)
	}
	cat, _, err := LoadRepo(repo)
	if err != nil {
		t.Fatal(err)
	}
	probs, err := CheckRepoUses(repo, cat, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(probs) > 0 {
		t.Fatalf("unused keys (assets/texts/README.md, «Unused keys»):\n%v", probs)
	}
}
