// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package plantemplates reads the templates of the plans made of steps. A template is data: a name, when to
// use it, a guide for whoever plans and a skeleton of steps in the form
// create_plan and add_steps take them. The engine reads and serves them,
// and interprets nothing of them: no conditions, no variables, no code.
// Whoever plans copies the skeleton and adapts it.
//
// A template is a folder, named as the template is:
//
//	<name>/template.json   {"when": "...", "steps": [...]}: when to use it,
//	                       and the skeleton, the `steps` of create_plan
//	<name>/GUIDE.md        the guide
//	<name>/<any other>     a document that goes with it, served as it is
//
// Three places hold them and one reader reads the three (Read), the most
// own first: the project's, in its repository; the engine's, in its data,
// which are the user's and Koe's; and the ones built into the binary
// (BuiltIn). A name is the template of the most own place that has it.
//
// It is no area of the domain: the plans and the tools both read it, and
// it imports nothing of the engine.
package plantemplates

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// HeadFile says when a template is used and holds its skeleton.
	HeadFile = "template.json"
	// GuideFile is a template's guide.
	GuideFile = "GUIDE.md"
	// ProjectDir is the folder of a project's templates, in its root.
	ProjectDir = ".koecode/plan-templates"
	// DirName is the folder of the engine's templates, in its data.
	DirName = "plan-templates"

	// MaxTemplates is how many templates one place is read: the rest of
	// its folders are counted and not read.
	MaxTemplates = 50
	// MaxTemplateBytes is the most the files of one template take
	// together: a template is read whole, and no answer that serves it,
	// or one of its documents, is larger than that.
	MaxTemplateBytes = 256 << 10
	// maxWhen is the most characters of when a template is used, which
	// the list of them all carries.
	maxWhen = 500
)

// Origin is the place a template is read from.
type Origin string

const (
	// Project: the project's folder of templates, in its repository.
	Project Origin = "project"
	// Engine: the engine's folder of templates, in its data.
	Engine Origin = "engine"
	// BuiltInOrigin: the templates built into the binary.
	BuiltInOrigin Origin = "built_in"
)

// Source is one place templates are read from. A nil FS holds none.
type Source struct {
	Origin Origin
	FS     fs.FS
}

// Dir is the folder dir of the disk as the source of that origin; "" is
// none. A folder that does not exist holds no template.
func Dir(origin Origin, dir string) Source {
	if dir == "" {
		return Source{Origin: origin}
	}
	return Source{Origin: origin, FS: os.DirFS(dir)}
}

// Document is a file that goes with a template.
type Document struct {
	Name string
	Text string
}

// Template is one template, read whole or not at all.
type Template struct {
	Name   string
	Origin Origin
	// AlsoIn are the more general places that have a template of this
	// name, which this one stands for.
	AlsoIn []Origin
	// Problem is why it cannot be served, "" when it can: then it has
	// nothing but its name and where it is.
	Problem string
	// When says when to use it, in a sentence or two.
	When string
	// Guide is its guide, for whoever plans.
	Guide string
	// Steps is its skeleton as it was written: the `steps` of create_plan.
	Steps json.RawMessage
	// Documents are the other files of its folder, by name.
	Documents []Document
}

// validName is what a template's folder is called: what `template` says in
// the steps made from it, and a name of a folder on any disk.
var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Read reads the templates of sources, given the most own first, by name.
// A name is the template of the first source that has it, also when that
// one cannot be served: the place that has it is the one that says what it
// is. One that cannot be read, is too big or whose skeleton check refuses
// is in the list with why (Template.Problem) and takes nothing from the
// others. check says whether a skeleton has the form steps are created in.
// notes say what was not read of a whole place.
func Read(check func(steps json.RawMessage) error, sources ...Source) (list []Template, notes []string) {
	at := map[string]int{}
	for _, src := range sources {
		if src.FS == nil {
			continue
		}
		entries, err := fs.ReadDir(src.FS, ".")
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			notes = append(notes, fmt.Sprintf("the %s folder of templates could not be read: %v", src.Origin, err))
			continue
		}
		read := 0
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if read++; read > MaxTemplates {
				continue
			}
			if i, ok := at[e.Name()]; ok {
				list[i].AlsoIn = append(list[i].AlsoIn, src.Origin)
				continue
			}
			t := Template{Name: e.Name(), Origin: src.Origin}
			if err := t.read(src.FS, check); err != nil {
				t = Template{Name: t.Name, Origin: t.Origin, Problem: err.Error()}
			}
			at[t.Name] = len(list)
			list = append(list, t)
		}
		if read > MaxTemplates {
			notes = append(notes, fmt.Sprintf("the %s folder of templates has %d folders and only its first %d were read",
				src.Origin, read, MaxTemplates))
		}
	}
	slices.SortStableFunc(list, func(a, b Template) int { return strings.Compare(a.Name, b.Name) })
	return list, notes
}

// read fills t from its folder in fsys: only its regular files, all of
// them text, within MaxTemplateBytes together.
func (t *Template) read(fsys fs.FS, check func(json.RawMessage) error) error {
	if !validName.MatchString(t.Name) {
		return errors.New("its folder is not named as a template is: lowercase letters, digits and hyphens, up to 64")
	}
	entries, err := fs.ReadDir(fsys, t.Name)
	if err != nil {
		return fmt.Errorf("its folder cannot be read: %w", err)
	}
	var head []byte
	left := MaxTemplateBytes
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		text, err := readWithin(fsys, path.Join(t.Name, e.Name()), left)
		if err != nil {
			return err
		}
		left -= len(text)
		if !utf8.Valid(text) {
			return fmt.Errorf("%s is not text", e.Name())
		}
		switch e.Name() {
		case HeadFile:
			head = text
		case GuideFile:
			t.Guide = string(text)
		default:
			t.Documents = append(t.Documents, Document{Name: e.Name(), Text: string(text)})
		}
	}
	var h struct {
		When  string          `json:"when"`
		Steps json.RawMessage `json:"steps"`
	}
	switch err := json.Unmarshal(head, &h); {
	case head == nil:
		return errors.New("it has no " + HeadFile)
	case err != nil:
		return fmt.Errorf(HeadFile+` is not {"when": "...", "steps": [...]}: %w`, err)
	case strings.TrimSpace(t.Guide) == "":
		return errors.New("it has no " + GuideFile + ", its guide")
	}
	if t.When = strings.TrimSpace(h.When); t.When == "" || utf8.RuneCountInString(t.When) > maxWhen {
		return fmt.Errorf("`when` of %s must say when to use it, in up to %d characters", HeadFile, maxWhen)
	}
	if len(h.Steps) == 0 {
		return errors.New(HeadFile + " has no `steps`, its skeleton")
	}
	if err := check(h.Steps); err != nil {
		return fmt.Errorf("`steps` of %s are not steps as create_plan takes them: %w", HeadFile, err)
	}
	t.Steps = h.Steps
	return nil
}

// readWithin reads the file name of fsys, which may take up to left bytes.
func readWithin(fsys fs.FS, name string, left int) ([]byte, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read: %w", path.Base(name), err)
	}
	defer func() { _ = f.Close() }()
	text, err := io.ReadAll(io.LimitReader(f, int64(left)+1))
	if err != nil {
		return nil, fmt.Errorf("%s cannot be read: %w", path.Base(name), err)
	}
	if len(text) > left {
		return nil, fmt.Errorf("its files take more than %d KiB together, the most a template may", MaxTemplateBytes>>10)
	}
	return text, nil
}
