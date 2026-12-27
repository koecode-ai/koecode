// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package homeart

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func generateApple(t *testing.T) (*Source, *Output) {
	t.Helper()
	fsys := os.DirFS(".")
	src, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	out, err := GenerateApple(src, fsys)
	if err != nil {
		t.Fatal(err)
	}
	return src, out
}

// TestTheAppleAppsGetEveryDrawingUnmodifiedWithItsAppearances: an image set per drawing, with its light and dark
// files byte for byte and a Contents.json that keeps the vector data, never tints it and gives the dark file to the
// dark appearance; the folder gives the namespace the apps look the drawings up with.
func TestTheAppleAppsGetEveryDrawingUnmodifiedWithItsAppearances(t *testing.T) {
	src, out := generateApple(t)
	for _, d := range src.Drawings {
		dir := AppleDir + "/" + d.Name() + ".imageset/"
		for _, appearance := range Appearances {
			source, err := os.ReadFile(d.Files[appearance])
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out.Files[dir+d.Files[appearance]], source) {
				t.Errorf("%s: %s is not the source file byte for byte", dir, d.Files[appearance])
			}
		}
		contents := string(out.Files[dir+"Contents.json"])
		for _, want := range []string{`"preserves-vector-representation" : true`, `"template-rendering-intent" : "original"`} {
			if !strings.Contains(contents, want) {
				t.Errorf("%s: Contents.json lacks %s", dir, want)
			}
		}
		// The light file has no appearance; the dark one, after it, the dark luminosity.
		light := strings.Index(contents, `"filename" : "`+d.Files["light"]+`"`)
		dark := strings.Index(contents, `"filename" : "`+d.Files["dark"]+`"`)
		luminosity := strings.Index(contents, `"value" : "dark"`)
		if light < 0 || dark < 0 || !(light < luminosity && luminosity < dark) {
			t.Errorf("%s: Contents.json does not give %s to the dark appearance and %s to the rest:\n%s", dir,
				d.Files["dark"], d.Files["light"], contents)
		}
		if got, want := AppleImage(d), "Home/"+d.Name(); got != want {
			t.Errorf("image %q, want %q", got, want)
		}
	}
	if !strings.Contains(string(out.Files[AppleDir+"/Contents.json"]), `"provides-namespace" : true`) {
		t.Error("the folder gives no namespace: the apps look the drawings up as Home/<way>[-compact]")
	}
	if got, want := len(out.Files), 1+len(src.Drawings)*3; got != want {
		t.Errorf("%d files, want %d", got, want)
	}
}

// TestCheckNamesWhatIsMissingStaleOrExtra: written, the output checks clean; then a missing file, a stale one and
// an extra one are each named, and Write puts the folder right again, the extra image set gone.
func TestCheckNamesWhatIsMissingStaleOrExtra(t *testing.T) {
	_, out := generateApple(t)
	root := t.TempDir()
	if err := Write(root, out); err != nil {
		t.Fatal(err)
	}
	if problems, err := Check(root, out); err != nil || len(problems) > 0 {
		t.Fatalf("freshly written: %v %v", problems, err)
	}
	missing := AppleDir + "/voice.imageset/voice-dark.svg"
	stale := AppleDir + "/phone-compact.imageset/Contents.json"
	extra := AppleDir + "/chat.imageset/chat-light.svg"
	full := func(file string) string { return filepath.Join(root, filepath.FromSlash(file)) }
	if err := os.Remove(full(missing)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full(stale), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(full(extra)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full(extra), []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	problems, err := Check(root, out)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, p := range problems {
		said = append(said, p.String())
	}
	// Sorted by path, the extra ones last.
	want := []string{stale + " is stale", missing + " is missing", extra + " is extra"}
	if strings.Join(said, "\n") != strings.Join(want, "\n") {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(said, "\n"), strings.Join(want, "\n"))
	}
	if err := Write(root, out); err != nil {
		t.Fatal(err)
	}
	if problems, err := Check(root, out); err != nil || len(problems) > 0 {
		t.Fatalf("written again: %v %v", problems, err)
	}
	if _, err := os.Stat(filepath.Dir(full(extra))); !os.IsNotExist(err) {
		t.Errorf("the extra image set is still there: %v", err)
	}
}
