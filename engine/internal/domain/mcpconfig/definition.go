// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"encoding/json"
	"math"
	"reflect"
	"sort"
	"strings"

	"koecode.ai/engine/internal/wire/koewire"
)

// knownKeys are the keys of a stored server the editor edits; every other
// key (oauth, timeout, headersHelper…) goes to Extra and is written back as
// it was.
var knownKeys = map[string]bool{"type": true, "command": true, "args": true, "env": true, "url": true, "headers": true}

// ParseDefinition reads a server as Claude Code stores it. A server without
// a known type is http when it has a url and no command, and stdio
// otherwise (servers added by hand or by older CLIs). Non-string entries of
// args, env and headers are dropped.
func ParseDefinition(raw map[string]any) koewire.McpServerDefinition {
	var d koewire.McpServerDefinition
	t, _ := raw["type"].(string)
	switch tr := koewire.McpTransport(t); {
	case tr.Known():
		d.Type = tr
	default:
		_, hasURL := raw["url"]
		_, hasCommand := raw["command"]
		if hasURL && !hasCommand {
			d.Type = koewire.McpTransportHTTP
		} else {
			d.Type = koewire.McpTransportStdio
		}
	}
	if s, ok := raw["command"].(string); ok {
		d.Command = &s
	}
	if list, ok := raw["args"].([]any); ok {
		d.Args = []string{}
		for _, a := range list {
			if s, ok := a.(string); ok {
				d.Args = append(d.Args, s)
			}
		}
	}
	d.Env = stringMap(raw["env"])
	if s, ok := raw["url"].(string); ok {
		d.URL = &s
	}
	d.Headers = stringMap(raw["headers"])
	for k, v := range raw {
		if knownKeys[k] {
			continue
		}
		if d.Extra == nil {
			d.Extra = map[string]any{}
		}
		d.Extra[k] = v
	}
	return d
}

func stringMap(v any) map[string]string {
	obj, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	m := make(map[string]string, len(obj))
	for k, e := range obj {
		if s, ok := e.(string); ok {
			m[k] = s
		}
	}
	return m
}

// sameDefinition reports whether a and b are the same server definition.
func sameDefinition(a, b koewire.McpServerDefinition) bool {
	return reflect.DeepEqual(a, b)
}

// decodeJSON reads a JSON document keeping integers exact: numbers become
// int64 when they are whole and fit, float64 otherwise, so a value of Extra
// goes back out as it came in.
func decodeJSON(data []byte) (any, error) {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err == nil {
		return nil, &json.SyntaxError{Offset: dec.InputOffset()}
	}
	return normalizeNumbers(v), nil
}

func normalizeNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil && !math.IsInf(f, 0) {
			return f
		}
		return string(x)
	case map[string]any:
		for k, e := range x {
			x[k] = normalizeNumbers(e)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = normalizeNumbers(e)
		}
		return x
	}
	return v
}

// NormalizedName is a server or tool name as Claude Code writes it in
// permission rules and tool names: ASCII letters, digits, "_" and "-" kept,
// anything else "_".
func NormalizedName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// RuleServer is the permission rule of a whole server, mcp__<server>.
func RuleServer(server string) string {
	return "mcp__" + NormalizedName(server)
}

// RuleTool is the permission rule of one tool of a server,
// mcp__<server>__<tool>.
func RuleTool(server, tool string) string {
	return RuleServer(server) + "__" + NormalizedName(tool)
}

// toolsInRules are the tools of server named by rules (mcp__<server>__<tool>),
// by their name in the rule, sorted and without duplicates.
func toolsInRules(server string, rules map[string]bool) []string {
	prefix := RuleServer(server) + "__"
	var tools []string
	for r := range rules {
		if t, ok := strings.CutPrefix(r, prefix); ok && t != "" {
			tools = append(tools, t)
		}
	}
	sort.Strings(tools)
	return tools
}
