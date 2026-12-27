// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/fakeacp/tck"
)

// -tck installs the latest release of each agent the kit covers, as the
// canary does, and runs the kit's test once with their binaries and the
// job's summary; an agent that cannot be installed is left out and makes
// it fail, after the others ran.
func TestTCKRun(t *testing.T) {
	if !slices.Equal(tck.Agents, []string{"gemini", "grok"}) {
		t.Fatalf("the kit's agents %v: this test names gemini and grok", tck.Agents)
	}
	var ran []command
	run := func(_ context.Context, dir string, env []string, name string, args ...string) (string, error) {
		ran = append(ran, command{dir, env, append([]string{name}, args...)})
		return "", nil
	}
	n := releases(t, map[string]string{"gemini": "0.74.0", "grok": "1.0.200"})
	if err := tckRun(context.Background(), n, run, "/engine", "/job/summary.md", io.Discard); err != nil {
		t.Fatal(err)
	}
	var npm, grok, test command
	for _, c := range ran {
		switch c.args[0] {
		case "npm":
			npm = c
		case "bash":
			grok = c
		case "go":
			test = c
		}
	}
	if !slices.Contains(npm.args, "@google/gemini-cli@0.74.0") || grok.args[len(grok.args)-1] != "1.0.200" {
		t.Errorf("installs: %q, %q", npm.args, grok.args)
	}
	if test.dir != "/engine" || !slices.Contains(test.args, "acp_tck") || !slices.Contains(test.args, "^TestTCK$/^(gemini|grok)$") ||
		!strings.HasSuffix(test.getenv("KOECODE_GEMINI_BIN"), filepath.FromSlash("/node_modules/.bin/gemini")) || !strings.HasSuffix(test.getenv("KOECODE_GROK_BIN"), filepath.FromSlash("/bin/grok")) ||
		test.getenv(tck.EnvSummary) != "/job/summary.md" {
		t.Errorf("the kit's test: %q in %s, env %q", test.args, test.dir, test.env)
	}

	// Gemini cannot be installed: the kit runs for Grok, and it fails.
	ran = nil
	run = func(_ context.Context, dir string, env []string, name string, args ...string) (string, error) {
		ran = append(ran, command{dir, env, append([]string{name}, args...)})
		if name == "npm" {
			return "", errors.New("exit status 1")
		}
		return "", nil
	}
	err := tckRun(context.Background(), n, run, "/engine", "", io.Discard)
	if err == nil || !strings.Contains(err.Error(), "Gemini CLI") {
		t.Errorf("an install that fails: %v", err)
	}
	last := ran[len(ran)-1]
	if last.args[0] != "go" || !slices.Contains(last.args, "^TestTCK$/^(grok)$") || last.getenv(tck.EnvSummary) != "" {
		t.Errorf("the kit's test without Gemini: %q", last.args)
	}
}
