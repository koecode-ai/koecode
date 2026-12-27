// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/launchrec"
)

// specSpawner records the starts it is asked for and refuses them.
type specSpawner struct {
	provider.Spawner
	// started counts the terminals asked for (Start); slot and spec are
	// the first piped start's (StartPiped).
	started int
	slot    string
	spec    *term.Spec
}

func (s *specSpawner) Start(string, term.Spec) (*term.Terminal, error) {
	s.started++
	return nil, errors.New("recorded")
}

func (s *specSpawner) StartPiped(slot string, spec term.Spec) (*term.Piped, error) {
	if s.spec == nil {
		s.slot, s.spec = slot, &spec
	}
	return nil, errors.New("recorded")
}

// envTag is the random part of the markers the login shell prints its
// environment between (term.LoginEnv).
var envTag = regexp.MustCompile(`koecode-env-[0-9a-f]+-`)

// `opencode serve` is started piped in the session's server slot, the
// OpenCode executable itself with its own arguments (no shell, no PTY),
// with the login shell's environment read beforehand and the engine's
// variables set after it, once each, in place of the inherited ones; the
// program keeps getting the same argv and environment (launchrec).
func TestLaunchGoldenServe(t *testing.T) {
	r := launchrec.New(t)
	launchrec.FixedEnv(t, envPassword+"=inherited", envLegacyPassword+"=inherited", envConfigContent+"=inherited", "KEPT=yes")
	cwd := t.TempDir()
	p := New(Options{Shell: r.Shell, Env: []string{"EXTRA=1"}})
	sp := &specSpawner{}
	_, err := p.startServer(context.Background(), provider.SessionConfig{Cwd: cwd, Spawner: sp}, r.Exe, injected{plain: []byte(`{"it's":"config"}`), codeMode: []byte(`{"it's":"code mode"}`)})
	if sp.spec == nil {
		t.Fatalf("no server started piped: %v", err)
	}
	if sp.started != 0 {
		t.Fatalf("%d terminals started for the server", sp.started)
	}
	spec := *sp.spec
	if sp.slot != ServerSlot || spec.Path != r.Exe || !slices.Equal(spec.Args, []string{"serve", "--hostname", "127.0.0.1", "--port", "0"}) || spec.Dir != cwd {
		t.Fatalf("server started in %q as %q %q in %q", sp.slot, spec.Path, spec.Args, spec.Dir)
	}
	values := map[string][]string{}
	for _, kv := range spec.Env {
		k, v, _ := strings.Cut(kv, "=")
		values[k] = append(values[k], v)
	}
	password := ""
	if v := values[envPassword]; len(v) == 1 {
		password = v[0]
	}
	if password == "" || password == "inherited" {
		t.Fatalf("no password of its own: %q", values[envPassword])
	}
	if v := values[envLegacyPassword]; len(v) != 1 || v[0] != "" {
		t.Errorf("%s = %q, want it emptied", envLegacyPassword, v)
	}
	if v := values[envConfigContent]; len(v) != 1 || v[0] != `{"it's":"config"}` {
		t.Errorf("%s = %q", envConfigContent, v)
	}
	r.Run(t, spec.Path, spec.Args, spec.Dir, spec.Env)
	l := r.Result(t, true)
	// How the login shell was asked for its environment: never with the
	// engine's variables.
	for i, a := range l.Shell {
		l.Shell[i] = envTag.ReplaceAllString(a, "koecode-env-$$TAG-")
	}
	r.Check(t, "opencode-serve", l, map[string]string{cwd: "$CWD", password: "$PASSWORD"})
}
