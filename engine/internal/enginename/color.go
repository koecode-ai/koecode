// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package enginename

import (
	"errors"
	"slices"
	"strings"
)

// Palette is the colours an engine may have (EngineColor in the schema), in
// the order the engine's own colour is taken from.
var Palette = []string{"blue", "purple", "teal", "orange", "pink", "indigo", "mint", "brown"}

// ErrInvalidColor is a colour outside Palette.
var ErrInvalidColor = errors.New("the engine's colour must be one of the palette's")

// ValidColor reports whether color is one of Palette.
func ValidColor(color string) bool { return slices.Contains(Palette, color) }

// OwnColor is the colour of an engine nobody chose one for: the palette's
// at the first byte of its id (a UUID) modulo the palette's length, so
// every client gets the same one. An id without two leading hex digits
// gets the palette's first.
func OwnColor(engineID string) string {
	id := strings.TrimSpace(engineID)
	if len(id) < 2 {
		return Palette[0]
	}
	var b int
	for _, c := range id[:2] {
		var v int
		switch {
		case c >= '0' && c <= '9':
			v = int(c - '0')
		case c >= 'a' && c <= 'f':
			v = int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			v = int(c-'A') + 10
		default:
			return Palette[0]
		}
		b = b*16 + v
	}
	return Palette[b%len(Palette)]
}

// Color is the colour chosen, "" when none was (the engine's own applies,
// OwnColor).
func (n *Names) Color() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.color
}

// SetColor chooses the engine's colour: "" goes back to the engine's own,
// another value must be one of Palette. It is saved before it applies.
// changed reports whether the colour chosen is another one now.
func (n *Names) SetColor(color string) (changed bool, err error) {
	if color != "" && !ValidColor(color) {
		return false, ErrInvalidColor
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if color == n.color {
		return false, nil
	}
	if n.file != nil {
		if err := n.file.Update(func(s *saved) error { s.Color = color; return nil }); err != nil {
			return false, err
		}
	}
	n.color = color
	return true, nil
}
