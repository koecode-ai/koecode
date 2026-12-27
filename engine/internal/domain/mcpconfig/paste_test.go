// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestPaste(t *testing.T) {
	for _, s := range []string{
		`{"mcpServers":{"one":{"command":"npx","args":["x y",""]},"two":{"url":"https://example.org/sse","headers":{"Authorization":"token"}}}}`,
		`{"servers":{"one":{"command":"npx","args":["x y",""]},"two":{"type":"sse","url":"https://example.org/sse","headers":{"Authorization":"token"}},}}`,
		`[mcp_servers.one]
command="npx"
args=["x y",""]
[mcp_servers.two]
url="https://example.org/sse"
http_headers={ Authorization="token" }`,
	} {
		list, err := parsePaste(s)
		if err != nil || len(list) != 2 || list[0].Definition.Args[0] != "x y" || list[1].Definition.Type != "sse" || list[1].Definition.Headers["Authorization"] != "token" {
			t.Fatal(list, err)
		}
	}
	for _, s := range []string{`npx 'x y' ""`, `claude mcp add --env KEY=value one -- npx "x y" ''`} {
		list, err := parsePaste(s)
		if err != nil || len(list[0].Definition.Args) != 2 || list[0].Definition.Args[0] != "x y" {
			t.Fatal(list, err)
		}
	}
	list, err := parsePaste(`claude mcp add --transport http docs https://example.org/sse --header "Authorization: Bearer abc"`)
	if err != nil || list[0].Definition.Type != "http" || list[0].Definition.Headers["Authorization"] != "Bearer abc" {
		t.Fatal(list, err)
	}
	for _, s := range []string{"", "{bad", "https://", "ftp://example.org", "npx '", "claude mcp add --env", "{}"} {
		_, err := parsePaste(s)
		if wantCode(t, err, koewire.RPCErrorCodeInvalidParams).Detail == nil {
			t.Fatal(s)
		}
	}
}

func TestPastePrivate(t *testing.T) {
	e := newRegistered(t)
	before := read(t, e.files.ClaudeConfig())
	for _, s := range []string{`claude mcp add -e TOKEN=s3cr3t one -- npx example`, `{"s3cr3t":`} {
		r := koewire.RPCMcpConfigParse.NewCall("preview", &koewire.McpConfigParseParams{Text: s})
		res := rpctest.Dispatch(t, e.reg, rpctest.Principal(rpc.RoleDevice), r)
		if strings.HasPrefix(s, "claude") != (res.Error == nil) {
			t.Fatal("unexpected preview status")
		}
		if res.Error != nil && (res.Error.Detail == nil || strings.Contains(res.Error.Message, "s3cr3t")) {
			t.Fatal(res.Error)
		}
	}
	if strings.Contains(e.log.String(), "s3cr3t") || before != read(t, e.files.ClaudeConfig()) {
		t.Fatal("preview leaked or wrote data")
	}
}

func TestPasteNamedFragment(t *testing.T) {
	for _, s := range []string{`"docs": {"command":"npx","args":["x y"]}`, `claude mcp add-json docs '{"command":"npx","args":["x y"]}'`} {
		list, err := parsePaste(s)
		if err != nil || len(list) != 1 || list[0].Name != "docs" || list[0].Definition.Args[0] != "x y" {
			t.Fatal(list, err)
		}
	}
}
