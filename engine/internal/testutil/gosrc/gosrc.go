// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package gosrc walks the module's Go files for the tests that check its
// dependency rules (who may import what, which literals live where), with
// internal/gofiles.
package gosrc

import (
	"strconv"
	"strings"
	"testing"

	"koecode.ai/engine/internal/gofiles"
)

// Module is the engine's module path.
const Module = "koecode.ai/engine"

// File is one parsed Go file of the module.
type File = gofiles.File

// Walk parses every Go file under root (the module root, relative to the
// calling test's directory) and calls fn with it, skipping the folders the
// go tool ignores, nested modules and the directories skip says. It fails
// the test when it finds fewer than min files, so a wrong root does not
// pass unnoticed.
func Walk(t testing.TB, root string, min int, skip func(rel string) bool, fn func(File)) {
	t.Helper()
	n, err := gofiles.Walk(root, Module, gofiles.Options{SkipDir: skip}, fn)
	if err != nil {
		t.Fatal(err)
	}
	if n < min {
		t.Fatalf("only %d files under %s: is the module root right?", n, root)
	}
}

// Imports is the file's imports.
func Imports(f File) []string {
	out := make([]string, 0, len(f.AST.Imports))
	for _, imp := range f.AST.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		out = append(out, p)
	}
	return out
}

// Under tells whether pkg is base or one of its subpackages.
func Under(pkg, base string) bool {
	return pkg == base || strings.HasPrefix(pkg, base+"/")
}
