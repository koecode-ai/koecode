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

// swiftFS is the small valid catalog with a key of each kind of platforms: the Mac alone, the Mac and the
// phones, the Mac and the desktop app, the desktop app alone, and two arguments of both types.
func swiftFS(t *testing.T) fstest.MapFS {
	fs := validFS()
	fs = edit(t, fs, "plans.en.arb", `"plan_start": "Start plan"`, `"plan_desktop_only": "Desktop only",
  "@plan_desktop_only": {"x-platforms": ["desktop"], "x-platforms-reason": "Only the desktop app."},
  "plan_mac_desktop": "Mac and desktop",
  "@plan_mac_desktop": {"x-platforms": ["mac", "desktop"], "x-platforms-reason": "Computers."},
  "plan_mac_only": "Mac only",
  "@plan_mac_only": {"x-platforms": ["mac"], "x-platforms-reason": "Only the Mac."},
  "plan_mac_phones": "Mac and phones",
  "@plan_mac_phones": {"x-platforms": ["mac", "ios"], "x-platforms-reason": "No watch."},
  "plan_start": "Start plan",
  "plan_steps_done": "{done} of {total} steps by {who}",
  "@plan_steps_done": {"placeholders": {"done": {"type": "int"}, "total": {"type": "int"}, "who": {"type": "string"}}}`)
	fs = edit(t, fs, "plans.es.arb", `"plan_start": "Lanzar plan"`, `"plan_desktop_only": "Solo escritorio",
  "plan_mac_desktop": "Mac y escritorio",
  "plan_mac_only": "Solo Mac",
  "plan_mac_phones": "Mac y móviles",
  "plan_start": "Lanzar plan",
  "plan_steps_done": "{who}: {done} de {total} pasos"`)
	return fs
}

func generateSwift(t *testing.T, fs fstest.MapFS) (shared, mac string) {
	t.Helper()
	files := generateSwiftFiles(t, fs)
	return string(files[0].Data), string(files[1].Data)
}

func generateSwiftFiles(t *testing.T, fs fstest.MapFS) []GeneratedFile {
	t.Helper()
	cat, probs := load(t, fs)
	files, err := GenerateSwift(cat, probs)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 || files[0].Path != SwiftSharedFile || files[1].Path != SwiftMacFile || files[2].Path != SwiftSpokenFile {
		t.Fatalf("files: %v", files)
	}
	return files
}

