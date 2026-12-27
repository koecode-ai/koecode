// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"encoding/json"
	"net/url"
	"path"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/tailscale/hujson"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Never propagate decoder errors: even a syntax error may quote a secret.
func parsePaste(input string) ([]koewire.McpServer, error) {
	s := strings.TrimSpace(input)
	invalid := rpc.Fail(koewire.RPCErrorCodeInvalidParams, "invalid MCP input", texts.McpPasteInvalid())
	if s == "" || strings.ContainsRune(s, 0) {
		return nil, invalid
	}
	if strings.HasPrefix(s, `"`) && strings.Contains(s, ":") && strings.HasSuffix(s, "}") {
		s = "{" + s + "}"
	}
	if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") || strings.HasPrefix(s, "#") {
		defs := parseConfig(s)
		if len(defs) == 0 {
			return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, "invalid MCP configuration", texts.McpPasteConfig())
		}
		return UserList(defs), nil
	}
	words, ok := commandWords(s)
	if !ok {
		return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, "incomplete MCP command", texts.McpPasteQuotes())
	}
	if len(words) == 5 && words[0] == "claude" && words[1] == "mcp" && words[2] == "add-json" {
		key, _ := json.Marshal(words[3])
		defs := parseConfig("{" + string(key) + ":" + words[4] + "}")
		if len(defs) != 1 {
			return nil, invalid
		}
		return UserList(defs), nil
	}
	name, d := parseCommand(words)
	if !complete(&d) {
		return nil, invalid
	}
	if name == "" {
		name = suggestName(d)
	}
	return UserList(map[string]koewire.McpServerDefinition{name: d}), nil
}

func suggestName(d koewire.McpServerDefinition) string {
	if d.URL != nil {
		u, _ := url.Parse(*d.URL)
		parts := strings.Split(u.Hostname(), ".")
		return parts[max(0, len(parts)-2)]
	}
	cmd := *d.Command
	switch cmd {
	case "npx", "bunx", "uvx":
		for _, a := range d.Args {
			if a != "" && !strings.HasPrefix(a, "-") {
				cmd = a
				break
			}
		}
	}
	name, _, _ := strings.Cut(path.Base(strings.ReplaceAll(cmd, "\\", "/")), "@")
	return name
}

func complete(d *koewire.McpServerDefinition) bool {
	if d.URL != nil {
		u, err := url.Parse(*d.URL)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || d.Command != nil || len(d.Env)+len(d.Args) > 0 {
			return false
		}
		if d.Type == "" {
			d.Type = koewire.McpTransportHTTP
			if path.Base(u.Path) == "sse" {
				d.Type = koewire.McpTransportSse
			}
		}
		return d.Type == koewire.McpTransportHTTP || d.Type == koewire.McpTransportSse
	}
	if d.Type == "" {
		d.Type = koewire.McpTransportStdio
	}
	return d.Type == koewire.McpTransportStdio && strings.TrimSpace(deref(d.Command)) != "" && !strings.Contains(*d.Command, "://") && len(d.Headers) == 0
}

type draft struct {
	Name         string
	Type         koewire.McpTransport
	URL, Command *string
	Args         []string
	Env, Headers map[string]string
	HTTPHeaders  map[string]string `json:"http_headers"`
	EnvHeaders   map[string]string `json:"env_http_headers"`
	Bearer       string            `json:"bearer_token_env_var"`
	Vars         []string          `json:"env_vars"`
}

