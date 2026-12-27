// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package guide

import (
	"embed"
	"encoding/json"
	"io/fs"
)

//go:embed source
var embedded embed.FS

// Embedded is the source of the guide built into this package, as a folder with index.json at its root.
// Code that imports the package (the engine, with a `replace` in its go.mod) reads the guide from it, with
// no copy of the text anywhere else.
func Embedded() fs.FS {
	sub, err := fs.Sub(embedded, "source")
	if err != nil {
		panic(err) // the embed pattern above guarantees the folder
	}
	return sub
}

// Render renders a target of the embedded source: `full` for the whole guide with every platform's blocks
// labelled, `motor` for the same without purchase content, or an app target. It fails when the source
// breaks a rule (see Validate; the illustrations rule needs the asset catalog and is left to the check).
func Render(target string) (Output, error) {
	src, err := Load(Embedded())
	if err != nil {
		return nil, err
	}
	return Generate(src, target)
}

// Index decodes the guide-index.json of an output.
func (o Output) Index() (*Index, error) { return outputIndex(o) }

func outputIndex(o Output) (*Index, error) {
	var ix Index
	if err := json.Unmarshal(o[OutputIndexFile], &ix); err != nil {
		return nil, err
	}
	return &ix, nil
}
