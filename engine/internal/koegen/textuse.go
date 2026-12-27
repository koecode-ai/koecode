// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/gofiles"
)

// The rule «every code is used» of texts.yaml: a code is in the catalog
// because the engine sends it, so the Go constructor of each code must be
// referenced by engine code. Engine code is every Go file of the module at
// root except the _test.go files and the generated package itself
// (textsGoDir), and except the folders the go tool ignores (testdata,
// vendor, names starting with . or _) and other modules nested in it.
//
// It needs the engine's sources, which Load does not have, so it runs on its
// own: in koegen -check (Run) and in the schema tests (../protocol/schema/koewire). Generating
// does not run it: the constructor of a new code does not exist until koegen
// writes it.

// ErrNoEngineModule is CheckTextUse's error when root is not the module
// root of the engine whose Go types koegen generates (a copy of the schema
// alone, as some tests make): there is no engine code to check.
var ErrNoEngineModule = errors.New("not the engine's module root")

// CheckTextUse fails, naming every unused code and its constructor, when
// some code of m.Texts has a Go constructor that no engine code under root
// references. root is the module root (where go.mod is).
func CheckTextUse(root string, m *Model) error {
	if len(m.Texts) == 0 {
		return nil
	}
	module, err := modulePath(root)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(goImport, module+"/") {
		return fmt.Errorf("%s: module %s does not hold %s: %w", root, module, goImport, ErrNoEngineModule)
	}
	funcs, err := textCodeNames(m, "Go", goName, nil)
	if err != nil {
		return err
	}
	used, err := textConstructorUses(root, module, module+"/"+textsGoDir, textsGoDir)
	if err != nil {
		return err
	}
	var unused []string
	for i, e := range m.Texts {
		if !used[funcs[i]] {
			unused = append(unused, fmt.Sprintf("%s (%s.%s)", e.Code, textsPackage(), funcs[i]))
		}
	}
	if len(unused) > 0 {
		return fmt.Errorf("%s: codes the engine does not use (no engine code outside %s and the _test.go files calls their constructor; use them or remove them):\n  %s",
			textsFile, textsGoDir, strings.Join(unused, "\n  "))
	}
	return nil
}

// textsPackage is the name of the generated texts package.
func textsPackage() string {
	return textsGoDir[strings.LastIndex(textsGoDir, "/")+1:]
}

// modulePath is the module path go.mod declares in root; ErrNoEngineModule
// when root has no go.mod.
func modulePath(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if os.IsNotExist(err) {
		return "", fmt.Errorf("%s has no go.mod: %w", root, ErrNoEngineModule)
	}
	if err != nil {
		return "", err
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "module" {
			return strings.Trim(f[1], `"`), nil
		}
	}
	return "", fmt.Errorf("%s: go.mod declares no module", root)
}

// textConstructorUses walks the engine code under root (module) and returns
// the names it references from the package importPath (dir, slash-separated
// and relative to root, is that package, skipped).
func textConstructorUses(root, module, importPath, dir string) (map[string]bool, error) {
	used := map[string]bool{}
	quoted := []byte(strconv.Quote(importPath))
	_, err := gofiles.Walk(root, module, gofiles.Options{
		SkipDir: func(rel string) bool { return rel == dir },
		Want: func(rel string, src []byte) bool {
			return !strings.HasSuffix(rel, "_test.go") && bytes.Contains(src, quoted)
		},
	}, func(f gofiles.File) { fileUses(f.AST, importPath, used) })
	return used, err
}

// fileUses adds to used the names f references from the package
// importPath: pkg.Name through its import name, or bare names when it is
// dot-imported.
func fileUses(f *ast.File, importPath string, used map[string]bool) {
	local := ""
	for _, imp := range f.Imports {
		if p, err := strconv.Unquote(imp.Path.Value); err != nil || p != importPath {
			continue
		}
		local = importPath[strings.LastIndex(importPath, "/")+1:]
		if imp.Name != nil {
			local = imp.Name.Name
		}
	}
	switch local {
	case "", "_":
		return
	case ".":
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				used[id.Name] = true
			}
			return true
		})
		return
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == local {
				used[sel.Sel.Name] = true
			}
		}
		return true
	})
}
