// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package workspace

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// skipped are the folders a listing (files.list) and the watcher leave out,
// by name at any depth.
var skipped = map[string]bool{
	".git":             true,
	".svn":             true,
	".hg":              true,
	"node_modules":     true,
	"bower_components": true,
	".build":           true,
	"build":            true,
	"DerivedData":      true,
	"Pods":             true,
	"Carthage":         true,
	".next":            true,
	".nuxt":            true,
	"dist":             true,
	"out":              true,
	"target":           true,
	"venv":             true,
	".venv":            true,
	"__pycache__":      true,
	".tox":             true,
	".cache":           true,
	".turbo":           true,
	".parcel-cache":    true,
	".pnpm-store":      true,
	".yarn":            true,
	".idea":            true,
	".vscode":          true,
	".claude":          true,
}

// SkippedDirectory reports whether a folder called name is left out of
// listings and of the watcher (the case counts).
func SkippedDirectory(name string) bool { return skipped[name] }

// CompareNatural orders names as a person reads them: runs of digits compare
// as numbers (file2 < file10) and the rest without case (a < B). Names that
// compare equal that way (a, A; 7, 07) are ordered by their bytes, so the
// order is total. It returns -1, 0 or +1.
func CompareNatural(a, b string) int {
	if c := compareFolded(a, b); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// compareFolded is the natural order without the final tie-break.
func compareFolded(a, b string) int {
	for a != "" && b != "" {
		if isDigit(a[0]) && isDigit(b[0]) {
			da, ra := digits(a)
			db, rb := digits(b)
			if c := compareNumbers(da, db); c != 0 {
				return c
			}
			a, b = ra, rb
			continue
		}
		x, nx := utf8.DecodeRuneInString(a)
		y, ny := utf8.DecodeRuneInString(b)
		if x != y {
			fx, fy := unicode.ToLower(x), unicode.ToLower(y)
			if fx != fy {
				if fx < fy {
					return -1
				}
				return 1
			}
		}
		a, b = a[nx:], b[ny:]
	}
	switch {
	case a == "" && b == "":
		return 0
	case a == "":
		return -1
	default:
		return 1
	}
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// digits splits s, which starts with a digit, into its leading run of
// digits and the rest.
func digits(s string) (run, rest string) {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return s[:i], s[i:]
}

// compareNumbers compares two runs of digits as numbers, of any length.
func compareNumbers(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}
