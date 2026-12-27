// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package guide

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFile writes a file of a fake repository, creating its folders.
func writeFile(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeRepo is a repository with an empty folder for each app.
func fakeRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, target := range appTargets() {
		writeFile(t, root, AppTree(target)+"/README.md", "app\n")
	}
	return root
}

// mentions tells whether one of the problems has every one of the words in its text.
func mentions(problems []Problem, words ...string) bool {
	for _, p := range problems {
		s := p.String()
		all := true
		for _, w := range words {
			all = all && strings.Contains(s, w)
		}
		if all {
			return true
		}
	}
	return false
}

func TestAStrayPageInAnAppTreeFailsNamingTargetAndPage(t *testing.T) {
	strays := map[string]string{
		"apple":   "apple/Shared/Resources/Guide/guide-foo.en.md",
		"android": "android/app/src/main/assets/guide/guide-foo.en.md",
		"desktop": "desktop/packages/distribution/guide/guide-foo.en.md",
	}
	for target, rel := range strays {
		repo := fakeRepo(t)
		if problems, err := CheckTree(repo, target); err != nil || len(problems) > 0 {
			t.Fatalf("%s: a clean tree gives %v, %v", target, problems, err)
		}
		writeFile(t, repo, rel, "# Foo\n")
		problems, err := CheckTree(repo, target)
		if err != nil {
			t.Fatal(err)
		}
		if !mentions(problems, "target "+target, "`foo`", rel) {
			t.Errorf("%s: a stray %s gives %v", target, rel, problems)
		}
		// Each app's check looks only in its own folder.
		for other := range strays {
			if other == target {
				continue
			}
			if problems, _ := CheckTree(repo, other); len(problems) > 0 {
				t.Errorf("%s: %s's stray page fails it: %v", other, target, problems)
			}
		}
	}
}

func TestAStrayIndexInAnAppTreeFails(t *testing.T) {
	repo := fakeRepo(t)
	writeFile(t, repo, "android/app/src/main/assets/guide/"+OutputIndexFile, "{}")
	problems, _ := CheckTree(repo, "android")
	if !mentions(problems, "target android", "guide index") {
		t.Errorf("a stray index gives %v", problems)
	}
}

func TestBuildFoldersAreNotScanned(t *testing.T) {
	repo := fakeRepo(t)
	for _, rel := range []string{
		"apple/build/Guide/guide-foo.en.md",
		"android/app/build/generated/guide/guide-foo.en.md",
		"android/.gradle/guide-foo.en.md",
		"desktop/node_modules/.cache/guide/guide-foo.en.md",
		"desktop/packages/distribution/.cache/guide/guide-foo.en.md",
		"desktop/app/dist/guide-foo.en.md",
		"desktop/target/guide-foo.en.md",
		"apple/DerivedData/guide-foo.en.md",
	} {
		writeFile(t, repo, rel, "# Foo\n")
	}
	for _, target := range appTargets() {
		if problems, err := CheckTree(repo, target); err != nil || len(problems) > 0 {
			t.Errorf("%s: generated pages in build folders give %v, %v", target, problems, err)
		}
	}
	// The illustrations are named guide-<page> too, but are not pages.
	writeFile(t, repo, "apple/Shared/Assets.xcassets/Guide/guide-voice.imageset/guide-voice-dark.svg", "<svg/>")
	if problems, _ := CheckTree(repo, "apple"); len(problems) > 0 {
		t.Errorf("an illustration gives %v", problems)
	}
}

func TestOnlyAppTargetsHaveATree(t *testing.T) {
	for _, target := range []string{"full", "motor", "web"} {
		if _, err := CheckTree(t.TempDir(), target); err == nil {
			t.Errorf("CheckTree(%q) works", target)
		}
	}
}

const whatsNew = `---
version: 9.9.9
status: reviewed
---
# KoeCode 9.9.9

<!-- A reviewer note may say anything: https://example.com, 3,99 €, buy. -->

## Plans {#plans symbol=list.bullet guide=plans}
Plans run on their own.

## Koe {#koe symbol=person.wave.2 guide=koe}
Koe can manage your sessions.

## More changes {#more}
- One line.
`

func checkNews(t *testing.T, target, text string) []Problem {
	t.Helper()
	repo := fakeRepo(t)
	writeFile(t, repo, AppTree(target)+"/res/whatsnew/whatsnew-9.9.9.en.md", text)
	problems, err := CheckWhatsNew(repo, target, generate(t, loadSource(t), target))
	if err != nil {
		t.Fatal(err)
	}
	return problems
}

