// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// releases serves the latest releases of the recorded agents: each npm
// package's latest and xAI's stable channel and installer.
func releases(t *testing.T, latest map[string]string) *network {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/grok/stable":
			fmt.Fprintln(w, latest["grok"])
		case r.URL.Path == "/grok/install.sh":
			fmt.Fprint(w, "#!/bin/bash\necho install\n")
		case strings.HasSuffix(r.URL.Path, "/latest"):
			for _, a := range recordedAgents {
				if a.npm != "" && r.URL.Path == "/npm/"+a.npm+"/latest" {
					fmt.Fprintf(w, `{"name":%q,"version":%q}`, a.npm, latest[a.id])
					return
				}
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	n := newNet()
	n.npm, n.grok = srv.URL+"/npm", srv.URL+"/grok"
	return n
}

// command is a program the canary or the installer ran.
type command struct {
	dir  string
	env  []string
	args []string
}

func (c command) String() string { return strings.Join(c.args, " ") }

func (c command) getenv(name string) string {
	for _, kv := range slices.Backward(c.env) {
		if k, v, _ := strings.Cut(kv, "="); k == name {
			return v
		}
	}
	return ""
}

// An npm package goes in the job's folder with npm's --prefix, its cache
// and the user's files in a home of the job's; Grok with xAI's installer,
// that home, its bin folder and only the system's folders on the PATH.
func TestInstall(t *testing.T) {
	var ran []command
	n := releases(t, nil)
	run := func(_ context.Context, dir string, env []string, name string, args ...string) (string, error) {
		ran = append(ran, command{dir, env, append([]string{name}, args...)})
		return "", nil
	}
	ctx := context.Background()
	claude, _ := findRecorded("claude")
	dir := t.TempDir()
	bin, err := install(ctx, n, run, claude, "2.1.400", dir)
	if err != nil {
		t.Fatal(err)
	}
	if bin != filepath.Join(dir, "node_modules", ".bin", "claude") || len(ran) != 1 {
		t.Fatalf("bin %s, ran %v", bin, ran)
	}
	npm := ran[0]
	if got := npm.String(); !strings.HasPrefix(got, "npm install --prefix "+dir+" ") || !strings.HasSuffix(got, " @anthropic-ai/claude-code@2.1.400") ||
		!strings.Contains(got, "--cache "+filepath.Join(dir, "npm-cache")) {
		t.Errorf("npm: %s", got)
	}
	if npm.getenv("HOME") != filepath.Join(dir, "home") {
		t.Errorf("npm's HOME %q", npm.getenv("HOME"))
	}

	grok, _ := findRecorded("grok")
	ran = nil
	dir = t.TempDir()
	if bin, err = install(ctx, n, run, grok, "1.0.200", dir); err != nil {
		t.Fatal(err)
	}
	if bin != filepath.Join(dir, "bin", "grok") || len(ran) != 1 {
		t.Fatalf("bin %s, ran %v", bin, ran)
	}
	inst := ran[0]
	if got := inst.String(); got != "bash "+filepath.Join(dir, "install.sh")+" 1.0.200" {
		t.Errorf("installer: %s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "install.sh")); !bytes.Contains(b, []byte("echo install")) {
		t.Errorf("install.sh: %q", b)
	}
	for k, v := range map[string]string{"HOME": filepath.Join(dir, "home"), "GROK_BIN_DIR": filepath.Join(dir, "bin"), "PATH": "/usr/bin:/bin", "SHELL": "/bin/sh"} {
		if got := inst.getenv(k); got != v {
			t.Errorf("installer's %s %q, want %q", k, got, v)
		}
	}
}
