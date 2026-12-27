// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// schemaDirs are the folders of a catalog that hold JSON Schema files.
var schemaDirs = []string{"defs", "messages", "rpc"}

// Compiler returns a JSON Schema 2020-12 compiler that holds every schema
// file of the catalog in dir under its $id (IDBase + <folder>/<name>.json),
// so that $refs resolve from disk. The fixture tests use it to validate
// frames against their schema.
func Compiler(dir string) (*jsonschema.Compiler, []string, error) {
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	var ids []string
	for _, sub := range schemaDirs {
		paths, err := filepath.Glob(filepath.Join(dir, sub, "*.json"))
		if err != nil {
			return nil, nil, err
		}
		sort.Strings(paths)
		for _, p := range paths {
			f, err := os.Open(p)
			if err != nil {
				return nil, nil, err
			}
			doc, err := jsonschema.UnmarshalJSON(f)
			f.Close()
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", p, err)
			}
			id := IDBase + sub + "/" + filepath.Base(p)
			if err := c.AddResource(id, doc); err != nil {
				return nil, nil, fmt.Errorf("%s: %w", p, err)
			}
			ids = append(ids, id)
		}
	}
	return c, ids, nil
}

// metaschema compiles every schema file, which validates it against the
// JSON Schema 2020-12 metaschema and resolves its $refs.
func (l *loader) metaschema() {
	c, ids, err := Compiler(l.dir)
	if err != nil {
		l.errorf(l.dir, "", "%v", err)
		return
	}
	for _, id := range ids {
		if _, err := c.Compile(id); err != nil {
			file := filepath.Join(l.dir, filepath.FromSlash(strings.TrimPrefix(id, IDBase)))
			l.errorf(file, "", "JSON Schema 2020-12: %v", err)
		}
	}
}
