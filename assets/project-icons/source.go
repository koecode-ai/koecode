// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package projecticons is the one source of the icons a project may choose (README.md): their order, the SF Symbol a
// project stores for each and their names in every language of the apps. The engine reads it from here, the Mac
// generates its `ProjectIcon` and their names from it, and the desktop imports icons.json where it is.
package projecticons

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

//go:embed icons.json
var embedded []byte

// Languages are the languages of the apps, the ones every icon is named in.
var Languages = []string{"en", "es"}

// Icon is one icon of the list.
type Icon struct {
	// Name is the icon's name for code: the Mac's `ProjectIcon` case and what an agent passes to `update_project`.
	Name string `json:"name"`
	// Symbol is the SF Symbol a project stores as its icon; every app draws it.
	Symbol string `json:"symbol"`
	// EN and ES name the icon for people (the pickers' accessible names).
	EN string `json:"en"`
	ES string `json:"es"`
}

// Text is the icon's name for people in lang, one of Languages.
func (i Icon) Text(lang string) string {
	switch lang {
	case "en":
		return i.EN
	case "es":
		return i.ES
	}
	return ""
}

var (
	namePattern   = regexp.MustCompile(`^[a-z][a-z0-9]*$`)
	symbolPattern = regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9]+)*$`)
)

// reservedNames are the names a Swift enum case cannot take without backticks, `default` among them (the Mac's
// `ProjectIcon.default` is the first icon).
var reservedNames = map[string]bool{}

func init() {
	for _, word := range strings.Fields(`as associatedtype break case catch class continue default defer deinit do else
		enum extension fallthrough false fileprivate for func guard if import in init inout internal is let nil open
		operator private protocol public repeat rethrows return self static struct subscript super switch throw throws
		true try typealias var where while`) {
		reservedNames[word] = true
	}
}

// Parse reads and checks icons.json: a list of at least one icon, in the order the pickers show them, the first one
// the default; each with a name for code (lower-case letters and digits, starting with a letter, not a Swift keyword)
// and an SF Symbol name, both unique, and a name in every language, not empty nor padded with spaces. Unknown fields
// are refused. The error names every problem.
func Parse(data []byte) ([]Icon, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var icons []Icon
	if err := decoder.Decode(&icons); err != nil {
		return nil, fmt.Errorf("icons.json: %w", err)
	}
	if decoder.More() {
		return nil, errors.New("icons.json: more than one JSON value")
	}
	var problems []error
	fail := func(format string, args ...any) {
		problems = append(problems, fmt.Errorf("icons.json: "+format, args...))
	}
	if len(icons) == 0 {
		fail("no icon")
	}
	names := map[string]int{}
	symbols := map[string]int{}
	for i, icon := range icons {
		where := fmt.Sprintf("icon %d (%q)", i+1, icon.Name)
		switch {
		case !namePattern.MatchString(icon.Name):
			fail("%s: the name must be lower-case letters and digits, starting with a letter", where)
		case reservedNames[icon.Name]:
			fail("%s: the name is a Swift keyword", where)
		}
		if first, ok := names[icon.Name]; ok {
			fail("%s: the name is icon %d's too", where, first)
		} else {
			names[icon.Name] = i + 1
		}
		if !symbolPattern.MatchString(icon.Symbol) {
			fail("%s: %q is not an SF Symbol name (lower-case words separated by dots)", where, icon.Symbol)
		}
		if first, ok := symbols[icon.Symbol]; ok {
			fail("%s: the symbol %q is icon %d's too", where, icon.Symbol, first)
		} else {
			symbols[icon.Symbol] = i + 1
		}
		for _, lang := range Languages {
			text := icon.Text(lang)
			if text == "" || strings.TrimSpace(text) != text || strings.ContainsAny(text, "\n\r\t") {
				fail("%s: the %s name %q must be a line of text without spaces around it", where, lang, text)
			}
		}
	}
	if len(problems) > 0 {
		return nil, errors.Join(problems...)
	}
	return icons, nil
}

// all is the embedded list, checked once: the tests check the same file, so a list that breaks a rule never builds a
// release.
var all = mustParse(embedded)

func mustParse(data []byte) []Icon {
	icons, err := Parse(data)
	if err != nil {
		panic(err)
	}
	return icons
}

// Icons returns the icons in their order, the first one the default. The caller owns the slice.
func Icons() []Icon {
	return append([]Icon(nil), all...)
}
