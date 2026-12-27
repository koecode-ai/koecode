// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"koecode.ai/engine/internal/provider/opencode"
)

// openCodeSpec is the OpenAPI document OpenCode's repository commits for
// each release, the one its server serves.
const openCodeSpec = "packages/protocol/openapi.json"

// checkOpenCodeAPI compares the OpenAPI of OpenCode's latest release with
// that of the version the provider was measured with (MinVersion).
func checkOpenCodeAPI(ctx context.Context, w *watch) report {
	rel, latest, err := w.net.latestTag(ctx, openCodeRepo, openCodeTag)
	if err != nil {
		return report{err: err}
	}
	pinned := opencode.MinVersion
	if latest == pinned {
		return report{summary: latest + " is the version the provider was measured with"}
	}
	oldSpec, err := w.net.rawFile(ctx, openCodeRepo, "v"+pinned, openCodeSpec)
	if err != nil {
		return report{err: err}
	}
	newSpec, err := w.net.rawFile(ctx, openCodeRepo, rel.Tag, openCodeSpec)
	if err != nil {
		return report{err: err}
	}
	changes, err := openAPIDiff(oldSpec, newSpec)
	if err != nil {
		return report{err: err}
	}
	if len(changes) == 0 {
		return report{summary: fmt.Sprintf("%s serves the API of %s", latest, pinned)}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The server API of OpenCode %s (latest release) differs from that of %s, the version the provider was measured with (`opencode.MinVersion`). Descriptions and examples are not compared.\n\n", latest, pinned)
	b.WriteString(truncate(strings.Join(changes, "\n"), 40000))
	fmt.Fprintf(&b, "\n\nRelease: %s\nAPI: https://github.com/%s/blob/%s/%s\n\nCheck the operations and schemas the provider uses (`internal/provider/opencode`, `api.go`), then measure the provider with the new version and raise `MinVersion`.\n",
		rel.URL, openCodeRepo, rel.Tag, openCodeSpec)
	return report{finding: true, summary: fmt.Sprintf("%s → %s: %d changes", pinned, latest, len(changes)), body: b.String()}
}

// openAPIDiff lists, one Markdown item each, the operations and schemas
// added, removed or changed from a to b, and for a changed one what.
func openAPIDiff(a, b []byte) ([]string, error) {
	var x, y openAPI
	if err := json.Unmarshal(a, &x); err != nil {
		return nil, fmt.Errorf("old OpenAPI: %w", err)
	}
	if err := json.Unmarshal(b, &y); err != nil {
		return nil, fmt.Errorf("new OpenAPI: %w", err)
	}
	var out []string
	xo, yo := x.operations(), y.operations()
	for _, k := range sortedKeys(xo, yo) {
		o, inX := xo[k]
		n, inY := yo[k]
		switch {
		case !inX:
			out = append(out, fmt.Sprintf("- operation added: `%s`", k))
		case !inY:
			out = append(out, fmt.Sprintf("- operation removed: `%s`", k))
		default:
			if d := operationChanges(o, n); len(d) > 0 {
				out = append(out, fmt.Sprintf("- operation changed: `%s`: %s", k, strings.Join(d, "; ")))
			}
		}
	}
	xs, ys := x.Components.Schemas, y.Components.Schemas
	for _, k := range sortedKeys(xs, ys) {
		o, inX := xs[k]
		n, inY := ys[k]
		switch {
		case !inX:
			out = append(out, fmt.Sprintf("- schema added: `%s`", k))
		case !inY:
			out = append(out, fmt.Sprintf("- schema removed: `%s`", k))
		default:
			if d := schemaChanges(o, n); len(d) > 0 {
				out = append(out, fmt.Sprintf("- schema changed: `%s`: %s", k, strings.Join(d, "; ")))
			}
		}
	}
	return out, nil
}

type openAPI struct {
	Paths      map[string]map[string]any `json:"paths"`
	Components struct {
		Schemas map[string]any `json:"schemas"`
	} `json:"components"`
}

var httpMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

// operations are the document's operations by "METHOD path".
func (d openAPI) operations() map[string]map[string]any {
	out := map[string]map[string]any{}
	for path, item := range d.Paths {
		for method, op := range item {
			if m, ok := op.(map[string]any); ok && slices.Contains(httpMethods, method) {
				out[strings.ToUpper(method)+" "+path] = m
			}
		}
	}
	return out
}

// operationChanges says what differs between two versions of an
// operation: its parameters (by place and name), its request body and its
// responses (by status).
func operationChanges(a, b map[string]any) []string {
	var out []string
	pa, pb := params(a["parameters"]), params(b["parameters"])
	for _, k := range sortedKeys(pa, pb) {
		x, inA := pa[k]
		y, inB := pb[k]
		switch {
		case !inA:
			out = append(out, "parameter "+k+" added")
		case !inB:
			out = append(out, "parameter "+k+" removed")
		case !same(x, y):
			out = append(out, "parameter "+k+" changed")
		}
	}
	if !same(a["requestBody"], b["requestBody"]) {
		out = append(out, "request body changed")
	}
	ra, _ := a["responses"].(map[string]any)
	rb, _ := b["responses"].(map[string]any)
	for _, k := range sortedKeys(ra, rb) {
		x, inA := ra[k]
		y, inB := rb[k]
		switch {
		case !inA:
			out = append(out, "response "+k+" added")
		case !inB:
			out = append(out, "response "+k+" removed")
		case !same(x, y):
			out = append(out, "response "+k+" changed")
		}
	}
	for _, k := range []string{"operationId", "security", "callbacks"} {
		if !same(a[k], b[k]) {
			out = append(out, k+" changed")
		}
	}
	return out
}

// params are an operation's parameters by "in:name".
func params(v any) map[string]any {
	out := map[string]any{}
	list, _ := v.([]any)
	for _, p := range list {
		m, _ := p.(map[string]any)
		if m == nil {
			continue
		}
		key := fmt.Sprintf("%v:%v", m["in"], m["name"])
		if ref, ok := m["$ref"].(string); ok {
			key = ref
		}
		out[key] = m
	}
	return out
}

// schemaChanges says what differs between two versions of a schema: for
// an object, its properties and required ones; otherwise that it changed.
func schemaChanges(a, b any) []string {
	if same(a, b) {
		return nil
	}
	ma, _ := a.(map[string]any)
	mb, _ := b.(map[string]any)
	pa, okA := ma["properties"].(map[string]any)
	pb, okB := mb["properties"].(map[string]any)
	if !okA || !okB {
		return []string{"changed"}
	}
	var out []string
	for _, k := range sortedKeys(pa, pb) {
		x, inA := pa[k]
		y, inB := pb[k]
		switch {
		case !inA:
			out = append(out, "property "+k+" added")
		case !inB:
			out = append(out, "property "+k+" removed")
		case !same(x, y):
			out = append(out, "property "+k+" changed")
		}
	}
	ra, rb := stringSet(ma["required"]), stringSet(mb["required"])
	for _, k := range sortedKeys(ra, rb) {
		switch {
		case !ra[k]:
			out = append(out, "property "+k+" now required")
		case !rb[k]:
			out = append(out, "property "+k+" now optional")
		}
	}
	rest := func(m map[string]any) map[string]any {
		c := map[string]any{}
		for k, v := range m {
			if k != "properties" && k != "required" {
				c[k] = v
			}
		}
		return c
	}
	if !same(rest(ma), rest(mb)) {
		out = append(out, "its other keywords changed")
	}
	return out
}

func stringSet(v any) map[string]bool {
	out := map[string]bool{}
	list, _ := v.([]any)
	for _, s := range list {
		if s, ok := s.(string); ok {
			out[s] = true
		}
	}
	return out
}

// docKeys are the keywords that only document: they are not compared.
var docKeys = []string{"description", "summary", "example", "examples", "title", "x-codeSamples"}

// same reports whether two JSON values are equal but for docKeys.
func same(a, b any) bool {
	return reflect.DeepEqual(undocumented(a), undocumented(b))
}

func undocumented(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			switch {
			case nameKeys[k]:
				// Its keys are names (a property may be called title).
				if m, ok := x.(map[string]any); ok {
					named := make(map[string]any, len(m))
					for n, y := range m {
						named[n] = undocumented(y)
					}
					out[k] = named
					continue
				}
				out[k] = undocumented(x)
			case !slices.Contains(docKeys, k):
				out[k] = undocumented(x)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = undocumented(x)
		}
		return out
	}
	return v
}

// nameKeys are the keywords whose value is a map of names to schemas.
var nameKeys = map[string]bool{"properties": true, "patternProperties": true, "$defs": true, "definitions": true, "dependentSchemas": true}
