// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// fakeVersionCLI writes a `claude` that prints out for --version and
// counts its runs in the file it returns.
func fakeVersionCLI(t *testing.T, out string) (exe, runs string) {
	t.Helper()
	dir := t.TempDir()
	runs = filepath.Join(dir, "runs")
	return writeVersionCLI(t, filepath.Join(dir, "claude"), runs, out), runs
}

// writeVersionCLI writes the `claude` of fakeVersionCLI at exe, a new file,
// and returns its path.
func writeVersionCLI(t *testing.T, exe, runs, out string) string {
	t.Helper()
	return fakecli.Write(t, exe, fakecli.Spec{Runs: runs, Stdout: out + "\n"})
}

// runnableCLI is a `claude` of MinVersion, which the provider runs.
func runnableCLI(t *testing.T) string {
	t.Helper()
	exe, _ := fakeVersionCLI(t, MinVersion.String()+" (Claude Code)")
	return exe
}

func probes(t *testing.T, runs string) int {
	t.Helper()
	data, err := os.ReadFile(runs)
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "run")
}

// The provider's check and a plan agent's read an install once between
// them: a plan agent of an install already read runs no CLI before its own,
// and plan agents that follow run none either.
func TestPlanAgentsShareTheVersionRead(t *testing.T) {
	exe, runs := fakeVersionCLI(t, MinVersion.String()+" (Claude Code)")
	p := New(Options{Executable: exe, Shell: "/bin/sh"})
	if _, err := p.checkCLI(t.Context()); err != nil {
		t.Fatal(err)
	}
	r := NewPrintRunner(PrintOptions{Executable: exe, Shell: "/bin/sh"})
	for range 2 {
		if got, err := r.runnable(printJob(t)); err != nil || got != exe {
			t.Fatalf("runnable: %q, %v, want %q", got, err, exe)
		}
	}
	if n := probes(t, runs); n != 1 {
		t.Fatalf("%d runs of the CLI for one install, want 1", n)
	}
}

// An old CLI, one whose version cannot be read, one that does not answer in
// time and a missing one are not offered, and no session of them starts:
// Describe and Open give the same text, each reason with its own code. The
// text of an old one and of one that cannot be read names the update
// command; the text of one that did not answer in time does not. One of
// MinVersion or later is offered.
func TestCLIVersionRequired(t *testing.T) {
	min := MinVersion.String()
	n := MinVersion.Numbers()
	old := agentkit.NewVersion(n[0], n[1], n[2]-1)
	for _, c := range []struct {
		name, out   string
		missing     bool
		slow        bool
		unavailable provider.AgentUnavailable
		version     string
		code        string
		text        func() string
	}{
		{name: "too old", out: old.String() + " (Claude Code)", version: old.String(), unavailable: provider.AgentTooOld, code: texts.CodeAgentVersionTooOld,
			text: func() string { return texts.AgentVersionTooOld(Name, old.String(), min, updateCommand).Text }},
		{name: "unknown", out: "claude, some build", unavailable: provider.AgentTooOld, code: texts.CodeAgentVersionUnknown,
			text: func() string { return texts.AgentVersionUnknown(Name, min, updateCommand).Text }},
		{name: "slow", out: min + " (Claude Code)", slow: true, unavailable: provider.AgentNoAnswer, code: texts.CodeAgentVersionTimeout,
			text: func() string { return texts.AgentVersionTimeout(Name, versionProbeTimeout).Text }},
		{name: "missing", missing: true, unavailable: provider.AgentNotInstalled, code: texts.CodeAgentNotFound},
		{name: "recent", out: min + " (Claude Code)", version: min},
	} {
		t.Run(c.name, func(t *testing.T) {
			exe, _ := fakeVersionCLI(t, c.out)
			if c.missing {
				exe = filepath.Join(t.TempDir(), "claude")
			}
			if c.slow {
				// It answers long after the limit, which the test shortens.
				fakecli.Write(t, exe, fakecli.Spec{SleepMS: 20_000, Stdout: c.out + "\n"})
				defer func(d time.Duration) { versionProbeTimeout = d }(versionProbeTimeout)
				versionProbeTimeout = 300 * time.Millisecond
			}
			p := New(Options{Executable: exe, Shell: "/bin/sh", Home: t.TempDir()})
			info := p.Describe(t.Context())
			_, err := p.Open(t.Context(), provider.SessionConfig{SessionID: "s1", StateDir: t.TempDir(), Cwd: t.TempDir()}, nil)
			if info.Version != c.version {
				t.Errorf("version %q, want %q", info.Version, c.version)
			}
			if c.unavailable == "" {
				if !info.Available || info.Unavailable != "" {
					t.Fatalf("a CLI of %s is not offered: %+v", min, info)
				}
				if _, ok := errors.AsType[*provider.StartError](err); ok {
					t.Fatalf("a CLI of %s did not start: %v", min, err)
				}
				return
			}
			if info.Available || info.Unavailable != c.unavailable {
				t.Fatalf("offered %v, unavailable %q, want %q", info.Available, info.Unavailable, c.unavailable)
			}
			se, ok := errors.AsType[*provider.StartError](err)
			if !ok {
				t.Fatalf("Open = %v, want a StartError", err)
			}
			if !reflect.DeepEqual(se.Message, info.UnavailableText) {
				t.Fatalf("Open says %q, Describe %q", se.Message.Text, info.UnavailableText.Text)
			}
			if se.Message.Code != c.code {
				t.Fatalf("code %q, want %q", se.Message.Code, c.code)
			}
			if c.missing {
				if !errors.Is(err, provider.ErrAgentNotInstalled) {
					t.Fatalf("missing CLI: %v", err)
				}
				return
			}
			if c.slow {
				want := c.text()
				if se.Message.Text != want || strings.Contains(strings.ToLower(want), "update") || !strings.Contains(want, "did not answer in time") {
					t.Fatalf("Open says %q, want %q, with no update", se.Message.Text, want)
				}
				return
			}
			if want := c.text(); se.Message.Text != want || !strings.Contains(want, "claude update") || !strings.Contains(want, min) {
				t.Fatalf("Open says %q, want %q", se.Message.Text, want)
			}
		})
	}
}

// The version is read once per install, and again after an update (a new
// file); one that could not be read is read again on the next check.
func TestCLIVersionCached(t *testing.T) {
	exe, runs := fakeVersionCLI(t, "2.1.330 (Claude Code)")
	p := New(Options{Executable: exe, Shell: "/bin/sh"})
	for range 2 {
		if v, found, _ := p.cliVersion(t.Context(), exe); !found || v != (agentkit.Version("2.1.330")) {
			t.Fatalf("version %v, found %v", v, found)
		}
	}
	if n := probes(t, runs); n != 1 {
		t.Fatalf("%d probes of one install, want 1", n)
	}
	writeVersionCLI(t, exe, runs, "2.1.340 (Claude Code)")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(exe, later, later); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := p.cliVersion(t.Context(), exe); v != (agentkit.Version("2.1.340")) {
		t.Fatalf("version after the update %v", v)
	}
	writeVersionCLI(t, exe, runs, "no version")
	later = later.Add(time.Minute)
	if err := os.Chtimes(exe, later, later); err != nil {
		t.Fatal(err)
	}
	before := probes(t, runs)
	for range 2 {
		if v, found, _ := p.cliVersion(t.Context(), exe); !found || v.Known() {
			t.Fatalf("unreadable version %v, found %v", v, found)
		}
	}
	if n := probes(t, runs) - before; n != 2 {
		t.Fatalf("%d probes of an unreadable version, want 2", n)
	}
}
