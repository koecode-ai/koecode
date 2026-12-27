// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package catalog is the catalogue of the `koecode` MCP server: the tools a
// session's agent sees through `koecode mcp`, with the names and input
// schemas of the KoeCode app's former MCP server, the roles that see each of
// them (roles.go), and the server's instructions.
//
// Both sides read it: the shim (internal/mcp) answers tools/list and checks
// the arguments before calling the engine; the engine (internal/mcp/tools)
// runs the tools it lists. It holds the session, device and task tools, the
// plan tools, the plan agents', Koe's, and app_guide, which the engine serves
// from the guide's single source (koecode.ai/guide, its `motor` target,
// without purchase content).
//
// tools.json is the catalogue: each tool's texts, schema, permission and
// the roles that load it up front (`always_load`). Its texts and the
// instructions are the engine's own, and a test keeps each within a budget
// well under Claude Code's cut of 4,096 characters. Tests check the current
// catalogue and each role's tools.
package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// ServerName is the MCP server's name, which Claude Code prefixes to its
// tools (mcp__koecode__<tool>).
const ServerName = "koecode"

// Tool is one tool of the catalogue, as tools/list lists it.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	// Permission is whether a session is asked before it runs the tool;
	// tools/list does not show it.
	Permission Permission `json:"-"`
	// Meta is the tool's `_meta` in tools/list: AlwaysLoadMeta for the roles
	// in its `always_load` (ForCaller sets it), nothing otherwise.
	Meta map[string]any `json:"_meta,omitempty"`

	// alwaysLoad are the roles that get the tool loaded up front: tools.json's
	// `always_load`.
	alwaysLoad []Role
	schema     inputSchema
}

// AlwaysLoadKey is the `_meta` key with which Claude Code loads a tool up
// front even with tool search on (code.claude.com/docs/en/mcp, «Tool search
// for MCP server authors»). Other agents ignore it. Only the tools a role
// calls in most turns carry it: each one adds its whole description and
// schema to every turn of that role.
const AlwaysLoadKey = "anthropic/alwaysLoad"

// AlwaysLoadMeta is the `_meta` of a tool loaded up front.
var AlwaysLoadMeta = map[string]any{AlwaysLoadKey: true}

// Permission is a tool's entry in tools.json's `permission`, the one source
// of the lists of which KoeCode tools ask (provider.KoeCodeNoAskTools).
type Permission struct {
	// ReadOnly: it only reads, and asks no session in any mode.
	ReadOnly bool `json:"read_only"`
	// Allowed: every session runs it without asking.
	Allowed bool `json:"allowed"`
	// KoeAllowed: Koe also runs it without asking, unless it has an Effect.
	KoeAllowed bool `json:"koe_allowed"`
	// Effect: its effect reaches beyond Koe's conversation, so Koe never
	// runs it without its agent's auto mode judging it.
	Effect bool `json:"effect"`
	// Ask: a session that is not Koe is always asked.
	Ask bool `json:"ask"`
	// KoeAsk: Koe is always asked too, whatever its mode, auto included;
	// the same rule as Ask, for Koe's own tools.
	KoeAsk bool `json:"koe_ask"`
}

// inputSchema is the part of a tool's JSON schema the arguments are checked
// against.
type inputSchema struct {
	Properties map[string]struct {
		Type schemaType `json:"type"`
	} `json:"properties"`
	Required []string `json:"required"`
}

// schemaType is a property's JSON schema type: one ("string") or several
// (["integer", "string"]: a plan's number or its UUID).
type schemaType []string

func (st *schemaType) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*st = schemaType{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*st = many
	return nil
}

//go:embed tools.json
var toolsJSON []byte

var (
	tools  []Tool
	byName map[string]*Tool
)

func init() {
	if err := json.Unmarshal(toolsJSON, &tools); err != nil {
		panic("catalog: tools.json: " + err.Error())
	}
	var perms []struct {
		Permission Permission `json:"permission"`
		AlwaysLoad []Role     `json:"always_load"`
	}
	if err := json.Unmarshal(toolsJSON, &perms); err != nil {
		panic("catalog: tools.json: " + err.Error())
	}
	byName = make(map[string]*Tool, len(tools))
	for i := range tools {
		t := &tools[i]
		t.Permission = perms[i].Permission
		t.alwaysLoad = perms[i].AlwaysLoad
		if err := json.Unmarshal(t.InputSchema, &t.schema); err != nil {
			panic("catalog: " + t.Name + ": " + err.Error())
		}
		byName[t.Name] = t
	}
}

// Tools is the catalogue, in the order it is listed. The caller must not
// change it.
func Tools() []Tool { return tools }

// Lookup is the tool called name.
func Lookup(name string) (*Tool, bool) {
	t, ok := byName[name]
	return t, ok
}

// NamesWhere are the names of the tools whose permission has keep, in the
// catalogue's order.
func NamesWhere(keep func(Permission) bool) []string {
	var out []string
	for _, t := range tools {
		if keep(t.Permission) {
			out = append(out, t.Name)
		}
	}
	return out
}

// Names are the tools' names, in the catalogue's order.
func Names() []string {
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name
	}
	return names
}

// NotAvailable is the text of a call to a tool outside the catalogue or the
// caller's role.
func NotAvailable(name string) string {
	return fmt.Sprintf("Tool '%s' is not available to this session.", name)
}

// CheckArguments checks args against the tool's input schema: every required
// argument is present and every known one has its JSON type. Unknown
// arguments pass. The error is worded for the agent and names the argument.
func (t *Tool) CheckArguments(args map[string]any) error {
	for _, name := range t.schema.Required {
		if v, ok := args[name]; !ok || v == nil {
			//lint:ignore ST1005 the app's wording, which the agent reads as it is
			return fmt.Errorf("Missing required parameter: %s", name)
		}
	}
	names := make([]string, 0, len(args))
	for name := range args {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p, known := t.schema.Properties[name]
		v := args[name]
		if !known || v == nil || len(p.Type) == 0 {
			continue
		}
		if !slices.ContainsFunc(p.Type, func(typ string) bool { return hasType(v, typ) }) {
			expected := make([]string, len(p.Type))
			for i, typ := range p.Type {
				expected[i] = article(typ)
			}
			//lint:ignore ST1005 the app's wording, which the agent reads as it is
			return fmt.Errorf("Invalid parameter '%s': expected %s, got %s", name, strings.Join(expected, " or "), describe(v))
		}
	}
	return nil
}

// hasType reports whether v, decoded from JSON, is of the JSON schema type.
func hasType(v any, typ string) bool {
	switch typ {
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "integer":
		switch n := v.(type) {
		case float64:
			return n == math.Trunc(n) && !math.IsInf(n, 0)
		case int, int64, int32, uint64, uint32:
			return true
		}
		return false
	case "number":
		switch v.(type) {
		case float64, float32, int, int64, int32, uint64, uint32:
			return true
		}
		return false
	case "array":
		_, ok := v.([]any)
		return ok
	case "object":
		_, ok := v.(map[string]any)
		return ok
	}
	return true
}

func article(typ string) string {
	switch typ {
	case "integer", "array", "object":
		return "an " + typ
	}
	return "a " + typ
}

func describe(v any) string {
	switch n := v.(type) {
	case string:
		return "a string"
	case bool:
		return "a boolean"
	case float64:
		if n == math.Trunc(n) {
			return "an integer"
		}
		return "a number"
	case int, int64, int32, uint64, uint32, float32:
		return "a number"
	case []any:
		return "an array"
	case map[string]any:
		return "an object"
	}
	return strings.TrimSpace(fmt.Sprintf("%T", v))
}
