// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package homeart

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// AppleDir is where the Apple apps take the drawings from, relative to the root of the repository: a folder of the
// shared asset catalogue (a synchronized folder of the Xcode project, so adding image sets never changes
// project.pbxproj), in every target that shows the home (the Mac, the iPhone and the iPad). Its Contents.json gives
// it a namespace: an app looks a drawing up as "Home/<way>" or "Home/<way>-compact". The generator owns the folder:
// it deletes there whatever it did not generate.
const AppleDir = "apple/Shared/Assets.xcassets/Home"

// Regenerate is the command that rewrites what the generator writes, for the messages.
const Regenerate = "go -C assets/home run ./cmd/generate"

// Platform is an app the generator writes for.
type Platform string

const (
	// Apple is the Mac, the iPhone and the iPad: one asset catalogue.
	Apple Platform = "apple"
)

// Platforms are every app the generator writes for, in the order it reports them. The desktop reads the source files
// where they are, with nothing generated.
var Platforms = []Platform{Apple}

// Generate returns what the generator writes for platform p from the validated source s, read from fsys.
func Generate(s *Source, fsys fs.FS, p Platform) (*Output, error) {
	switch p {
	case Apple:
		return GenerateApple(s, fsys)
	}
	return nil, fmt.Errorf("unknown platform %q", p)
}

// Output is what the generator writes for one platform: file contents by slash-separated path from the root of the
// repository.
type Output struct {
	Platform Platform
	Files    map[string][]byte
}

// AppleImage is the asset catalogue name of a drawing.
func AppleImage(d Drawing) string {
	return path.Base(AppleDir) + "/" + d.Name()
}

// The asset catalogue's own JSON layout (Xcode's spacing and key order), so opening the catalogue in Xcode does
// not rewrite the generated files.
const appleFolderContents = `{
  "info" : {
    "author" : "xcode",
    "version" : 1
  },
  "properties" : {
    "provides-namespace" : true
  }
}
`

// A drawing keeps its vector data, so it is drawn sharp at 1:1 on every screen, is never tinted, and switches
// with the appearance: the dark file for the dark one.
const appleImageSetContents = `{
  "images" : [
    {
      "filename" : "%s",
      "idiom" : "universal"
    },
    {
      "appearances" : [
        {
          "appearance" : "luminosity",
          "value" : "dark"
        }
      ],
      "filename" : "%s",
      "idiom" : "universal"
    }
  ],
  "info" : {
    "author" : "xcode",
    "version" : 1
  },
  "properties" : {
    "preserves-vector-representation" : true,
    "template-rendering-intent" : "original"
  }
}
`

// GenerateApple returns the Apple apps' image sets from the validated source s, whose files are read from fsys
// (the source folder): one per drawing, with its light and dark files byte for byte. The output depends only on
// the source.
func GenerateApple(s *Source, fsys fs.FS) (*Output, error) {
	o := &Output{Platform: Apple, Files: map[string][]byte{}}
	o.Files[AppleDir+"/Contents.json"] = []byte(appleFolderContents)
	for _, d := range s.Drawings {
		dir := AppleDir + "/" + d.Name() + ".imageset"
		for _, appearance := range Appearances {
			data, err := fs.ReadFile(fsys, d.Files[appearance])
			if err != nil {
				return nil, err
			}
			o.Files[dir+"/"+d.Files[appearance]] = data
		}
		o.Files[dir+"/Contents.json"] = []byte(fmt.Sprintf(appleImageSetContents, d.Files["light"], d.Files["dark"]))
	}
	return o, nil
}

// owned lists the files of the repository at root that belong to the generator for platform p, whether or not the
// current source still generates them.
func owned(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(AppleDir)), func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, err := filepath.Rel(root, full)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

// Problem is one difference between the generated files and the ones on disk.
type Problem struct {
	Path string
	Kind string // "missing", "stale" or "extra"
}

func (p Problem) String() string {
	return fmt.Sprintf("%s is %s", p.Path, p.Kind)
}

// Check compares the generated output with the files under root, and returns every file that is missing, stale
// (generated from an older source) or extra (no longer generated).
func Check(root string, o *Output) ([]Problem, error) {
	existing, err := owned(root)
	if err != nil {
		return nil, err
	}
	var problems []Problem
	for _, file := range sortedKeys(o.Files) {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			problems = append(problems, Problem{file, "missing"})
		case err != nil:
			return nil, err
		case !bytes.Equal(data, o.Files[file]):
			problems = append(problems, Problem{file, "stale"})
		}
	}
	for _, file := range existing {
		if _, ok := o.Files[file]; !ok {
			problems = append(problems, Problem{file, "extra"})
		}
	}
	return problems, nil
}

// Write makes the files under root match the output: it writes what changed and deletes what the generator owns for
// its platform but no longer generates, with the image sets left empty.
func Write(root string, o *Output) error {
	existing, err := owned(root)
	if err != nil {
		return err
	}
	for _, file := range existing {
		if _, ok := o.Files[file]; ok {
			continue
		}
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(file))); err != nil {
			return err
		}
		if dir := path.Dir(file); dir != AppleDir && strings.HasPrefix(dir, AppleDir+"/") {
			// An image set left empty goes too; one that is not empty stays (Remove fails).
			_ = os.Remove(filepath.Join(root, filepath.FromSlash(dir)))
		}
	}
	for _, file := range sortedKeys(o.Files) {
		full := filepath.Join(root, filepath.FromSlash(file))
		if old, err := os.ReadFile(full); err == nil && bytes.Equal(old, o.Files[file]) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, o.Files[file], 0o644); err != nil {
			return err
		}
	}
	return nil
}
