// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package enginename keeps the engine's display name and colour: the default
// name (`serve --name`, else the machine's name) and the one a client set
// with engine.rename, and the colour a client chose with engine.set_color.
// Both are saved in the engine's configuration folder and last across
// restarts.
package enginename

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"koecode.ai/engine/internal/jsonfile"
)

// FileName is the file in the configuration folder that keeps the name and
// the colour a client set.
const FileName = "engine-name.json"

// MaxRunes is the longest name, in characters, once trimmed.
const MaxRunes = 64

// ErrInvalid is a name that, trimmed, is longer than MaxRunes or has a
// control character (an empty one is the default name, not an error).
var ErrInvalid = errors.New("the engine's name must have 1 to 64 characters and no control characters")

// saved is the file's content.
type saved struct {
	// Name is the name a client set; "" when there is none.
	Name string `json:"name,omitempty"`
	// Color is the colour a client chose (a Palette value); "" when there
	// is none.
	Color string `json:"color,omitempty"`
}

// Names is the engine's display name now. It is safe for concurrent use.
type Names struct {
	def  string
	file *jsonfile.File[saved] // nil: kept in memory only

	mu    sync.Mutex
	name  string // the name set, "" when it is the default
	color string // the colour chosen, "" when none was
}

// Open loads the name saved in configDir. def is the default name. A saved
// name that is not valid (edited by hand) is ignored. recovered is the path
// an unreadable file was moved to, "" when none was.
func Open(configDir, def string) (n *Names, recovered string, err error) {
	f, recovered, err := jsonfile.Open[saved](filepath.Join(configDir, FileName), jsonfile.Options[saved]{})
	if err != nil {
		return nil, "", err
	}
	n = &Names{def: def, file: f}
	snap := f.Snapshot()
	if name, err := Clean(snap.Name); err == nil {
		n.name = name
	}
	if ValidColor(snap.Color) {
		n.color = snap.Color
	}
	return n, recovered, nil
}

// InMemory is a Names that saves nothing: its renames last while it lives.
func InMemory(def string) *Names { return &Names{def: def} }

// Name is the engine's name now: the one set, else the default.
func (n *Names) Name() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.name != "" {
		return n.name
	}
	return n.def
}

// Set changes the name: trimmed, "" goes back to the default. It is saved
// before it applies. changed reports whether the name in force is another
// one now.
func (n *Names) Set(name string) (changed bool, err error) {
	name, err = Clean(name)
	if err != nil {
		return false, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if name == n.def {
		// The default name is not fixed in place: a later default (another
		// --name, another host name) still applies.
		name = ""
	}
	before := n.name
	if before == "" {
		before = n.def
	}
	if n.file != nil {
		if err := n.file.Update(func(s *saved) error { s.Name = name; return nil }); err != nil {
			return false, err
		}
	}
	n.name = name
	after := name
	if after == "" {
		after = n.def
	}
	return after != before, nil
}

// zeroWidthJoiner joins the parts of an emoji such as a family's.
const zeroWidthJoiner = '\u200D'

// Clean trims name and checks it: "" stays "" (the default name); a name
// longer than MaxRunes, not UTF-8, with a character that is not visible
// (control, format, bidi, line or paragraph separator, private use) other
// than a space or an emoji's zero-width joiner, or without any visible
// letter, digit, punctuation or symbol is ErrInvalid.
func Clean(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > MaxRunes {
		return "", ErrInvalid
	}
	visible := false
	for _, r := range name {
		switch {
		case r == zeroWidthJoiner:
		case !unicode.IsGraphic(r):
			return "", ErrInvalid
		case unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S):
			visible = true
		}
	}
	if !visible {
		return "", ErrInvalid
	}
	return name, nil
}
