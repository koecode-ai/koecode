// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// agyACPOptions are the options `agy acp` of Antigravity CLI 1.5.30 lists
// in its help; it refuses any other one and exits before initialize.
var agyACPOptions = []string{"--add-dir", "--agent", "--sandbox", "--dangerously-skip-permissions", "--process-per-session", "--login"}

// TestAntigravityNewSessionStarts: a new session of the catalogue's
// Antigravity CLI, in the mode a new session takes, starts against an agy
// that knows only the options of `agy acp` 1.5.30, and is never launched
// with --dangerously-skip-permissions.
func TestAntigravityNewSessionStarts(t *testing.T) {
	if !ownPATH {
		t.Skip("the CLIs are looked up in the user's PATH from the registry, which a test cannot set")
	}
	sh := newPathShell(t)
	rig := providertest.NewRig(t)
	env, _ := script.Env(t, rig.Base, script.Script{KnownOptions: agyACPOptions})
	if err := os.Symlink(script.Build(t), filepath.Join(sh.bin, "agy")); err != nil {
		t.Fatal(err)
	}
	cat, err := NewCatalog(CatalogOptions{Shell: sh.shell})
	if err != nil {
		t.Fatal(err)
	}
	ctx := testutil.Context(t, 10*time.Second)
	info, ok := cat.Lookup(ctx, "antigravity")
	if !ok || !info.Available {
		t.Fatalf("antigravity not found: %+v", info)
	}
	cfg := provider.SessionConfig{Agent: "antigravity", PermissionMode: info.DefaultPermissionMode}
	a, err := cat.Agent(ctx, "antigravity")
	if err != nil {
		t.Fatal(err)
	}
	args := a.launchArgs(cfg)
	if slices.Contains(args, "--dangerously-skip-permissions") {
		t.Errorf("launched with %v", args)
	}
	p := New(Options{Agents: cat.Agent, Reported: cat.Report, ReportedModes: cat.ReportModes,
		Shell: sh.shell, Env: env, StartTimeout: 10 * time.Second})
	t.Cleanup(func() { _ = p.Close() })
	s, err := rig.Open(p, nil, "s1", cfg)
	if err != nil {
		t.Fatalf("a new session in mode %q (agy %v) did not start: %v", cfg.PermissionMode, args, err)
	}
	until(t, s, provider.EvStarted)
}

const agyModes = `{"currentModeId":"default","availableModes":[{"id":"default","name":"Default"},{"id":"accept-edits","name":"Accept edits"},{"id":"auto","name":"Auto"},{"id":"plan","name":"Plan"}]}`

func TestAntigravityWorkerDiscovery(t *testing.T) {
	cat, err := NewCatalog(CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want bool, modes ...koewire.PermissionMode) {
		t.Helper()
		for _, info := range cat.Snapshot() {
			if info.ID == "antigravity" {
				if info.Unattended != want || info.AutoKind != "" || info.DefaultPermissionMode != koewire.PermissionModeDefault || !slices.Equal(info.PermissionModes, modes) {
					t.Fatalf("unattended=%v modes=%v default=%q auto=%q", info.Unattended, info.PermissionModes, info.DefaultPermissionMode, info.AutoKind)
				}
				return
			}
		}
		t.Fatal("missing agent")
	}
	check(false, "default")
	for _, modes := range []string{agyModes, `{"currentModeId":"default","availableModes":[{"id":"default","name":"Default"}]}`, agyModes, ""} {
		var raw json.RawMessage
		if modes != "" {
			raw = json.RawMessage(modes)
		}
		r := newRig(t, script.Script{Modes: raw})
		r.modeIDs = agentModeIDs("agy")
		r.p.opts.ReportedModes = func(_ string, got []koewire.PermissionMode) { cat.ReportModes("antigravity", got) }
		s := r.mustOpen(provider.SessionConfig{Agent: "antigravity"})
		if modes == agyModes {
			check(true, "default", "acceptEdits", "autoMode", "plan")
			if !slices.Equal(s.SwitchModes(), []koewire.PermissionMode{"default", "acceptEdits", "autoMode", "plan"}) {
				t.Fatal(s.SwitchModes())
			}
		} else {
			check(false, "default")
			if err := s.SetPermissionMode(t.Context(), provider.PermissionModeAuto); !errors.Is(err, provider.ErrModeUnavailable) {
				t.Fatal("unannounced Auto available in chat")
			}
		}
		if err := s.SetPermissionMode(t.Context(), koewire.PermissionModeBypassPermissions); !errors.Is(err, provider.ErrModeUnavailable) {
			t.Fatal("unexpected bypass mode")
		}
	}
}