func TestWhatsNewOfEveryApp(t *testing.T) {
	for _, target := range appTargets() {
		if problems := checkNews(t, target, whatsNew); len(problems) > 0 {
			t.Errorf("%s: a good version file gives %v", target, problems)
		}

		broken := strings.Replace(whatsNew, "guide=plans", "guide=planes", 1)
		if p := checkNews(t, target, broken); !mentions(p, "target "+target, "guide=planes", "whatsnew-9.9.9.en.md:9") {
			t.Errorf("%s: a broken guide= gives %v", target, p)
		}

		amount := strings.Replace(whatsNew, "Plans run on their own.", "Plans run on their own, for 3,99 €.", 1)
		if p := checkNews(t, target, amount); !mentions(p, "target "+target, "amount") {
			t.Errorf("%s: an amount gives %v", target, p)
		}

		url := strings.Replace(whatsNew, "Plans run on their own.", "See https://koecode.ai.", 1)
		if p := checkNews(t, target, url); !mentions(p, "target "+target, "web address") {
			t.Errorf("%s: a web address gives %v", target, p)
		}
	}
}

func TestPurchaseInTheVersionHistory(t *testing.T) {
	buy := strings.Replace(whatsNew, "Koe can manage your sessions.", "start the trial from Settings.", 1)
	for _, target := range []string{"apple", "android"} {
		if p := checkNews(t, target, buy); !mentions(p, "target "+target, `"trial"`, "whatsnew-9.9.9.en.md:13") {
			t.Errorf("%s: purchase content in the version history gives %v", target, p)
		}
	}
	// The desktop app may tell how to buy, so its version history may say how.
	if p := checkNews(t, "desktop", buy); len(p) > 0 {
		t.Errorf("desktop: purchase content in the version history gives %v", p)
	}
}

func TestTheAppsVersionHistoriesPass(t *testing.T) {
	repo := filepath.Join("..", "..")
	src := loadSource(t)
	for _, target := range appTargets() {
		problems, err := CheckWhatsNew(repo, target, generate(t, src, target))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range problems {
			t.Errorf("%s: %v", target, p)
		}
	}
}

func TestAStaleOutputFailsNamingPageAndLanguage(t *testing.T) {
	src := loadSource(t)
	for _, target := range Targets() {
		out := generate(t, src, target)
		dir := filepath.Join(t.TempDir(), "guide")
		write := func() {
			if err := WriteDir(dir, out); err != nil {
				t.Fatal(err)
			}
		}
		compare := func() []Problem {
			p, err := CompareDir(dir, target, out)
			if err != nil {
				t.Fatal(err)
			}
			return p
		}
		write()
		if p := compare(); len(p) > 0 {
			t.Fatalf("%s: a fresh output gives %v", target, p)
		}

		writeFile(t, dir, OutputName("voice", "es"), "# Voz\n\nTexto viejo.\n")
		if p := compare(); !mentions(p, "target "+target, "page `voice` in `es`", "stale") {
			t.Errorf("%s: a changed page gives %v", target, p)
		}
		write()

		if err := os.Remove(filepath.Join(dir, OutputName("plans", "en"))); err != nil {
			t.Fatal(err)
		}
		if p := compare(); !mentions(p, "target "+target, "page `plans` in `en`", "missing") {
			t.Errorf("%s: a missing page gives %v", target, p)
		}
		write()

		writeFile(t, dir, OutputName("foo", "en"), "# Foo\n")
		if p := compare(); !mentions(p, "target "+target, "page `foo` in `en`", "not in the source") {
			t.Errorf("%s: an extra page gives %v", target, p)
		}
		write()

		writeFile(t, dir, OutputIndexFile, "{}")
		if p := compare(); !mentions(p, "target "+target, "guide index", "stale") {
			t.Errorf("%s: a changed index gives %v", target, p)
		}
	}
}

func TestFindRepo(t *testing.T) {
	repo, err := FindRepo(filepath.Join("cmd", "guide"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "assets", "guide", "go.mod")); err != nil {
		t.Errorf("FindRepo gives %s: %v", repo, err)
	}
	if _, err := FindRepo(t.TempDir()); err == nil {
		t.Error("FindRepo finds a repository in an empty folder")
	}
}
