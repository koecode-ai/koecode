// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package gofiles walks and parses the Go files of the engine's module:
// for koegen's rule «every code is used» and for the tests that check the
// module's dependency rules (internal/testutil/gosrc).
package gofiles

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// File is one parsed Go file of the module.
type File struct {
	// Rel is the path from the module root, with slashes.
	Rel string
	// Pkg is the import path of the file's directory.
	Pkg string
	// Test tells a _test.go file.
	Test bool
	// AST is the parsed file; Fset positions it.
	AST  *ast.File
	Fset *token.FileSet
}

// Options narrow a Walk.
type Options struct {
	// SkipDir tells a directory (by its path from the root, with slashes)
	// to leave out; nil leaves none out besides the ones Walk always does.
	SkipDir func(rel string) bool
	// Want tells, from its path and its source, whether to parse a file;
	// nil parses every one.
	Want func(rel string, src []byte) bool
}

// Walk parses the Go files under root, the root of the module named
// module, and calls fn with each, in lexical order. It leaves out the
// folders the go tool ignores (testdata, vendor, names starting with . or
// _) and the modules nested in it. The walk goes through an os.Root, so a
// symlink cannot lead it out of root. It returns how many files it parsed.
func Walk(root, module string, opts Options, fn func(File)) (int, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	fset := token.NewFileSet()
	n := 0
	err = fs.WalkDir(r.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if rel == "." {
				return nil
			}
			if name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
				(opts.SkipDir != nil && opts.SkipDir(rel)) {
				return fs.SkipDir
			}
			if _, err := r.Stat(path.Join(rel, "go.mod")); err == nil {
				return fs.SkipDir // another module
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		src, err := r.ReadFile(rel)
		if err != nil {
			return err
		}
		if opts.Want != nil && !opts.Want(rel, src) {
			return nil
		}
		f, err := parser.ParseFile(fset, filepath.Join(root, filepath.FromSlash(rel)), src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		n++
		pkg := module
		if dir := path.Dir(rel); dir != "." {
			pkg += "/" + dir
		}
		fn(File{Rel: rel, Pkg: pkg, Test: strings.HasSuffix(name, "_test.go"), AST: f, Fset: fset})
		return nil
	})
	return n, err
}
