// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package protogen

import (
	"encoding/json"
	"strings"
	"testing"
)

const testSchema = `{
  "Root": {
    "description": "Root is what a test asks for.",
    "type": "object",
    "required": ["id", "kind", "content"],
    "properties": {
      "id": {"type": "string"},
      "kind": {"$ref": "#/$defs/Kind"},
      "count": {"type": ["integer", "null"]},
      "content": {"type": "array", "items": {"$ref": "#/$defs/Block"}},
      "shape": {"$ref": "#/$defs/Shape"},
      "later": {"$ref": "#/$defs/Later"},
      "meta": {"type": "object", "additionalProperties": true}
    }
  },
  "Kind": {"type": "string", "enum": ["read", "edit", "switch_mode"]},
  "Block": {
    "oneOf": [
      {"$ref": "#/$defs/TextBlock"},
      {"title": "ImageBlock", "type": "object", "required": ["type", "data"],
       "properties": {"type": {"type": "string", "enum": ["image"]}, "data": {"type": "string"}}}
    ]
  },
  "TextBlock": {"type": "object", "required": ["type", "text"],
    "properties": {"type": {"type": "string", "enum": ["text"]}, "text": {"type": "string"}}},
  "Shape": {"anyOf": [{"type": "string", "enum": ["none"]}, {"type": "object", "properties": {"w": {"type": "number"}}}, {"$ref": "#/$defs/Circle"}]},
  "Circle": {"type": "object", "required": ["r"], "properties": {"r": {"type": "number"}}},
  "Later": {"description": "UNSTABLE: not yet.", "type": "object", "properties": {"x": {"type": "string"}}},
  "Unused": {"type": "object", "properties": {"y": {"type": "string"}}}
}`

func generate(t *testing.T) string {
	t.Helper()
	var defs map[string]Node
	if err := json.Unmarshal([]byte(testSchema), &defs); err != nil {
		t.Fatal(err)
	}
	g := New(defs, "UNSTABLE")
	g.Need("Root")
	code, err := g.Source("package p\n\nimport \"encoding/json\"\n")
	if err != nil {
		t.Fatal(err)
	}
	return string(code)
}

// The roots and what they reach become Go types: a struct with required
// and optional fields, a string enum with its constants, a tagged union
// with its variants (a $ref and an inline one) and a raw union with the
// definition one of its branches names; what is
// marked is left out and listed, and what nothing reaches is not
// generated.
func TestGenerate(t *testing.T) {
	code := generate(t)
	flat := strings.Join(strings.FieldsFunc(code, func(r rune) bool { return r == ' ' || r == '\t' }), " ")
	for _, want := range []string{
		"// Root is what a test asks for.\ntype Root struct {",
		"ID string `json:\"id\"`",
		"Kind Kind `json:\"kind\"`",
		"Count *int64 `json:\"count,omitempty\"`",
		"Content []Block `json:\"content\"`",
		"Shape Shape `json:\"shape,omitzero\"`",
		"Meta map[string]any `json:\"meta,omitempty\"`",
		"type Kind string",
		"KindSwitchMode Kind = \"switch_mode\"",
		"func (u Block) AsTextBlock() (TextBlock, bool)",
		"func (u Block) AsImageBlock() (ImageBlock, bool)",
		"BlockTypeImage = \"image\"",
		"type Shape struct{ json.RawMessage }",
		"ShapeNone = \"none\"",
		"// Its named shapes: Circle.",
		"type Circle struct {",
		"// Left out as UNSTABLE (fields and variants that reach them too):\n// - Later",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("missing %q in:\n%s", want, code)
		}
	}
	for _, not := range []string{"type Later", "Later Later", "type Unused"} {
		if strings.Contains(code, not) {
			t.Errorf("%q generated:\n%s", not, code)
		}
	}
	if again := generate(t); again != code {
		t.Fatal("the generator is not deterministic")
	}
}

// Names: JSON names become Go names with initialisms in capitals, and
// methods their constant.
func TestNames(t *testing.T) {
	for in, want := range map[string]string{
		"sessionId":        "SessionID",
		"mcp_servers":      "McpServers",
		"outputByteLimit":  "OutputByteLimit",
		"_meta":            "Meta",
		"2fa":              "N2fa",
		"":                 "Empty",
		"terminal/release": "TerminalRelease",
	} {
		if got := GoName(in); got != want {
			t.Errorf("GoName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := MethodConst("session/request_permission"); got != "MethodSessionRequestPermission" {
		t.Errorf("%q", got)
	}
}

// When the tag field has the union's name (ACP's SessionUpdate tagged by
// sessionUpdate), the variant's wrapping method is To<Union>, so it does
// not clash with the field.
func TestTagNamedAsUnion(t *testing.T) {
	defs := map[string]Node{
		"Update": {"oneOf": []any{
			Node{"title": "Chunk", "type": "object", "required": []any{"update"},
				"properties": Node{"update": Node{"type": "string", "enum": []any{"chunk"}}, "text": Node{"type": "string"}}},
		}},
	}
	g := New(defs, "")
	g.Need("Update")
	code, err := g.Source("package p\n\nimport \"encoding/json\"\n")
	if err != nil {
		t.Fatal(err)
	}
	src := string(code)
	if !strings.Contains(src, "func (v Chunk) ToUpdate() Update {") || strings.Contains(src, "func (v Chunk) Update() Update") {
		t.Fatalf("wrapping method:\n%s", src)
	}
}
