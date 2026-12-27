// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider_test

import (
	"testing"

	"koecode.ai/engine/internal/provider"
)

func TestMCPServerWithEnv(t *testing.T) {
	var none *provider.MCPServer
	if none.WithEnv("A", "1") != nil {
		t.Fatal("a nil server became one")
	}
	s := &provider.MCPServer{Command: "koecode", Args: []string{"mcp"}, Env: map[string]string{"A": "0", "B": "2"}}
	c := s.WithEnv("A", "1", "C", "3")
	if c.Command != "koecode" || c.Env["A"] != "1" || c.Env["B"] != "2" || c.Env["C"] != "3" || s.Env["A"] != "0" || len(s.Env) != 2 {
		t.Fatalf("copy %+v, original %+v", c, s)
	}
}