// TestSwiftSpoken: one function per phrase of the voice, named after its key without spoken_, with its
// arguments labelled by name and the voice's language last; it reads the phrase through SpokenTable, filling
// the arguments by name; a phrase of some Apple platforms is under their condition; a placeholder called
// language is a problem.
func TestSwiftSpoken(t *testing.T) {
	fs := edit(t, spokenFS(), "spoken.en.arb", `"spoken_permission_read_detail": "I need`, `"spoken_mac_count": "{count} on the Mac {repeat}",
  "@spoken_mac_count": {"x-platforms": ["mac", "desktop"], "x-platforms-reason": "Computers.", "placeholders": {"count": {"type": "int"}, "repeat": {"type": "string"}}},
  "spoken_permission_read_detail": "I need`)
	fs = edit(t, fs, "spoken.es.arb", `"spoken_permission_read_detail": "Necesito`, `"spoken_mac_count": "{count} en el Mac {repeat}",
  "spoken_permission_read_detail": "Necesito`)
	spoken := string(generateSwiftFiles(t, fs)[2].Data)
	for _, want := range []string{
		"// Generated from assets/texts: do not edit. Regenerate with `go -C assets/texts run ./cmd/texts swift`.\n",
		"nonisolated public enum Spoken {\n",
		"    #if os(macOS)\n    /// {count} on the Mac {repeat}\n    public static func macCount(count: Int, repeat repeatValue: String, language: String) -> String {\n" +
			"        SpokenTable.shared.text(\"spoken_mac_count\", language: language, arguments: [\"count\": String(count), \"repeat\": repeatValue])\n    }\n    #endif\n",
		"    /// I need permission to read {detail}.\n    public static func permissionReadDetail(detail: String, language: String) -> String {\n" +
			"        SpokenTable.shared.text(\"spoken_permission_read_detail\", language: language, arguments: [\"detail\": detail])\n    }\n",
		"    public static func testPhrase(language: String) -> String {\n        SpokenTable.shared.text(\"spoken_test_phrase\", language: language)\n    }\n",
	} {
		if !strings.Contains(spoken, want) {
			t.Errorf("Spoken.swift lacks %q:\n%s", want, spoken)
		}
	}
	if SpokenSwiftName("spoken_permission_read_detail") != "permissionReadDetail" {
		t.Error("SpokenSwiftName does not drop spoken_")
	}
	// The interface's files do not get the voice's phrases.
	shared, mac := generateSwift(t, fs)
	if strings.Contains(shared+mac, "spoken_") {
		t.Error("L10n has a phrase of the voice")
	}

	fs = edit(t, spokenFS(), "spoken.en.arb", `"@spoken_permission_read_detail": {"placeholders": {"detail": {"type": "string"}}}`,
		`"@spoken_permission_read_detail": {"placeholders": {"detail": {"type": "string"}, "language": {"type": "string"}}}`)
	fs = edit(t, fs, "spoken.en.arb", `read {detail}.`, `read {detail} in {language}.`)
	fs = edit(t, fs, "spoken.es.arb", `leer {detail}.`, `leer {detail} en {language}.`)
	fs = edit(t, fs, "spoken.fr.arb", `lire {detail}.`, `lire {detail} en {language}.`)
	cat, probs := load(t, fs)
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	if _, err := GenerateSwift(cat, nil); err == nil || !strings.Contains(err.Error(), "spoken_permission_read_detail") || !strings.Contains(err.Error(), "language") {
		t.Fatalf("want a problem naming the placeholder language, got %v", err)
	}
}

// TestSwiftAccessors: one accessor per key, named after it, with labelled and typed arguments; a plural
// takes an Int; the header says it is generated and how to regenerate it.
func TestSwiftAccessors(t *testing.T) {
	shared, _ := generateSwift(t, swiftFS(t))
	for _, want := range []string{
		"// SPDX-License-Identifier: GPL-3.0-or-later\n",
		"// Generated from assets/texts: do not edit. Regenerate with `go -C assets/texts run ./cmd/texts swift`.\n",
		"nonisolated public enum L10n {\n",
		"    /// Cancel\n    public static let cancel = String(localized: \"cancel\")\n",
		"    public static func deleteTitle(name: String) -> String {\n        String(format: String(localized: \"delete_title\"), name)\n    }\n",
		"    public static func linesMore(count: Int) -> String {\n        String(format: String(localized: \"lines_more\"), count)\n    }\n",
		"    public static func planStepsDone(done: Int, total: Int, who: String) -> String {\n        String(format: String(localized: \"plan_steps_done\"), done, total, who)\n    }\n",
	} {
		if !strings.Contains(shared, want) {
			t.Errorf("L10n.swift lacks %q:\n%s", want, shared)
		}
	}
	if SwiftName("plan_status_needs_attention") != "planStatusNeedsAttention" || SwiftName("onboarding_feature_1") != "onboardingFeature1" {
		t.Error("SwiftName does not write lowerCamelCase")
	}
}

