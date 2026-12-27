// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mobileapps

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func generateMac(t *testing.T) *Output {
	t.Helper()
	fsys := os.DirFS(".")
	src, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	out, err := GenerateMac(src, fsys)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestTheMacGetsEveryBadgeUnmodifiedWithItsVectorData: an image set per store and language, with the badge's SVG
// byte for byte and a Contents.json that keeps its vector data and never tints it.
func TestTheMacGetsEveryBadgeUnmodifiedWithItsVectorData(t *testing.T) {
	out := generateMac(t)
	src, _ := Load(os.DirFS("."))
	for _, store := range src.Stores.Stores {
		for _, lang := range Languages {
			badge := store.Badge[lang]
			dir := MacBadgesDir + "/" + store.ID + "-" + lang + ".imageset/"
			published, err := os.ReadFile(badge.File)
			if err != nil {
				t.Fatal(err)
			}
			svg := out.Files[dir+filepath.Base(badge.File)]
			if !bytes.Equal(svg, published) {
				t.Errorf("%s: the generated SVG is not the published file byte for byte", dir)
			}
			contents := string(out.Files[dir+"Contents.json"])
			for _, want := range []string{`"filename" : "` + filepath.Base(badge.File) + `"`, `"preserves-vector-representation" : true`, `"template-rendering-intent" : "original"`} {
				if !strings.Contains(contents, want) {
					t.Errorf("%s: Contents.json lacks %s", dir, want)
				}
			}
		}
	}
	if !strings.Contains(string(out.Files[MacBadgesDir+"/Contents.json"]), `"provides-namespace" : true`) {
		t.Error("the badges' folder gives no namespace: the Mac looks them up as StoreBadges/<id>-<language>")
	}
	if got, want := len(out.Files), 2+len(src.Stores.Stores)*len(Languages)*2; got != want {
		t.Errorf("%d files, want %d", got, want)
	}
}

// TestTheMacSwiftHasTheSourceInOrder: the stores in the badges' order, each listing, text, size and image set by
// language.
func TestTheMacSwiftHasTheSourceInOrder(t *testing.T) {
	swift := string(generateMac(t).Files[MacSwift])
	src, _ := Load(os.DirFS("."))
	if !strings.HasPrefix(swift, "// SPDX-License-Identifier: GPL-3.0-or-later\n// Copyright © 2026 Think Big Labs S.L.\n") {
		t.Error("the Swift does not start with the Apple apps' licence header")
	}
	last := -1
	for _, store := range src.Stores.Stores {
		at := strings.Index(swift, `id: "`+store.ID+`"`)
		if at <= last {
			t.Fatalf("%s is not after the store before it", store.ID)
		}
		last = at
		for _, lang := range Languages {
			badge := store.Badge[lang]
			for _, want := range []string{
				"." + lang + `: "` + store.Listing[lang] + `"`,
				"." + lang + `: Badge(image: "` + MacBadgeImage(store.ID, lang) + `", text: "` + badge.Text + `", width: ` + number(badge.Width) + ", height: " + number(badge.Height) + ")",
			} {
				if !strings.Contains(swift, want) {
					t.Errorf("the Swift lacks %s", want)
				}
			}
		}
	}
}

func TestSwiftStringEscapes(t *testing.T) {
	for in, want := range map[string]string{`a"b\c`: `"a\"b\\c"`, "x › y": `"x\u{A0}›\u{A0}y"`, "Consíguelo": `"Consíguelo"`} {
		if got := swiftString(in); got != want {
			t.Errorf("swiftString(%q) = %s, want %s", in, got, want)
		}
	}
}

// TestCheckNamesWhatIsMissingStaleOrExtra: written, the files check clean; then each kind of difference is named
// with its file, and writing again puts everything right.
func TestCheckNamesWhatIsMissingStaleOrExtra(t *testing.T) {
	out := generateMac(t)
	root := t.TempDir()
	if problems, err := Check(root, out); err != nil || len(problems) != len(out.Files) {
		t.Fatalf("an empty repository: %v problems, %v; want every file missing", problems, err)
	}
	if err := Write(root, out); err != nil {
		t.Fatal(err)
	}
	if problems, err := Check(root, out); err != nil || len(problems) != 0 {
		t.Fatalf("after writing: %v, %v", problems, err)
	}
	at := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	stale := MacBadgesDir + "/app_store-en.imageset/app-store-en.svg"
	extra := MacBadgesDir + "/old-en.imageset/old.svg"
	if err := os.WriteFile(at(stale), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(at(MacSwift)); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(at(extra)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at(extra), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	problems, err := Check(root, out)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range problems {
		got = append(got, p.String())
	}
	want := []string{stale + " is stale", MacSwift + " is missing", extra + " is extra"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if err := Write(root, out); err != nil {
		t.Fatal(err)
	}
	if problems, err := Check(root, out); err != nil || len(problems) != 0 {
		t.Fatalf("after writing again: %v, %v", problems, err)
	}
	if _, err := os.Stat(filepath.Dir(at(extra))); !os.IsNotExist(err) {
		t.Error("the image set left empty is still there")
	}
}
