// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package koegen generates the protocol code and documentation from the
// published KoeWire schema (../protocol/schema/koewire): Go types and codec, a Swift package, a
// Kotlin library, a TypeScript package, the Markdown docs and the generated sections of the AsyncAPI
// document (see schemaFolder and the constants after it for where each
// goes).
//
// Its loader is the only checker of the schema conventions: the command
// (cmd/koegen) and the schema tests (internal/schematest) both call it. The one rule
// that needs the engine's sources, every code of texts.yaml used
// (CheckTextUse), runs beside it in -check and in those tests.
//
// Generation is deterministic: the same schema always gives the same bytes.
package koegen

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// output is one generator's result: the files it writes (path relative to the
// module root → content) and the globs of files it owns, so that stale
// generated files are removed (and reported by -check).
type output struct {
	files map[string][]byte
	owned []string
}

// schemaLicense is the license of the schema, its documentation and the
// generated client code (MIT), relative to the module root.
const schemaLicense = "../protocol/schema/LICENSE"

// Where the generated code and docs go, relative to the module root.
const (
	schemaFolder = "../protocol/schema/koewire"
	goDir        = "internal/wire/koewire"
	goPackage    = "koewire"
	// goImport is the import path of goDir; textsGoDir is the package of the
	// text constructors (texts.yaml), which imports it.
	goImport      = "koecode.ai/engine/internal/wire/koewire"
	textsGoDir    = "internal/wire/koewire/texts"
	swiftDir      = "../protocol/clients/swift/KoeWire/Sources/KoeWire/Generated"
	kotlinDir     = "../protocol/clients/kotlin/koewire/src/generated/kotlin/ai/koecode/koewire"
	kotlinPackage = "ai.koecode.koewire"
	// typeScriptDir is the generated folder of the TypeScript package; the
	// hand-written runtime is its parent.
	typeScriptDir = "../protocol/clients/typescript/koewire/src/generated"
	docsDir       = "../protocol/schema/koewire/docs"
	// docsTitle names the protocol in its documentation; docsRole says, in
	// one sentence, what it is.
	docsTitle = "KoeWire"
	docsRole  = "the protocol between the KoeCode engine and its clients."
)

// generators are run in order; each one adds its files.
var generators = []struct {
	name string
	fn   func(*Model) (output, error)
}{
	{"go", generateGo},
	{"swift", generateSwift},
	{"kotlin", generateKotlin},
	{"typescript", generateTypeScript},
	{"docs", generateDocs},
	{"asyncapi", generateAsyncAPI},
}

// Run is the koegen command: it parses args, loads the KoeWire catalog and writes
// (or, with -check, compares) every generated file. It returns the exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("koegen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "module root: where the generated files are written or checked")
	schemaDir := fs.String("schema", "", "KoeWire schema folder (default <root>/../protocol/schema/koewire)")
	check := fs.Bool("check", false, "do not write: compare the generated files with the committed ones and fail if they differ")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir := *schemaDir
	if dir == "" {
		dir = filepath.Join(*root, filepath.FromSlash(schemaFolder))
	}
	model, err := Load(dir)
	if err != nil {
		fmt.Fprintf(stderr, "koegen: %s: %v\n", catalogName, err)
		return 1
	}
	files, owned, err := generateAll(model)
	if err != nil {
		fmt.Fprintf(stderr, "koegen: %s: %v\n", catalogName, err)
		return 1
	}
	if *check {
		diffs, err := compare(*root, files, owned)
		if err != nil {
			fmt.Fprintln(stderr, "koegen:", err)
			return 1
		}
		failed := false
		if len(diffs) > 0 {
			fmt.Fprintln(stderr, "koegen: the generated code does not match the schema; run `go run ./cmd/koegen`:")
			for _, d := range diffs {
				fmt.Fprintln(stderr, "  "+d)
			}
			failed = true
		}
		// Every code of texts.yaml is used by the engine; a root that is not
		// the engine's module (a copy of the schema) has no code to check.
		switch err := CheckTextUse(*root, model); {
		case errors.Is(err, ErrNoEngineModule):
			fmt.Fprintf(stdout, "koegen: the use of the text codes is not checked: %v\n", err)
		case err != nil:
			fmt.Fprintf(stderr, "koegen: %s: %v\n", catalogName, err)
			failed = true
		}
		if failed {
			return 1
		}
		fmt.Fprintf(stdout, "koegen: %d generated files match the schema\n", len(files))
		return 0
	}
	n, err := write(*root, files, owned)
	if err != nil {
		fmt.Fprintln(stderr, "koegen:", err)
		return 1
	}
	fmt.Fprintf(stdout, "koegen: %d files generated, %d changed\n", len(files), n)
	return 0
}

// generateAll runs every generator and merges their files.
func generateAll(m *Model) (map[string][]byte, []string, error) {
	files := map[string][]byte{}
	var owned []string
	for _, g := range generators {
		out, err := g.fn(m)
		if err != nil {
			return nil, nil, fmt.Errorf("%s generator: %w", g.name, err)
		}
		for p, b := range out.files {
			if _, dup := files[p]; dup {
				return nil, nil, fmt.Errorf("%s generator: %s is written twice", g.name, p)
			}
			files[filepath.ToSlash(p)] = b
		}
		owned = append(owned, out.owned...)
	}
	return files, owned, nil
}

// stale lists the owned files on disk that the generators no longer produce.
func stale(root string, files map[string][]byte, owned []string) ([]string, error) {
	var out []string
	for _, g := range owned {
		matches, err := filepath.Glob(filepath.Join(root, g))
		if err != nil {
			return nil, err
		}
		for _, m := range matches {
			rel, err := filepath.Rel(root, m)
			if err != nil {
				return nil, err
			}
			if _, ok := files[filepath.ToSlash(rel)]; !ok {
				out = append(out, filepath.ToSlash(rel))
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// compare checks the generated files against the ones under root, byte for
// byte, and returns what differs.
func compare(root string, files map[string][]byte, owned []string) ([]string, error) {
	var diffs []string
	for _, p := range sortedKeys(files) {
		got, err := os.ReadFile(filepath.Join(root, p))
		switch {
		case os.IsNotExist(err):
			diffs = append(diffs, "missing: "+p)
		case err != nil:
			return nil, err
		case !bytes.Equal(got, files[p]):
			diffs = append(diffs, "differs: "+p)
		}
	}
	extra, err := stale(root, files, owned)
	if err != nil {
		return nil, err
	}
	for _, p := range extra {
		diffs = append(diffs, "stale: "+p)
	}
	return diffs, nil
}

// write writes the files that changed and removes stale ones. It returns how
// many files it touched.
func write(root string, files map[string][]byte, owned []string) (int, error) {
	n := 0
	for _, p := range sortedKeys(files) {
		path := filepath.Join(root, p)
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, files[p]) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // generated sources in the repository
			return n, err
		}
		if err := os.WriteFile(path, files[p], 0o644); err != nil { //nolint:gosec // generated sources in the repository
			return n, err
		}
		n++
	}
	extra, err := stale(root, files, owned)
	if err != nil {
		return n, err
	}
	for _, p := range extra {
		if err := os.Remove(filepath.Join(root, p)); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
