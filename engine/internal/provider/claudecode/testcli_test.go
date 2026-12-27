// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// Every provider these tests build names its CLI (Options.Executable, as
// runnableCLI gives one). Open checks the CLI and its version, so a test
// that leaves it out runs on the Claude Code installed on the machine: it
// passes on a Mac that has a recent one and fails where there is none, as
// in the Linux CI, or where it is too old.
func TestTestsNameTheirCLI(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("the package's tests: %v %v", files, err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if fn, ok := call.Fun.(*ast.Ident); !ok || fn.Name != "New" || len(call.Args) != 1 {
				return true
			}
			lit, ok := call.Args[0].(*ast.CompositeLit)
			if !ok {
				t.Errorf("%s: New's options are not a literal, so they cannot be seen to name the CLI", fset.Position(call.Pos()))
				return true
			}
			if typ, ok := lit.Type.(*ast.Ident); !ok || typ.Name != "Options" {
				return true
			}
			for _, e := range lit.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "Executable" {
						return true
					}
				}
			}
			t.Errorf("%s: New(Options{…}) without Executable runs on the machine's Claude Code", fset.Position(call.Pos()))
			return true
		})
	}
}