func TestAntigravityInteractiveAuto(t *testing.T) {
	for _, tc := range []struct {
		name           string
		resume, reject bool
	}{
		{"switch", false, false}, {"refused", false, true}, {"resume", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := script.Script{Modes: json.RawMessage(agyModes), Answers: map[string]script.Answer{}}
			cfg := provider.SessionConfig{Agent: "antigravity", PermissionMode: koewire.PermissionModeDefault}
			if tc.resume {
				cfg.AgentSessionID, cfg.PermissionMode = "previous", provider.PermissionModeAuto
				sc.Answers["session/resume"] = script.Answer{Result: json.RawMessage(`{"modes":` + agyModes + `}`)}
				sc.Answers["session/set_mode"] = script.Answer{}
			}
			if tc.reject {
				sc.Answers["session/set_mode"] = script.Answer{Error: &script.Error{Code: -32602, Message: "disabled"}}
			}
			r := newRig(t, sc)
			r.modeIDs = agentModeIDs("agy")
			s := r.mustOpen(cfg)
			if !tc.resume {
				err := s.SetPermissionMode(t.Context(), provider.PermissionModeAuto)
				if tc.reject && !errors.Is(err, provider.ErrModeUnavailable) || !tc.reject && err != nil {
					t.Fatalf("switch error: %v", err)
				}
			}
			want := provider.PermissionModeAuto
			if tc.reject {
				want = koewire.PermissionModeDefault
			}
			if r.params("session/set_mode", 0)["modeId"] != "auto" || s.PermissionMode() != want {
				t.Fatalf("effective mode %v, want %v", s.PermissionMode(), want)
			}
		})
	}
}

func TestAntigravityAutoUnavailableAtOpen(t *testing.T) {
	for _, modes := range []string{"null", agyModes} {
		sc := script.Script{Modes: json.RawMessage(modes), Answers: map[string]script.Answer{
			"session/set_mode": {Error: &script.Error{Code: -32602, Message: "disabled"}},
		}}
		r := newRig(t, sc)
		r.modeIDs = agentModeIDs("agy")
		_, err := r.open(provider.SessionConfig{Agent: "antigravity", PermissionMode: provider.PermissionModeAuto})
		if !errors.Is(err, provider.ErrModeUnavailable) {
			t.Fatalf("unconfirmed Auto: %v", err)
		}
	}
}

func TestAntigravityWorkerMode(t *testing.T) {
	for _, tc := range []struct {
		name, modes    string
		resume, reject bool
		want           error
		sent           string
	}{
		{"worker", agyModes, false, false, nil, "auto"},
		{"legacy", "", false, false, provider.ErrCannotRun, ""},
		{"restricted", `{"currentModeId":"default","availableModes":[{"id":"default","name":"Default"}]}`, false, false, provider.ErrCannotRun, ""},
		{"declined", agyModes, false, true, provider.ErrCannotRun, "auto"},
		{"resume default", agyModes, true, false, nil, "default"},
		{"resume auto", strings.Replace(agyModes, `"currentModeId":"default"`, `"currentModeId":"auto"`, 1), true, false, nil, "default"},
		{"resume without mode state", "null", true, false, provider.ErrModeUnavailable, ""},
		{"resume declined", agyModes, true, true, provider.ErrModeUnavailable, "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := script.Script{Answers: map[string]script.Answer{}}
			if tc.modes != "" {
				sc.Modes = json.RawMessage(tc.modes)
			}
			cfg := provider.SessionConfig{PermissionMode: koewire.PermissionModeDefault}
			if tc.resume {
				cfg.AgentSessionID = "previous"
				sc.Answers["session/resume"] = script.Answer{Result: json.RawMessage(`{"modes":` + tc.modes + `}`)}
				sc.Answers["session/set_mode"] = script.Answer{}
			} else {
				cfg.PlanAgent = &provider.PlanPolicy{Dir: t.TempDir()}
			}
			if tc.reject {
				sc.Answers["session/set_mode"] = script.Answer{Error: &script.Error{Code: -32602, Message: "disabled"}}
			}
			r := newRig(t, sc)
			r.modeIDs = agentModeIDs("agy")
			_, err := r.open(cfg)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
			if tc.sent != "" {
				if got := r.params("session/set_mode", 0)["modeId"]; got != tc.sent {
					t.Fatal(got)
				}
			} else if len(script.Requests(t, r.log, "session/set_mode")) != 0 {
				t.Fatal("selected missing mode")
			}
			if tc.want == provider.ErrCannotRun {
				if !strings.Contains(err.Error(), "auto") || len(script.Requests(t, r.log, "session/prompt")) != 0 || slices.Contains(r.modes[len(r.modes)-1], koewire.PermissionModeBypassPermissions) {
					t.Fatal("failed worker still available or prompt sent")
				}
			}
		})
	}
}