func parseConfig(s string) map[string]koewire.McpServerDefinition {
	var data []byte
	var err error
	if strings.HasPrefix(s, "{") {
		data, err = hujson.Standardize([]byte(s))
	} else {
		var cfg map[string]any
		if _, err := toml.Decode(s, &cfg); err != nil || cfg["mcp_servers"] == nil {
			return nil
		}
		data, err = json.Marshal(cfg)
	}
	var root map[string]json.RawMessage
	if err != nil || json.Unmarshal(data, &root) != nil {
		return nil
	}
	if root["command"] != nil || root["url"] != nil {
		root = map[string]json.RawMessage{"": data}
	} else {
		for _, key := range []string{"mcpServers", "servers", "mcp_servers"} {
			if raw := root[key]; raw != nil {
				root = nil
				if json.Unmarshal(raw, &root) != nil {
					return nil
				}
				break
			}
		}
	}
	defs := map[string]koewire.McpServerDefinition{}
	for name, raw := range root {
		var c draft
		if json.Unmarshal(raw, &c) != nil {
			return nil
		}
		d := koewire.McpServerDefinition{Type: c.Type, URL: c.URL, Command: c.Command, Args: c.Args, Env: c.Env, Headers: c.Headers}
		for k, v := range c.HTTPHeaders {
			put(&d.Headers, k, v)
		}
		for k, v := range c.EnvHeaders {
			put(&d.Headers, k, "${"+v+"}")
		}
		if c.Bearer != "" {
			put(&d.Headers, "Authorization", "Bearer ${"+c.Bearer+"}")
		}
		for _, v := range c.Vars {
			put(&d.Env, v, "${"+v+"}")
		}
		if d.Type == "streamable-http" || d.Type == "streamableHttp" {
			d.Type = koewire.McpTransportHTTP
		}
		if !complete(&d) {
			return nil
		}
		if name == "" {
			name = c.Name
			if name == "" {
				name = suggestName(d)
			}
		}
		defs[name] = d
	}
	return defs
}

func put(m *map[string]string, k, v string) {
	if *m == nil {
		*m = map[string]string{}
	}
	(*m)[k] = v
}

// Tokenize only. Preserve empty quoted arguments and never evaluate
// substitutions, variables, glob patterns or redirections.
func commandWords(s string) ([]string, bool) {
	var words []string
	var b strings.Builder
	var quote byte
	started := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' && quote != '\'' {
			if i+1 == len(s) {
				return nil, false
			}
			next := s[i+1]
			if next == '\n' {
				i++
				continue
			}
			if quote == 0 || strings.ContainsRune("\\\"$`", rune(next)) {
				i++
				c = next
			}
		} else if quote != 0 {
			if c == quote {
				quote = 0
				continue
			}
		} else if c == '\'' || c == '"' {
			quote = c
			started = true
			continue
		} else if strings.ContainsRune(" \t\r\n", rune(c)) {
			if started {
				words = append(words, b.String())
				b.Reset()
				started = false
			}
			continue
		}
		started = true
		b.WriteByte(c)
	}
	if started {
		words = append(words, b.String())
	}
	return words, quote == 0
}

func parseCommand(w []string) (string, koewire.McpServerDefinition) {
	var d, bad koewire.McpServerDefinition
	name := ""
	if len(w) >= 2 && w[0] == "claude" && w[1] == "mcp" {
		if len(w) < 4 || w[2] != "add" {
			return "", bad
		}
		w = w[3:]
		var pos []string
		for len(w) > 0 {
			arg := w[0]
			w = w[1:]
			if arg == "--" {
				pos = append(pos, w...)
				break
			}
			if !strings.HasPrefix(arg, "-") {
				pos = append(pos, arg)
				continue
			}
			flag, v, eq := strings.Cut(arg, "=")
			if !eq {
				if len(w) == 0 {
					return "", bad
				}
				v = w[0]
				w = w[1:]
			}
			switch flag {
			case "--transport", "-t":
				d.Type = koewire.McpTransport(v)
			case "--scope", "-s": // always preview as user scope
			case "--env", "-e":
				k, val, ok := strings.Cut(v, "=")
				if !ok || k == "" {
					return "", bad
				}
				put(&d.Env, k, val)
			case "--header", "-H":
				k, val, ok := strings.Cut(v, ":")
				if !ok || k == "" {
					return "", bad
				}
				put(&d.Headers, strings.TrimSpace(k), strings.TrimSpace(val))
			default:
				return "", bad
			}
		}
		if len(pos) < 2 {
			return "", bad
		}
		name, w = pos[0], pos[1:]
	}
	for len(w) > 0 {
		k, v, ok := strings.Cut(w[0], "=")
		if !ok || k == "" || strings.ContainsAny(k, "/:") {
			break
		}
		put(&d.Env, k, v)
		w = w[1:]
	}
	if len(w) == 0 {
		return "", bad
	}
	if strings.Contains(w[0], "://") {
		if len(w) != 1 {
			return "", bad
		}
		d.URL = &w[0]
	} else {
		d.Command = &w[0]
		d.Args = w[1:]
	}
	return name, d
}
