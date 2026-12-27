// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoCopiesInApp: a .strings, .stringsdict or .xcstrings in apple/ is a problem naming it; ProjectIcons.strings
// is not, and neither is a repository without apple/.
func TestNoCopiesInApp(t *testing.T) {
	repo := t.TempDir()
	if probs, err := CheckAppCopies(repo); err != nil || len(probs) > 0 {
		t.Fatalf("no apple/: %v %v", probs, err)
	}
	write := func(name string) {
		p := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`"cancel" = "Cancel";`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("apple/Shared/Resources/en.lproj/ProjectIcons.strings")
	write("apple/Shared/Generated/L10n.swift")
	if probs, err := CheckAppCopies(repo); err != nil || len(probs) > 0 {
		t.Fatalf("only ProjectIcons.strings: %v %v", probs, err)
	}
	for _, name := range []string{"apple/watchOS/Resources/es.lproj/Localizable.strings", "apple/macOS/Buying.stringsdict", "apple/iOS/Localizable.xcstrings"} {
		write(name)
		probs, err := CheckAppCopies(repo)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, p := range probs {
			found = found || strings.HasPrefix(p.String(), name+": a table of texts in apple/")
		}
		if !found {
			t.Errorf("%s is not reported: %v", name, probs)
		}
	}
}

// TestNoCopiesInDesktop: a texts/<name>.json in a package of desktop/packages is a problem naming it, and so is a
// spoken table written by hand (spoken.json, spoken.<lang>.json), the voice's old tables among them; other JSON files,
// node_modules and a repository without desktop/ are not.
func TestNoCopiesInDesktop(t *testing.T) {
	repo := t.TempDir()
	if probs, err := CheckDesktopCopies(repo); err != nil || len(probs) > 0 {
		t.Fatalf("no desktop/: %v %v", probs, err)
	}
	write := func(name string) {
		p := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`{"cancel": "Cancel"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("desktop/packages/shell/package.json")
	write("desktop/packages/distribution/licenses/third-party-licenses.json")
	write("desktop/packages/voice/node_modules/x/texts/spoken.es.json")
	write("desktop/packages/voice/node_modules/.cache/koe-spoken/run-1/spoken.json")
	if probs, err := CheckDesktopCopies(repo); err != nil || len(probs) > 0 {
		t.Fatalf("no table: %v %v", probs, err)
	}
	for _, name := range []string{
		"desktop/packages/shell/texts/x.en.json",
		"desktop/packages/voice/texts/desktop.es.json",
		"desktop/packages/sessions/texts/imported.en.json",
		"desktop/packages/voice/texts/spoken.en.json",
		"desktop/packages/voice/texts/spoken.es.json",
		"desktop/packages/voice/src/spoken.json",
		"desktop/packages/voice/test/fixtures/spoken.fr.json",
	} {
		write(name)
		probs, err := CheckDesktopCopies(repo)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, p := range probs {
			found = found || strings.HasPrefix(p.String(), name+": a table of texts in the desktop app")
		}
		if !found {
			t.Errorf("%s is not reported: %v", name, probs)
		}
	}
}

// TestNoCopiesInAndroid: a strings.xml in a res/values*/ folder of android/, or another values file with texts, is a
// problem naming it, and so is the voice's old table (voice_phrases.xml) or a spoken table written by hand
// (spoken.json, spoken.<lang>.json); a values file without texts, third_party/ and the build folders are not, and
// neither is a repository without android/.
func TestNoCopiesInAndroid(t *testing.T) {
	repo := t.TempDir()
	if probs, err := CheckAndroidCopies(repo); err != nil || len(probs) > 0 {
		t.Fatalf("no android/: %v %v", probs, err)
	}
	write := func(name, content string) {
		p := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text := `<resources><string name="cancel">Cancel</string></resources>`
	write("android/app/src/main/res/values/themes.xml", `<resources><style name="Theme.KoeCode" parent="x"/></resources>`)
	write("android/third_party/termux-terminal/terminal-view/src/main/res/values/strings.xml", text)
	write("android/app/build/generated/res/values/strings.xml", text)
	write("android/.gradle/res/values/strings.xml", text)
	write("android/core/voice/build/generated/spoken/ai/koecode/voice/spoken/spoken.json", `{}`)
	if probs, err := CheckAndroidCopies(repo); err != nil || len(probs) > 0 {
		t.Fatalf("only a theme, third_party/ and builds: %v %v", probs, err)
	}
	for _, f := range []struct{ name, content string }{
		{"android/app/src/main/res/values/strings.xml", `<resources/>`},
		{"android/app/src/main/res/values-es/strings.xml", text},
		{"android/core/ui/src/main/res/values-es/strings.xml", text},
		{"android/app/src/debug/res/values/debug_texts.xml", `<resources><plurals name="files"><item quantity="other">%d</item></plurals></resources>`},
		{"android/core/voice/src/main/res/values/voice_phrases.xml", text},
		{"android/app/src/main/res/values/voice_phrases.xml", text},
		{"android/app/src/main/res/values-es/voice_phrases.xml", text},
		{"android/core/voice/src/main/resources/ai/koecode/voice/spoken/spoken.json", `{"languages": []}`},
		{"android/app/src/main/assets/spoken.es.json", `{"spoken_speak_now": "Habla ahora"}`},
	} {
		write(f.name, f.content)
		probs, err := CheckAndroidCopies(repo)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, p := range probs {
			found = found || strings.HasPrefix(p.String(), f.name+": a table of texts in the Android app")
		}
		if !found {
			t.Errorf("%s is not reported: %v", f.name, probs)
		}
	}
}
