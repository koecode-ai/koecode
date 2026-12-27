// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package acp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
)

func TestCheckACP(t *testing.T) {
	sh := newPathShell(t)
	for _, tc := range []struct{ name, reply, want string }{
		{"missing", "", "agent_not_found"},
		{"signedout", `"result":{"protocolVersion":1,"agentCapabilities":{},"authMethods":[{"id":"sign","name":"Sign in"}]}`, ""},
		{"login", `"error":{"code":-32000,"message":"login"}`, "agent_check_login"},
		{"wrong", `"result":{"protocolVersion":42}`, "agent_not_acp"},
		{"empty", `"result":{}`, "agent_not_acp"},
		{"slow", "", "agent_check_timeout"},
		{"cancel", "", "cancel"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "agents.json")
			pid := filepath.Join(dir, "pids")
			cmd := filepath.Join(dir, "agent")
			c, err := NewCatalog(CatalogOptions{Shell: sh.shell, File: file})
			if err != nil {
				t.Fatal(err)
			}
			if tc.name != "missing" {
				script := `#!/bin/sh
read -r line
case "$line" in *initialize*) ;; *) exit 1;; esac
sleep 30 &
echo "$$ $!" > "$1"
`
				if tc.reply != "" {
					script += `echo '{"jsonrpc":"2.0","id":1,` + tc.reply + `}'
`
				}
				if err := os.WriteFile(cmd, []byte(script+"wait\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			if tc.name == "cancel" {
				go func() {
					for ctx.Err() == nil {
						if _, err := os.Stat(pid); err == nil {
							cancel()
							return
						}
						time.Sleep(time.Millisecond)
					}
				}()
			}
			_, err = c.Add(ctx, tc.name, cmd, []string{pid})
			var ae *provider.AgentError
			switch tc.want {
			case "":
				if err != nil {
					t.Fatal(err)
				}
			case "cancel":
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			default:
				if !errors.As(err, &ae) || string(ae.Text.Code) != tc.want {
					t.Fatalf("got %#v, want %s", err, tc.want)
				}
			}
			if _, err := os.Stat(file); (err == nil) != (tc.want == "") {
				t.Fatalf("unexpected save: %v", err)
			}
			if tc.name != "missing" {
				data, err := os.ReadFile(pid)
				if err != nil {
					t.Fatal(err)
				}
				for _, s := range strings.Fields(string(data)) {
					id, err := strconv.Atoi(s)
					if err != nil || syscall.Kill(id, 0) == nil {
						t.Errorf("still running: %s", s)
					}
				}
			}
		})
	}
}