// TestSwiftPlatforms: a key of some Apple platforms is under their condition; one of the Mac alone, even
// with the desktop app, is only in the Mac's file; one of no Apple platform has no accessor.
func TestSwiftPlatforms(t *testing.T) {
	shared, mac := generateSwift(t, swiftFS(t))
	for _, want := range []string{
		"    #if os(macOS) || os(iOS)\n    /// Mac and phones\n    public static let planMacPhones = String(localized: \"plan_mac_phones\")\n    #endif\n",
		"    #if os(iOS)\n    /// Tap to open it.\n    public static let tapToOpen",
	} {
		if !strings.Contains(shared, want) {
			t.Errorf("L10n.swift lacks %q:\n%s", want, shared)
		}
	}
	for _, absent := range []string{"planMacOnly", "planMacDesktop", "planDesktopOnly", "#if os(macOS)\n"} {
		if strings.Contains(shared, absent) {
			t.Errorf("L10n.swift has %q:\n%s", absent, shared)
		}
	}
	if !strings.HasPrefix(mac[strings.Index(mac, "#if"):], "#if os(macOS)\n") || !strings.HasSuffix(mac, "}\n#endif\n") {
		t.Errorf("L10n+Mac.swift is not all under #if os(macOS):\n%s", mac)
	}
	for _, want := range []string{
		"    nonisolated public static let planMacOnly = String(localized: \"plan_mac_only\")\n",
		"    nonisolated public static let planMacDesktop = String(localized: \"plan_mac_desktop\")\n",
	} {
		if !strings.Contains(mac, want) {
			t.Errorf("L10n+Mac.swift lacks %q:\n%s", want, mac)
		}
	}
	for _, absent := range []string{"planDesktopOnly", "cancel", "planMacPhones"} {
		if strings.Contains(mac, absent) {
			t.Errorf("L10n+Mac.swift has %q", absent)
		}
	}
}

// TestSwiftNames: a key whose name is a Swift keyword is written in backticks, and so is nothing else; two
// keys with the same accessor fail, naming both.
func TestSwiftNames(t *testing.T) {
	fs := edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"plan_start": "Start plan", "repeat": "Repeat"`)
	fs = edit(t, fs, "plans.es.arb", `"plan_start": "Lanzar plan"`, `"plan_start": "Lanzar plan", "repeat": "Repetir"`)
	shared, _ := generateSwift(t, fs)
	if !strings.Contains(shared, "public static let `repeat` = String(localized: \"repeat\")") {
		t.Errorf("the keyword is not quoted:\n%s", shared)
	}
	fs = edit(t, validFS(), "plans.en.arb", `"plan_start": "Start plan"`, `"plan_a1": "A", "plan_a_1": "B", "plan_start": "Start plan"`)
	fs = edit(t, fs, "plans.es.arb", `"plan_start": "Lanzar plan"`, `"plan_a1": "A", "plan_a_1": "B", "plan_start": "Lanzar plan"`)
	cat, probs := load(t, fs)
	if len(probs) > 0 {
		t.Fatal(probs)
	}
	_, err := GenerateSwift(cat, nil)
	if err == nil || !strings.Contains(err.Error(), "planA1") || !strings.Contains(err.Error(), "plan_a_1") || !strings.Contains(err.Error(), "plan_a1") {
		t.Fatalf("want a problem naming both keys, got %v", err)
	}
}

// TestSwiftStale: StaleFiles names a file that is missing or not what the catalog generates.
func TestSwiftStale(t *testing.T) {
	cat, _ := load(t, swiftFS(t))
	files, err := GenerateSwift(cat, nil)
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	if stale := StaleFiles(repo, files); len(stale) != 3 {
		t.Fatalf("missing files: %v", stale)
	}
	if err := WriteFiles(repo, files); err != nil {
		t.Fatal(err)
	}
	if stale := StaleFiles(repo, files); len(stale) != 0 {
		t.Fatalf("fresh files: %v", stale)
	}
	p := filepath.Join(repo, filepath.FromSlash(SwiftSharedFile))
	if err := os.WriteFile(p, []byte("// edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if stale := StaleFiles(repo, files); len(stale) != 1 || stale[0] != SwiftSharedFile {
		t.Fatalf("an edited L10n.swift: %v", stale)
	}
}
