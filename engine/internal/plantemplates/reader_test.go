// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plantemplates_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"koecode.ai/engine/internal/plantemplates"
	"koecode.ai/engine/internal/testutil/denied"
)

// isList is the skeleton check of these tests: a list of steps, each with
// a title.
func isList(steps json.RawMessage) error {
	var list []struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(steps, &list); err != nil {
		return errors.New("`steps` must be an array")
	}
	for i, s := range list {
		if s.Title == "" {
			return fmt.Errorf("step %d has no title", i+1)
		}
	}
	return nil
}

// folder writes a template's folder under root: its files by name.
func folder(t *testing.T, root, name string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, text := range files {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// whole are the files of a template that can be served, which says where
// it is from in its texts.
func whole(from string) map[string]string {
	return map[string]string{
		plantemplates.HeadFile:  `{"when": "When ` + from + ` fits.", "steps": [{"title": "Step of ` + from + `"}]}`,
		plantemplates.GuideFile: "The guide of " + from + ".\n",
	}
}

// byName is the template called name of list.
func byName(t *testing.T, list []plantemplates.Template, name string) plantemplates.Template {
	t.Helper()
	for _, tpl := range list {
		if tpl.Name == name {
			return tpl
		}
	}
	t.Fatalf("no template %q in %v", name, names(list))
	return plantemplates.Template{}
}

func names(list []plantemplates.Template) []string {
	out := make([]string, len(list))
	for i, tpl := range list {
		out[i] = tpl.Name
	}
	return out
}

// The three places at once, read by the one reader: a name is the template
// of the most own place that has it, each says where it is from and which
// more general places it stands for, and a template with documents is
// served with them.
func TestReadTakesTheMostOwnOfThreePlaces(t *testing.T) {
	project, engine := t.TempDir(), t.TempDir()
	folder(t, project, "shared", whole("the project"))
	folder(t, project, "only-project", whole("the project"))
	folder(t, engine, "shared", whole("the engine"))
	folder(t, engine, "engine-and-built-in", whole("the engine"))
	withDoc := whole("the engine")
	withDoc["outline.md"] = "# Outline\n"
	folder(t, engine, "only-engine", withDoc)
	builtIn := fstest.MapFS{}
	for _, name := range []string{"shared", "engine-and-built-in", "only-built-in"} {
		for file, text := range whole("the binary") {
			builtIn[name+"/"+file] = &fstest.MapFile{Data: []byte(text)}
		}
	}

	list, notes := plantemplates.Read(isList,
		plantemplates.Dir(plantemplates.Project, project),
		plantemplates.Dir(plantemplates.Engine, engine),
		plantemplates.Source{Origin: plantemplates.BuiltInOrigin, FS: builtIn})
	if len(notes) != 0 {
		t.Errorf("notes: %v", notes)
	}
	if got, want := names(list), []string{"engine-and-built-in", "only-built-in", "only-engine", "only-project", "shared"}; !slices.Equal(got, want) {
		t.Fatalf("templates %v, want %v", got, want)
	}
	for name, want := range map[string]struct {
		origin plantemplates.Origin
		also   []plantemplates.Origin
		from   string
	}{
		"shared":              {plantemplates.Project, []plantemplates.Origin{plantemplates.Engine, plantemplates.BuiltInOrigin}, "the project"},
		"only-project":        {plantemplates.Project, nil, "the project"},
		"engine-and-built-in": {plantemplates.Engine, []plantemplates.Origin{plantemplates.BuiltInOrigin}, "the engine"},
		"only-engine":         {plantemplates.Engine, nil, "the engine"},
		"only-built-in":       {plantemplates.BuiltInOrigin, nil, "the binary"},
	} {
		tpl := byName(t, list, name)
		if tpl.Problem != "" {
			t.Errorf("%s: %s", name, tpl.Problem)
		}
		if tpl.Origin != want.origin || !slices.Equal(tpl.AlsoIn, want.also) {
			t.Errorf("%s: from %s, also in %v; want %s and %v", name, tpl.Origin, tpl.AlsoIn, want.origin, want.also)
		}
		if tpl.When != "When "+want.from+" fits." || tpl.Guide != "The guide of "+want.from+".\n" ||
			string(tpl.Steps) != `[{"title": "Step of `+want.from+`"}]` {
			t.Errorf("%s is not the one of %s: %q, %q, %s", name, want.from, tpl.When, tpl.Guide, tpl.Steps)
		}
	}
	if docs := byName(t, list, "only-engine").Documents; len(docs) != 1 || docs[0] != (plantemplates.Document{Name: "outline.md", Text: "# Outline\n"}) {
		t.Errorf("documents of only-engine: %+v", docs)
	}
	if docs := byName(t, list, "shared").Documents; len(docs) != 0 {
		t.Errorf("documents of shared: %+v", docs)
	}
}

// A template that cannot be read, is too big or whose skeleton is not
// steps is in the list with why, served with nothing, and the others of
// its place are read as they are. The most own place that has a name is
// the one that says what it is, also when it cannot be served.
func TestReadListsWhatCannotBeServedWithWhy(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "good", whole("here"))
	folder(t, root, "no-head", map[string]string{plantemplates.GuideFile: "A guide."})
	folder(t, root, "no-guide", map[string]string{plantemplates.HeadFile: whole("here")[plantemplates.HeadFile]})
	folder(t, root, "not-json", map[string]string{plantemplates.HeadFile: `{"when": "Always.", "steps": [`, plantemplates.GuideFile: "A guide."})
	folder(t, root, "no-when", map[string]string{plantemplates.HeadFile: `{"steps": [{"title": "A"}]}`, plantemplates.GuideFile: "A guide."})
	folder(t, root, "long-when", map[string]string{
		plantemplates.HeadFile: `{"when": "` + strings.Repeat("w", 501) + `", "steps": [{"title": "A"}]}`, plantemplates.GuideFile: "A guide."})
	folder(t, root, "no-steps", map[string]string{plantemplates.HeadFile: `{"when": "Always."}`, plantemplates.GuideFile: "A guide."})
	folder(t, root, "bad-steps", map[string]string{plantemplates.HeadFile: `{"when": "Always.", "steps": [{"brief": "no title"}]}`, plantemplates.GuideFile: "A guide."})
	big := whole("here")
	big["big.md"] = strings.Repeat("x", plantemplates.MaxTemplateBytes)
	folder(t, root, "too-big", big)
	binary := whole("here")
	binary["image.png"] = "\xff\xfe\x00"
	folder(t, root, "not-text", binary)
	folder(t, root, "Not A Name", whole("here"))
	folder(t, root, "good-too", whole("here"))
	// The same name in a more general place: the broken one still stands
	// for it.
	general := fstest.MapFS{}
	for file, text := range whole("the binary") {
		general["no-guide/"+file] = &fstest.MapFile{Data: []byte(text)}
	}

	list, _ := plantemplates.Read(isList, plantemplates.Dir(plantemplates.Project, root),
		plantemplates.Source{Origin: plantemplates.BuiltInOrigin, FS: general})
	for name, why := range map[string]string{
		"no-head":    "it has no template.json",
		"no-guide":   "it has no GUIDE.md",
		"not-json":   "template.json is not {\"when\"",
		"no-when":    "`when` of template.json must say when to use it",
		"long-when":  "in up to 500 characters",
		"no-steps":   "template.json has no `steps`",
		"bad-steps":  "are not steps as create_plan takes them: step 1 has no title",
		"too-big":    "its files take more than 256 KiB together",
		"not-text":   "image.png is not text",
		"Not A Name": "its folder is not named as a template is",
	} {
		tpl := byName(t, list, name)
		if !strings.Contains(tpl.Problem, why) {
			t.Errorf("%s: problem %q, want %q", name, tpl.Problem, why)
		}
		if tpl.When != "" || tpl.Guide != "" || tpl.Steps != nil || tpl.Documents != nil {
			t.Errorf("%s cannot be served and has something of it: %+v", name, tpl)
		}
		if tpl.Origin != plantemplates.Project {
			t.Errorf("%s is from %s", name, tpl.Origin)
		}
	}
	if tpl := byName(t, list, "no-guide"); !slices.Equal(tpl.AlsoIn, []plantemplates.Origin{plantemplates.BuiltInOrigin}) {
		t.Errorf("no-guide stands for %v", tpl.AlsoIn)
	}
	for _, name := range []string{"good", "good-too"} {
		if tpl := byName(t, list, name); tpl.Problem != "" || tpl.Guide == "" || tpl.Steps == nil {
			t.Errorf("%s was not read whole beside the broken ones: %+v", name, tpl)
		}
	}
	if len(list) != 12 {
		t.Errorf("%d templates: %v", len(list), names(list))
	}
}

// A file that cannot be opened leaves its template with why, and the rest
// as they are.
func TestReadListsATemplateWithAFileItCannotOpen(t *testing.T) {
	root := t.TempDir()
	folder(t, root, "locked", whole("here"))
	folder(t, root, "open", whole("here"))
	denied.Reads(t, filepath.Join(root, "locked", plantemplates.GuideFile))
	list, _ := plantemplates.Read(isList, plantemplates.Dir(plantemplates.Engine, root))
	if tpl := byName(t, list, "locked"); !strings.Contains(tpl.Problem, "GUIDE.md cannot be read") || tpl.Steps != nil {
		t.Errorf("locked: %+v", tpl)
	}
	if tpl := byName(t, list, "open"); tpl.Problem != "" {
		t.Errorf("open: %s", tpl.Problem)
	}
}

// Only the regular files of a template's folder are read, and only the
// folders of a place are templates: a link, a folder inside a template, a
// hidden file and a file beside the templates are not read, whatever they
// hold.
func TestReadReadsOnlyRegularFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege there")
	}
	root, outside := t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("not a template's"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder(t, root, "plain", whole("here"))
	folder(t, root, "plain/nested", map[string]string{"inside.md": "nested"})
	folder(t, root, ".hidden", whole("here"))
	if err := os.WriteFile(filepath.Join(root, "plain", ".DS_Store"), []byte("\x00\x01"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("beside the templates"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(root, "plain", "linked.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked-folder")); err != nil {
		t.Fatal(err)
	}
	list, notes := plantemplates.Read(isList, plantemplates.Dir(plantemplates.Project, root))
	if len(list) != 1 || len(notes) != 0 {
		t.Fatalf("templates %v, notes %v", names(list), notes)
	}
	if tpl := list[0]; tpl.Name != "plain" || tpl.Problem != "" || len(tpl.Documents) != 0 {
		t.Errorf("plain: %+v", tpl)
	}
}

// A place is read up to its limit of templates, and says so; a folder that
// does not exist, and no folder at all, hold none.
func TestReadStopsAtTheLimitOfAPlace(t *testing.T) {
	root := t.TempDir()
	for i := range plantemplates.MaxTemplates + 3 {
		folder(t, root, fmt.Sprintf("t-%03d", i), whole("here"))
	}
	list, notes := plantemplates.Read(isList,
		plantemplates.Dir(plantemplates.Project, filepath.Join(root, "missing")),
		plantemplates.Dir(plantemplates.Project, ""),
		plantemplates.Dir(plantemplates.Engine, root))
	if len(list) != plantemplates.MaxTemplates || list[0].Name != "t-000" || list[len(list)-1].Name != fmt.Sprintf("t-%03d", plantemplates.MaxTemplates-1) {
		t.Errorf("%d templates, from %s to %s", len(list), list[0].Name, list[len(list)-1].Name)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "the engine folder of templates has 53 folders and only its first 50 were read") {
		t.Errorf("notes: %v", notes)
	}
}
